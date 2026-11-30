package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Stellexd/ecofold/deploy/systemd"
	"github.com/Stellexd/ecofold/internal/autostart"
	"github.com/Stellexd/ecofold/internal/gui"
)

// Installed paths, relative to the installer's root ("/" in production).
const (
	pathDaemon     = "/usr/bin/ecofold-daemon"
	pathGUI        = "/usr/bin/ecofold-gui"
	pathDaemonUnit = "/etc/systemd/system/" + systemd.DaemonUnitName
	pathMenuEntry  = "/usr/share/applications/" + autostart.DesktopFile
	pathIcon       = "/usr/share/icons/hicolor/64x64/apps/" + autostart.IconName + ".png"
	pathManifest   = "/var/lib/ecofold-setup/setup.json"

	pathFAHClient = "/usr/bin/fah-client"
	pathFAHUnit   = "/etc/systemd/system/fah-client.service"
	pathFAHPolkit = "/etc/polkit-1/rules.d/10-fah-client.rules"
	pathFAHConfig = "/etc/fah-client/config.xml"
	// pathFAHNetDropIn makes fah-client wait for the network at boot (D10, D11).
	// It is a drop-in, so the unit from the FAH archive or a package stays
	// untouched.
	pathFAHNetDropIn = "/etc/systemd/system/fah-client.service.d/ecofold-network.conf"

	fahUser = "fah-client"

	// socketGroup is the daemon's socket group on Linux (ipc.DefaultGroup in
	// internal/ipc/path_linux.go). It is spelled out because ipc.DefaultGroup
	// is empty when this package is built on macOS for its tests.
	socketGroup = "ecofold"
)

// fahNetDropIn orders fah-client after network-online.target and then waits
// up to fahRouteWait seconds for an IPv4 default route. The official unit
// only waits for network.target, and network-online.target is reached as
// soon as any address is up: on a network that hands out IPv6 first, the
// client asked the IPv4-only assignment servers for work about a second
// before IPv4 arrived, and FAH 8.5.6 never retries after "Network is
// unreachable" (CachyOS, 2026-11-30; D10, D11). The wait reads
// /proc/net/route with the shell alone, and starts the client anyway when
// the time runs out. "$$" is a literal "$" for systemd.
const fahNetDropIn = `# Written by ecofold-setup: start Folding@home once the network is up.
[Unit]
Wants=network-online.target
After=network-online.target

[Service]
` + fahRouteWaitLine + "\n"

// fahRouteWait is how long, in seconds, the drop-in waits for IPv4.
const fahRouteWait = "60"

// fahRouteWaitLine waits for a line of /proc/net/route whose destination is
// 00000000 (the IPv4 default route). It always exits 0 and is prefixed with
// "-", so the client starts even if the wait itself fails.
const fahRouteWaitLine = `ExecStartPre=-/bin/sh -c 'i=0; while [ $$i -lt ` + fahRouteWait +
	` ]; do while read -r _ d _; do [ "$$d" = 00000000 ] && exit 0; done < /proc/net/route; i=$$((i+1)); sleep 1; done; exit 0'`

// fahDirs are the client's folders, owned by fah-client (as the official
// packages set them up).
var fahDirs = []string{"/etc/fah-client", "/var/lib/fah-client", "/var/log/fah-client"}

// fahPolkitRule lets fah-client keep the machine awake while folding; it is
// the official package's rule.
const fahPolkitRule = `polkit.addRule(function(action, subject) {
    if (action.id == "org.freedesktop.login1.inhibit-block-sleep" &&
        subject.user == "fah-client") {
            return polkit.Result.YES;
    }
});
`

// targetUser is the desktop user EcoFold is installed for: the one who ran
// sudo.
type targetUser struct {
	Name     string
	UID, GID int
	Home     string
}

// payload holds the EcoFold binaries to install.
type payload struct {
	Daemon, GUI []byte
}

// manifest records what the installer did, for -uninstall and for later
// versions. It holds no personal data beyond the local user name.
type manifest struct {
	Version      int    `json:"version"`
	InstalledAt  string `json:"installed_at"` // RFC 3339, UTC
	User         string `json:"user"`
	InstalledFAH bool   `json:"installed_fah"`
	FAHVersion   string `json:"fah_version,omitempty"`
	StartAtBoot  bool   `json:"start_at_boot"`
}

// runner runs a system command; name is an absolute path.
type runner func(ctx context.Context, name string, args ...string) error

