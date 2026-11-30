package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// checkNetDropIn fails unless the network drop-in is installed with its
// content and permissions.
func checkNetDropIn(t *testing.T, e testEnv) {
	t.Helper()
	data, mode := e.file(t, pathFAHNetDropIn)
	if mode != 0o644 {
		t.Errorf("permisos del drop-in %v, se esperaba 0644", mode)
	}
	for _, line := range []string{"[Unit]", "Wants=network-online.target", "After=network-online.target", "[Service]", fahRouteWaitLine} {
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

// routeWaitScript returns the drop-in's wait as a shell script for this
// test: "$$" back to "$", route as the routing table and limit seconds.
func routeWaitScript(t *testing.T, route, limit string) string {
	t.Helper()
	const prefix, suffix = "ExecStartPre=-/bin/sh -c '", "'"
	if !strings.HasPrefix(fahRouteWaitLine, prefix) || !strings.HasSuffix(fahRouteWaitLine, suffix) {
		t.Fatalf("formato inesperado: %s", fahRouteWaitLine)
	}
	script := strings.TrimSuffix(strings.TrimPrefix(fahRouteWaitLine, prefix), suffix)
	if strings.Contains(strings.ReplaceAll(script, "$$", ""), "$") {
		t.Fatalf("hay un $ sin duplicar; systemd lo expandiría: %s", script)
	}
	script = strings.ReplaceAll(script, "$$", "$")
	script = strings.Replace(script, "/proc/net/route", route, 1)
	return strings.Replace(script, "-lt "+fahRouteWait+" ", "-lt "+limit+" ", 1)
}

// TestRouteWait runs the wait with sh: it returns at once when an IPv4
// default route exists, and after the limit (still exit 0) when it does
// not.
func TestRouteWait(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sin sh")
	}
	dir := t.TempDir()
	const header = "Iface\tDestination\tGateway\tFlags\n"
	for _, c := range []struct {
		name, table string
		min, max    time.Duration
	}{
		// IPv6 only / LAN route only, as at boot before DHCPv4.
		{"sin_ruta_ipv4", header + "enp2s0\t0064A8C0\t00000000\t0001\n", 2 * time.Second, 5 * time.Second},
		{"con_ruta_ipv4", header + "enp2s0\t0064A8C0\t00000000\t0001\nenp2s0\t00000000\t0164A8C0\t0003\n", 0, time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			route := filepath.Join(dir, c.name)
			if err := os.WriteFile(route, []byte(c.table), 0o644); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			out, err := exec.Command(sh, "-c", routeWaitScript(t, route, "2")).CombinedOutput()
			took := time.Since(start)
			if err != nil {
				t.Fatalf("salió con error: %v %s", err, out)
			}
			if took < c.min || took > c.max {
				t.Fatalf("tardó %v, se esperaba entre %v y %v", took, c.min, c.max)
			}
		})
	}
}
