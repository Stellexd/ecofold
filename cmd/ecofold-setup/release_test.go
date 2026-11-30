package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestReleaseTagMatchesInstallScript: install.sh downloads the release named
// by its default version, and the installer tells the user to uninstall
// through that same tag. Both must change together.
func TestReleaseTagMatchesInstallScript(t *testing.T) {
	data, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatalf("leer install.sh: %v", err)
	}
	m := regexp.MustCompile(`ECOFOLD_VERSION:-([^}]+)\}`).FindSubmatch(data)
	if m == nil {
		t.Fatal("install.sh no tiene una versión por defecto en ECOFOLD_VERSION")
	}
	if got := string(m[1]); got != releaseTag {
		t.Fatalf("install.sh usa %s y releaseTag es %s", got, releaseTag)
	}
	if !strings.Contains(string(data), "/ecofold/"+releaseTag+"/install.sh") {
		t.Fatalf("el comando de ejemplo de install.sh no apunta a %s", releaseTag)
	}
}

// TestUninstallCommand: the command works without ecofold-setup on disk.
func TestUninstallCommand(t *testing.T) {
	want := "curl -fsSL https://raw.githubusercontent.com/Stellexd/ecofold/" + releaseTag + "/install.sh | bash -s -- -uninstall"
	if got := uninstallCommand(); got != want {
		t.Fatalf("uninstallCommand() = %q, se esperaba %q", got, want)
	}
}