// installer performs the installation. Every path goes through root, and
// every command through run, so tests can use a temporary folder and a fake.
type installer struct {
	root string
	run  runner
	// stream runs a command whose output the user should see.
	stream runner
	out    io.Writer
	http   *http.Client
	// fahReachable reports whether a Folding@home client answers on the
	// default endpoint (for example in Docker).
	fahReachable func(ctx context.Context) bool
	user         targetUser
	bin          payload
	fahURL       string
	fahSHA256    string
	// extract unpacks the downloaded archive; nil means extractFAH.
	extract func(io.Reader) (fahFiles, error)
	now     func() time.Time
}

func (in *installer) path(p string) string { return filepath.Join(in.root, p) }

func (in *installer) say(format string, args ...any) { fmt.Fprintf(in.out, format+"\n", args...) }

// writeFile writes data to p (under root) through a temporary file and a
// rename, creating the parent folders.
func (in *installer) writeFile(p string, data []byte, mode fs.FileMode) error {
	full := in.path(p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".ecofold-setup-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), full)
}

func (in *installer) exists(p string) bool {
	_, err := os.Stat(in.path(p))
	return err == nil
}

// hasEntry reports whether the colon-separated database at p (/etc/group,
// /etc/passwd) has an entry called name.
func (in *installer) hasEntry(p, name string) bool {
	f, err := os.Open(in.path(p))
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if n, _, ok := strings.Cut(sc.Text(), ":"); ok && n == name {
			return true
		}
	}
	return false
}

// tool returns the absolute path of a system command.
func (in *installer) tool(name string) string {
	for _, dir := range []string{"/usr/bin", "/usr/sbin", "/bin", "/sbin"} {
		if p := filepath.Join(dir, name); in.exists(p) {
			return p
		}
	}
	return filepath.Join("/usr/bin", name)
}

// isELF reports whether b starts like an executable.
func isELF(b []byte) bool { return bytes.HasPrefix(b, []byte("\x7fELF")) }

// installEcoFold installs the daemon, the GUI, the unit, the menu entry and
// the icon, and puts the user in the socket group.
func (in *installer) installEcoFold(ctx context.Context) error {
	if !isELF(in.bin.Daemon) || !isELF(in.bin.GUI) {
		return errors.New("the EcoFold binaries in this installer are not Linux executables")
	}
	in.say("Installing EcoFold...")
	files := []struct {
		path string
		data []byte
		mode fs.FileMode
	}{
		{pathDaemon, in.bin.Daemon, 0o755},
		{pathGUI, in.bin.GUI, 0o755},
		{pathDaemonUnit, systemd.DaemonUnit, 0o644},
		{pathMenuEntry, autostart.DesktopEntry(pathGUI, false), 0o644},
		{pathIcon, gui.IconPNG(gui.ToneGreen), 0o644},
	}
	for _, f := range files {
		if err := in.writeFile(f.path, f.data, f.mode); err != nil {
			return fmt.Errorf("write %s: %w", f.path, err)
		}
	}
	if !in.hasEntry("/etc/group", socketGroup) {
		if err := in.run(ctx, in.tool("groupadd"), "--system", socketGroup); err != nil {
			return fmt.Errorf("create the %s group: %w", socketGroup, err)
		}
	}
	if err := in.run(ctx, in.tool("usermod"), "--append", "--groups", socketGroup, in.user.Name); err != nil {
		return fmt.Errorf("add %s to the %s group: %w", in.user.Name, socketGroup, err)
	}
	return nil
}

// fahSource is where the Folding@home client comes from.
type fahSource int

const (
	fahDownloaded fahSource = iota // installed now by this installer
	fahPackage                     // already on disk (AUR, a package or an earlier run)
	fahExternal                    // answers on the API but is not ours (Docker)
)

