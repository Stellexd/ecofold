package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkNetDropIn fails unless the network drop-in is installed with its
// content and permissions.
func checkNetDropIn(t *testing.T, e testEnv) {
	t.Helper()
	data, mode := e.file(t, pathFAHNetDropIn)
	if mode != 0o644 {
		t.Errorf("permisos del drop-in %v, se esperaba 0644", mode)
	}
	for _, line := range []string{"[Unit]", "Wants=network-online.target", "After=network-online.target"} {
		if !strings.Contains(data, line+"\n") {
			t.Errorf("al drop-in le falta %q:\n%s", line, data)
		}
	}
}

// TestInstallFreshAddsNetDropIn: a Folding@home installed now waits for the
// network at boot.
func TestInstallFreshAddsNetDropIn(t *testing.T) {
	e := newTestEnv(t, false)
	if err := e.in.install(context.Background(), defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}
	checkNetDropIn(t, e)
	if unit, _ := e.file(t, pathFAHUnit); strings.Contains(unit, "network-online") {
		t.Error("la prueba necesita una unidad sin network-online; el drop-in no se notaría")
	}
}

// TestInstallPackagedFAHAddsNetDropIn: a client from a package (AUR) gets the
// drop-in too, without touching its unit.
func TestInstallPackagedFAHAddsNetDropIn(t *testing.T) {
	e := newTestEnv(t, false)
	if err := e.in.writeFile(pathFAHClient, []byte("\x7fELF aur"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := e.in.install(context.Background(), defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}
	checkNetDropIn(t, e)
	if e.in.exists(pathFAHUnit) {
		t.Error("escribió una unidad fah-client sobre la del paquete")
	}
}

// TestInstallDockerFAHSkipsNetDropIn: a client in Docker has no unit here.
func TestInstallDockerFAHSkipsNetDropIn(t *testing.T) {
	e := newTestEnv(t, true)
	if err := e.in.install(context.Background(), defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}
	if e.in.exists(pathFAHNetDropIn) || e.in.exists(filepath.Dir(pathFAHNetDropIn)) {
		t.Error("escribió el drop-in para un Folding@home en Docker")
	}
}

// TestUninstallRemovesNetDropIn: the drop-in and its empty folder go away,
// whether Folding@home is removed or kept.
func TestUninstallRemovesNetDropIn(t *testing.T) {
	for _, removeFAH := range []bool{true, false} {
		e := newTestEnv(t, false)
		ctx := context.Background()
		if err := e.in.install(ctx, defaultAnswers()); err != nil {
			t.Fatalf("install: %v", err)
		}
		if err := e.in.uninstall(ctx, removeFAH); err != nil {
			t.Fatalf("uninstall(%v): %v", removeFAH, err)
		}
		if e.in.exists(pathFAHNetDropIn) {
			t.Errorf("uninstall(%v): quedó el drop-in", removeFAH)
		}
		if e.in.exists(filepath.Dir(pathFAHNetDropIn)) {
			t.Errorf("uninstall(%v): quedó la carpeta vacía del drop-in", removeFAH)
		}
	}
}

// TestUninstallKeepsOtherDropIns: a drop-in someone else wrote keeps the
// folder.
func TestUninstallKeepsOtherDropIns(t *testing.T) {
	e := newTestEnv(t, false)
	ctx := context.Background()
	if err := e.in.install(ctx, defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}
	other := filepath.Join(filepath.Dir(pathFAHNetDropIn), "user.conf")
	if err := e.in.writeFile(other, []byte("[Service]\nNice=10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.in.uninstall(ctx, false); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if e.in.exists(pathFAHNetDropIn) {
		t.Error("quedó el drop-in de EcoFold")
	}
	if _, err := os.Stat(filepath.Join(e.root, other)); err != nil {
		t.Errorf("borró un drop-in ajeno: %v", err)
	}
}
