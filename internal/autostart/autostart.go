// Package autostart starts the EcoFold GUI when the user logs in. On Linux it
// writes an XDG autostart entry (~/.config/autostart/ecofold-gui.desktop),
// which KDE Plasma, GNOME and the other XDG desktops read; on macOS a
// LaunchAgent (~/Library/LaunchAgents/io.github.stellexd.ecofold.gui.plist).
// Both are per user and need no privileges.
//
// The daemon and Folding@home start at boot through their systemd units; this
// package only covers the GUI, which must run inside the user's session.
package autostart

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DesktopFile is the file name of the XDG entries (autostart and menu).
	DesktopFile = "ecofold-gui.desktop"
	// LaunchAgentLabel names the macOS LaunchAgent.
	LaunchAgentLabel = "io.github.stellexd.ecofold.gui"
	// IconName is the icon theme name the desktop entries refer to.
	IconName = "ecofold"
)

// ErrUnsupported is returned on platforms without a known autostart
// mechanism.
var ErrUnsupported = errors.New("autostart: not supported on this platform")

// Path returns the autostart file for goos. home is the user's home and
// xdgConfig the value of XDG_CONFIG_HOME (empty means ~/.config).
func Path(goos, home, xdgConfig string) (string, error) {
	if home == "" {
		return "", errors.New("autostart: no home directory")
	}
	switch goos {
	case "linux":
		base := xdgConfig
		if base == "" || !filepath.IsAbs(base) {
			base = filepath.Join(home, ".config")
		}
		return filepath.Join(base, "autostart", DesktopFile), nil
	case "darwin":
		return filepath.Join(home, "Library", "LaunchAgents", LaunchAgentLabel+".plist"), nil
	}
	return "", ErrUnsupported
}

// DesktopEntry returns an XDG desktop entry that runs exe, which must pass
// execSafe (Enable checks it). hidden adds
// -hidden, so the GUI starts in the system tray (the autostart entry); the
// menu entry opens the window.
func DesktopEntry(exe string, hidden bool) []byte {
	cmd := exe
	if hidden {
		cmd += " -hidden"
	}
	return []byte(strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=EcoFold",
		"Comment=Folding@home with smart GPU power and game detection",
		"Exec=" + cmd,
		"Icon=" + IconName,
		"Terminal=false",
		"Categories=Utility;System;",
		"X-GNOME-Autostart-enabled=true",
		"",
	}, "\n"))
}

// execSafe reports whether exe can go into the Exec key as is. The desktop
// entry spec needs quoting and two levels of escaping for reserved
// characters; EcoFold installs to plain paths, so anything else is refused.
func execSafe(exe string) bool {
	return exe != "" && !strings.ContainsAny(exe, " \t\n\r\"'\\><~|&;$*?#()`%=")
}

// launchAgent returns the macOS LaunchAgent plist that runs exe -hidden at
// login.
func launchAgent(exe string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + LaunchAgentLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + html.EscapeString(exe) + `</string>
		<string>-hidden</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`)
}

// Content returns the autostart file for goos that runs exe.
func Content(goos, exe string) ([]byte, error) {
	switch goos {
	case "linux":
		return DesktopEntry(exe, true), nil
	case "darwin":
		return launchAgent(exe), nil
	}
	return nil, ErrUnsupported
}

// Enabled reports whether the autostart file at path exists.
func Enabled(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// Enable writes the autostart file for goos at path, creating its directory.
// The file is written to a temporary name and renamed, so a crash never
// leaves half an entry.
func Enable(goos, path, exe string) error {
	if !filepath.IsAbs(exe) {
		return fmt.Errorf("autostart: executable %q is not an absolute path", exe)
	}
	if !execSafe(exe) {
		return fmt.Errorf("autostart: executable path %q has characters a desktop entry cannot hold", exe)
	}
	data, err := Content(goos, exe)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("autostart: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ecofold-autostart-*")
	if err != nil {
		return fmt.Errorf("autostart: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("autostart: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("autostart: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("autostart: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("autostart: %w", err)
	}
	return nil
}

// Disable removes the autostart file at path. A missing file is not an
// error.
func Disable(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("autostart: %w", err)
	}
	return nil
}
