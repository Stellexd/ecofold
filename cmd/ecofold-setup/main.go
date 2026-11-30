// Command ecofold-setup installs EcoFold on Linux in one step: the daemon and
// the GUI it carries, the systemd unit, the socket group, Folding@home (the
// official client, verified against a pinned SHA-256) set to fold on the
// NVIDIA GPU only, and the start at boot. Run it as the normal user; it asks
// for sudo by itself. -uninstall removes it again.
//
// It is the only EcoFold binary that installs software. The daemon keeps the
// GPU privileges and the GUI stays unprivileged, as before.
package main

import (
	"flag"
	"fmt"
	"os"
)

// releaseTag is the GitHub release this installer is published under. It
// must match the default version in install.sh (TestReleaseTagMatchesInstallScript).
const releaseTag = "v0.1.0-preview.5"

// uninstallCommand is how to remove EcoFold later. It goes through
// install.sh because a `curl | bash` install leaves no ecofold-setup on disk.
func uninstallCommand() string {
	return "curl -fsSL https://raw.githubusercontent.com/Stellexd/ecofold/" + releaseTag +
		"/install.sh | bash -s -- -uninstall"
}

// options are the command-line flags.
type options struct {
	yes         bool
	uninstall   bool
	fromDir     string
	fahUser     string
	fahTeam     string
	noBootStart bool
}

func main() {
	var o options
	flag.BoolVar(&o.yes, "yes", false, "do not ask; use the defaults and the flags below")
	flag.BoolVar(&o.uninstall, "uninstall", false, "remove EcoFold (and Folding@home, if this installer installed it)")
	flag.StringVar(&o.fromDir, "from-dir", "", "install ecofold-daemon and ecofold-gui from this folder instead of the ones inside the installer")
	flag.StringVar(&o.fahUser, "fah-user", "", "Folding@home name (with -yes; default Anonymous)")
	flag.StringVar(&o.fahTeam, "fah-team", "", "Folding@home team number (with -yes; default 0)")
	flag.BoolVar(&o.noBootStart, "no-start-at-boot", false, "with -yes: do not start EcoFold when the computer starts")
	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "unexpected argument %q\n", flag.Arg(0))
		os.Exit(2)
	}
	os.Exit(run(o))
}
