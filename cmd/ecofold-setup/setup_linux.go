//go:build linux

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Stellexd/ecofold/internal/fah"
)

const (
	sudoPath = "/usr/bin/sudo"

	commandTimeout = 2 * time.Minute
	// setupTimeout covers ecofold-daemon -setup-fah (2 minutes by default)
	// plus some slack.
	setupTimeout = 4 * time.Minute
	// maxCommandOutput bounds the output kept for an error message.
	maxCommandOutput = 2048
)

// libDirs are where distributions put the NVIDIA libraries.
var libDirs = []string{"/usr/lib", "/usr/lib64", "/usr/lib/x86_64-linux-gnu"}

func run(o options) int {
	if os.Geteuid() != 0 {
		return reexecWithSudo()
	}
	u, err := sudoUser()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 2
	}
	in := &installer{
		root:   "/",
		run:    runCommand,
		stream: streamCommand,
		out:    os.Stdout,
		http:   &http.Client{Timeout: fahDownloadTimeout},
		fahReachable: func(ctx context.Context) bool {
			c, err := fah.NewClientV8("")
			if err != nil {
				return false
			}
			defer func() { _ = c.Close() }()
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			_, err = c.GetStatus(ctx)
			return err == nil
		},
		user:      u,
		fahURL:    fahURL,
		fahSHA256: fahSHA256,
		now:       time.Now,
	}
	p := prompter{in: bufio.NewReader(os.Stdin), out: os.Stdout}

	if o.uninstall {
		return uninstall(in, p, o)
	}

	fmt.Println("EcoFold setup")
	fmt.Println("=============")
	if err := preflight(); err != nil {
		fmt.Fprintln(os.Stderr, "\nCannot install:", err)
		return 1
	}
	if in.bin, err = loadPayload(o.fromDir); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 2
	}

	a := defaultAnswers()
	if o.yes {
		if a.FAH.User, err = parseFAHUser(o.fahUser); err != nil {
			fmt.Fprintln(os.Stderr, "Error: -fah-user:", err)
			return 2
		}
		if a.FAH.Team, err = parseFAHTeam(o.fahTeam); err != nil {
			fmt.Fprintln(os.Stderr, "Error: -fah-team:", err)
			return 2
		}
		a.StartAtBoot = !o.noBootStart
	} else if a, err = p.ask(); err != nil {
		fmt.Fprintln(os.Stderr, "\nError:", err)
		return 2
	}
	fmt.Println()

	// Ctrl-C keeps its default effect (quit at once) while the questions
	// are asked: nothing has been changed yet. From here on it cancels the
	// running step instead, so the installer reports where it stopped.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := in.install(ctx, a); err != nil {
		fmt.Fprintln(os.Stderr, "\nThe installation stopped:", err)
		fmt.Fprintln(os.Stderr, "Fix the problem and run ecofold-setup again; it picks up where it left off.")
		return 1
	}
	fmt.Println()
	fmt.Println("EcoFold is installed and Folding@home is folding on your GPU.")
	fmt.Println("Restart the computer (or log out and back in) to finish: your user joins")
	fmt.Println("the ecofold group, and the EcoFold icon appears in the system tray.")
	if !a.StartAtBoot {
		fmt.Println("Start at boot is off: open EcoFold from the application menu, and start the")
		fmt.Println("services with: sudo systemctl start fah-client ecofold-daemon")
	}
	fmt.Println("To remove it later, run:")
	fmt.Println("  " + uninstallCommand())
	return 0
}

func uninstall(in *installer, p prompter, o options) int {
	m, _ := in.readManifest()
	removeFAH := false
	if m.InstalledFAH {
		if o.yes {
			removeFAH = true
		} else {
			var err error
			removeFAH, err = p.confirm("Also remove Folding@home, which this installer added (its work in progress is lost)?", false)
			if err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err)
				return 2
			}
		}
	}
	// As in run: Ctrl-C quits at once during the question above.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := in.uninstall(ctx, removeFAH); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	fmt.Println("EcoFold was removed. The GPU is back at its default power limit.")
	return 0
}

// reexecWithSudo runs this installer again through sudo, with the same
// arguments.
func reexecWithSudo() int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	fmt.Println("EcoFold needs administrator rights to install its service and Folding@home.")
	args := append([]string{"sudo", "--", exe}, os.Args[1:]...)
	err = syscall.Exec(sudoPath, args, os.Environ())
	fmt.Fprintln(os.Stderr, "Error: could not run sudo:", err)
	return 1
}

// sudoUser returns the user who ran sudo: EcoFold is installed for them.
func sudoUser() (targetUser, error) {
	name := os.Getenv("SUDO_USER")
	if name == "" || name == "root" {
		return targetUser{}, errors.New("run ecofold-setup as your normal user, without sudo: it asks for the password itself")
	}
	u, err := user.Lookup(name)
	if err != nil {
		return targetUser{}, fmt.Errorf("user %s: %w", name, err)
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil || u.HomeDir == "" || !filepath.IsAbs(u.HomeDir) {
		return targetUser{}, fmt.Errorf("user %s has no usable home folder", name)
	}
	return targetUser{Name: u.Username, UID: uid, GID: gid, Home: u.HomeDir}, nil
}

// preflight checks what the installation needs before touching anything.
func preflight() error {
	if runtime.GOARCH != "amd64" {
		return fmt.Errorf("this installer is for x86_64 PCs (this one is %s)", runtime.GOARCH)
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return errors.New("systemd is not running; EcoFold needs it to start its service")
	}
	if _, err := os.Stat("/proc/driver/nvidia/version"); err != nil {
		return errors.New("the NVIDIA driver is not loaded. Install it (on CachyOS: sudo chwd -a) and restart the computer")
	}
	for _, lib := range []string{"libnvidia-ml.so.1", "libcuda.so.1"} {
		if !hasLib(lib) {
			return fmt.Errorf("%s is missing. Install the NVIDIA driver's utilities (on Arch/CachyOS: nvidia-utils)", lib)
		}
	}
	return nil
}

func hasLib(name string) bool {
	for _, d := range libDirs {
		if _, err := os.Stat(filepath.Join(d, name)); err == nil {
			return true
		}
	}
	return false
}

// loadPayload returns the binaries embedded at build time, or those in dir.
func loadPayload(dir string) (payload, error) {
	if dir == "" {
		if len(embeddedDaemon) == 0 || len(embeddedGUI) == 0 {
			return payload{}, errors.New("this build carries no EcoFold binaries; build it with `make dist` or pass -from-dir bin")
		}
		return payload{Daemon: embeddedDaemon, GUI: embeddedGUI}, nil
	}
	var p payload
	var err error
	if p.Daemon, err = os.ReadFile(filepath.Join(dir, "ecofold-daemon")); err != nil {
		return p, err
	}
	if p.GUI, err = os.ReadFile(filepath.Join(dir, "ecofold-gui")); err != nil {
		return p, err
	}
	return p, nil
}

// runCommand runs name and returns its output in the error when it fails.
func runCommand(ctx context.Context, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > maxCommandOutput {
			msg = msg[:maxCommandOutput] + "..."
		}
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

// streamCommand runs name with its output on the terminal.
func streamCommand(ctx context.Context, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, setupTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
