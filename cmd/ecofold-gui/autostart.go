package main

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/Stellexd/ecofold/internal/autostart"
)

// autostartPath returns this user's GUI autostart file.
func autostartPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return autostart.Path(runtime.GOOS, home, os.Getenv("XDG_CONFIG_HOME"))
}

// setAutostart starts the GUI at login (on) or stops doing so (off). The
// entry runs this binary, resolved through symlinks.
func setAutostart(on bool) error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	if !on {
		return autostart.Disable(path)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return autostart.Enable(runtime.GOOS, path, exe)
}

// autostartEnabled reports whether the GUI starts at login.
func autostartEnabled() bool {
	path, err := autostartPath()
	return err == nil && autostart.Enabled(path)
}