// installFAH makes sure a Folding@home client exists. One that already
// answers or is already on disk is left as it is.
func (in *installer) installFAH(ctx context.Context, id fahIdentity) (fahSource, error) {
	if in.exists(pathFAHClient) {
		in.say("Folding@home is already installed; keeping it.")
		return fahPackage, nil
	}
	if in.fahReachable != nil && in.fahReachable(ctx) {
		in.say("A Folding@home client already answers on 127.0.0.1:7396 (Docker?); keeping it.")
		return fahExternal, nil
	}
	in.say("Downloading Folding@home %s from foldingathome.org...", fahVersion)
	archive, err := downloadFAH(ctx, in.http, in.fahURL, in.fahSHA256)
	if err != nil {
		return 0, err
	}
	extract := in.extract
	if extract == nil {
		extract = extractFAH
	}
	files, err := extract(bytes.NewReader(archive))
	if err != nil {
		return 0, err
	}
	if !isELF(files.Client) {
		return 0, errors.New("the Folding@home archive does not hold a Linux executable")
	}
	in.say("Download verified (SHA-256). Installing Folding@home...")

	if !in.hasEntry("/etc/group", fahUser) {
		if err := in.run(ctx, in.tool("groupadd"), "--system", fahUser); err != nil {
			return 0, fmt.Errorf("create the %s group: %w", fahUser, err)
		}
	}
	if !in.hasEntry("/etc/passwd", fahUser) {
		// "video" gives the client the GPU device nodes, as the official
		// packages do.
		if err := in.run(ctx, in.tool("useradd"), "--system", "--gid", fahUser, "--groups", "video",
			"--home-dir", "/var/lib/fah-client", "--no-create-home", "--shell", in.tool("nologin"), fahUser); err != nil {
			return 0, fmt.Errorf("create the %s user: %w", fahUser, err)
		}
	}
	for _, d := range fahDirs {
		if err := os.MkdirAll(in.path(d), 0o755); err != nil {
			return 0, err
		}
	}
	if !in.exists(pathFAHConfig) {
		if err := in.writeFile(pathFAHConfig, fahConfigXML(id), 0o644); err != nil {
			return 0, err
		}
	}
	if err := in.writeFile(pathFAHClient, files.Client, 0o755); err != nil {
		return 0, err
	}
	if err := in.writeFile(pathFAHUnit, files.Unit, 0o644); err != nil {
		return 0, err
	}
	if in.exists("/etc/polkit-1/rules.d") || in.exists("/usr/share/polkit-1") {
		if err := in.writeFile(pathFAHPolkit, []byte(fahPolkitRule), 0o644); err != nil {
			return 0, err
		}
	}
	args := append([]string{"-R", fahUser + ":" + fahUser}, fahDirs...)
	if err := in.run(ctx, in.tool("chown"), args...); err != nil {
		return 0, fmt.Errorf("give the Folding@home folders to %s: %w", fahUser, err)
	}
	return fahDownloaded, nil
}

// startServices enables (startAtBoot) or disables the units at boot and
// (re)starts them now, so a reinstall runs the new binaries.
func (in *installer) startServices(ctx context.Context, src fahSource, startAtBoot bool) error {
	systemctl := in.tool("systemctl")
	if err := in.run(ctx, systemctl, "daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %w", err)
	}
	units := []string{systemd.DaemonUnitName}
	if src != fahExternal {
		units = append([]string{"fah-client.service"}, units...)
	}
	for _, u := range units {
		verb := "enable"
		if !startAtBoot {
			verb = "disable"
		}
		if err := in.run(ctx, systemctl, verb, u); err != nil {
			return fmt.Errorf("systemctl %s %s: %w", verb, u, err)
		}
		if err := in.run(ctx, systemctl, "restart", u); err != nil {
			return fmt.Errorf("systemctl restart %s: %w", u, err)
		}
	}
	return nil
}

// configureFAH runs the daemon's one-shot setup: GPU only, CPU 0, folding.
// A failure is reported but does not undo the installation.
func (in *installer) configureFAH(ctx context.Context, id fahIdentity) {
	in.say("Setting Folding@home to fold on the GPU only (this can take a minute)...")
	args := []string{"-setup-fah"}
	// config.xml only reaches a client this installer set up, so the name
	// also goes through the API, for a client that was already there.
	if id.User != "" || id.Team != 0 {
		args = append(args, "-setup-fah-user", id.User, "-setup-fah-team", strconv.Itoa(id.Team))
	}
	if err := in.stream(ctx, pathDaemon, args...); err != nil {
		in.say("  Could not finish the Folding@home setup (%v).", err)
		in.say("  Open https://app.foldingathome.org, enable the GPU and press Fold.")
	}
}

