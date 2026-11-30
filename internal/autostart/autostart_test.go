package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPath(t *testing.T) {
	cases := []struct {
		goos, home, xdg, want string
		err                   bool
	}{
		{"linux", "/home/ana", "", "/home/ana/.config/autostart/ecofold-gui.desktop", false},
		{"linux", "/home/ana", "/home/ana/cfg", "/home/ana/cfg/autostart/ecofold-gui.desktop", false},
		// The XDG spec ignores a relative XDG_CONFIG_HOME.
		{"linux", "/home/ana", "cfg", "/home/ana/.config/autostart/ecofold-gui.desktop", false},
		{"darwin", "/Users/ana", "", "/Users/ana/Library/LaunchAgents/io.github.stellexd.ecofold.gui.plist", false},
		{"windows", "C:/Users/ana", "", "", true},
		{"linux", "", "", "", true},
	}
	for _, c := range cases {
		got, err := Path(c.goos, c.home, c.xdg)
		if (err != nil) != c.err || got != c.want {
			t.Errorf("Path(%q, %q, %q) = %q, %v; se esperaba %q (error %v)", c.goos, c.home, c.xdg, got, err, c.want, c.err)
		}
	}
}

func TestDesktopEntry(t *testing.T) {
	auto := string(DesktopEntry("/usr/bin/ecofold-gui", true))
	if !strings.Contains(auto, "\nExec=/usr/bin/ecofold-gui -hidden\n") {
		t.Errorf("entrada de autoarranque sin -hidden:\n%s", auto)
	}
	menu := string(DesktopEntry("/usr/bin/ecofold-gui", false))
	if !strings.Contains(menu, "\nExec=/usr/bin/ecofold-gui\n") {
		t.Errorf("entrada de menú:\n%s", menu)
	}
	if !strings.HasPrefix(menu, "[Desktop Entry]\n") || !strings.Contains(menu, "\nType=Application\n") {
		t.Errorf("no es una entrada XDG válida:\n%s", menu)
	}
}

func TestEnableDisableLinux(t *testing.T) {
	home := t.TempDir()
	path, err := Path("linux", home, "")
	if err != nil {
		t.Fatal(err)
	}
	if Enabled(path) {
		t.Fatal("activado antes de Enable")
	}
	if err := Enable("linux", path, "/usr/bin/ecofold-gui"); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if !Enabled(path) {
		t.Fatal("no quedó activado")
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o644 {
		t.Fatalf("permisos = %v, %v; se esperaba 0644", st.Mode().Perm(), err)
	}
	// Enable twice is fine and leaves no temporary files behind.
	if err := Enable("linux", path, "/usr/bin/ecofold-gui"); err != nil {
		t.Fatalf("segundo Enable: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("archivos en autostart = %d, se esperaba 1", len(entries))
	}
	if err := Disable(path); err != nil || Enabled(path) {
		t.Fatalf("Disable: %v, activado %v", err, Enabled(path))
	}
	if err := Disable(path); err != nil {
		t.Fatalf("Disable sin archivo: %v", err)
	}
}

func TestEnableRejectsUnsafeExec(t *testing.T) {
	path := filepath.Join(t.TempDir(), DesktopFile)
	for _, exe := range []string{"ecofold-gui", "/opt/my app/ecofold-gui", "/tmp/x;rm -rf ~", "/tmp/$HOME/gui", "/tmp/a=b"} {
		if err := Enable("linux", path, exe); err == nil {
			t.Errorf("Enable aceptó %q", exe)
		}
	}
	if Enabled(path) {
		t.Fatal("quedó un archivo tras rechazar la ruta")
	}
}

func TestLaunchAgentEscapes(t *testing.T) {
	data, err := Content("darwin", "/Applications/EcoFold.app/Contents/MacOS/ecofold-gui")
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, "<string>/Applications/EcoFold.app/Contents/MacOS/ecofold-gui</string>") ||
		!strings.Contains(s, "<string>-hidden</string>") || !strings.Contains(s, "<true/>") {
		t.Fatalf("plist:\n%s", s)
	}
}