// setAutostart adds or removes the GUI's login entry for the user and gives
// the files it creates to them.
func (in *installer) setAutostart(on bool) error {
	path, err := autostart.Path("linux", in.user.Home, "")
	if err != nil {
		return err
	}
	if !on {
		return autostart.Disable(path)
	}
	// Create the folders as the user would, so they do not end up owned by
	// root.
	cfg := filepath.Join(in.user.Home, ".config")
	for _, d := range []string{cfg, filepath.Dir(path)} {
		if _, err := os.Stat(d); errors.Is(err, fs.ErrNotExist) {
			if err := os.Mkdir(d, 0o755); err != nil {
				return err
			}
			if err := os.Chown(d, in.user.UID, in.user.GID); err != nil {
				return err
			}
		}
	}
	if err := autostart.Enable("linux", path, pathGUI); err != nil {
		return err
	}
	return os.Chown(path, in.user.UID, in.user.GID)
}

func (in *installer) writeManifest(m manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return in.writeFile(pathManifest, append(data, '\n'), 0o644)
}

func (in *installer) readManifest() (manifest, bool) {
	data, err := os.ReadFile(in.path(pathManifest))
	if err != nil {
		return manifest{}, false
	}
	var m manifest
	if json.Unmarshal(data, &m) != nil {
		return manifest{}, false
	}
	return m, true
}

// install runs the whole installation with the given answers.
func (in *installer) install(ctx context.Context, a answers) error {
	if err := in.installEcoFold(ctx); err != nil {
		return err
	}
	prev, _ := in.readManifest()
	src, err := in.installFAH(ctx, a.FAH)
	if err != nil {
		return err
	}
	// A client in Docker has no fah-client unit here to order.
	if src != fahExternal {
		if err := in.writeFile(pathFAHNetDropIn, []byte(fahNetDropIn), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", pathFAHNetDropIn, err)
		}
	}
	if err := in.startServices(ctx, src, a.StartAtBoot); err != nil {
		return err
	}
	in.configureFAH(ctx, a.FAH)
	if err := in.setAutostart(a.StartAtBoot); err != nil {
		in.say("  Could not change the login entry for the tray icon (%v).", err)
	}
	m := manifest{
		Version:      1,
		InstalledAt:  in.now().UTC().Format(time.RFC3339),
		User:         in.user.Name,
		InstalledFAH: src == fahDownloaded || prev.InstalledFAH,
		StartAtBoot:  a.StartAtBoot,
	}
	if m.InstalledFAH {
		m.FAHVersion = fahVersion
	}
	return in.writeManifest(m)
}

// removeFAHNetDropIn removes the network drop-in and its folder when nothing
// else is left in it.
func (in *installer) removeFAHNetDropIn() error {
	if err := os.Remove(in.path(pathFAHNetDropIn)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", pathFAHNetDropIn, err)
	}
	// Fails when the folder holds other drop-ins (or is already gone): both
	// are fine.
	_ = os.Remove(in.path(filepath.Dir(pathFAHNetDropIn)))
	return nil
}

// uninstall removes what install added. Folding@home is removed only when
// this installer installed it and removeFAH is true; its work folder goes
// with it.
func (in *installer) uninstall(ctx context.Context, removeFAH bool) error {
	systemctl := in.tool("systemctl")
	m, _ := in.readManifest()
	// Stopping the unit restores the default power limit (ExecStopPost).
	_ = in.run(ctx, systemctl, "disable", "--now", systemd.DaemonUnitName)
	for _, p := range []string{pathDaemon, pathGUI, pathDaemonUnit, pathMenuEntry, pathIcon} {
		if err := os.Remove(in.path(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	if err := in.setAutostart(false); err != nil {
		in.say("  Could not remove the login entry (%v).", err)
	}
	_ = in.run(ctx, in.tool("groupdel"), socketGroup)
	// The drop-in is EcoFold's even when Folding@home stays.
	if err := in.removeFAHNetDropIn(); err != nil {
		return err
	}

	if removeFAH && m.InstalledFAH {
		_ = in.run(ctx, systemctl, "disable", "--now", "fah-client.service")
		for _, p := range []string{pathFAHClient, pathFAHUnit, pathFAHPolkit} {
			if err := os.Remove(in.path(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("remove %s: %w", p, err)
			}
		}
		for _, d := range fahDirs {
			if err := os.RemoveAll(in.path(d)); err != nil {
				return fmt.Errorf("remove %s: %w", d, err)
			}
		}
		_ = in.run(ctx, in.tool("userdel"), fahUser)
		_ = in.run(ctx, in.tool("groupdel"), fahUser)
	}
	_ = in.run(ctx, systemctl, "daemon-reload")
	if err := os.RemoveAll(in.path(filepath.Dir(pathManifest))); err != nil {
		return err
	}
	return nil
}
