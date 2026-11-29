package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Stellexd/ecofold/internal/autostart"
)

// fakeSystem records the commands the installer runs.
type fakeSystem struct {
	mu       sync.Mutex
	commands []string
}

func (f *fakeSystem) run(_ context.Context, name string, args ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commands = append(f.commands, strings.TrimSpace(filepath.Base(name)+" "+strings.Join(args, " ")))
	return nil
}

func (f *fakeSystem) has(cmd string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.commands, cmd)
}

func (f *fakeSystem) index(cmd string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Index(f.commands, cmd)
}

type testEnv struct {
	in   *installer
	sys  *fakeSystem
	root string
	home string
	hits *int
}

func newTestEnv(t *testing.T, reachable bool) testEnv {
	t.Helper()
	archive := makeTar(t, []tarEntry{
		{name: "fah-client_8.5.6-64bit-release/fah-client", body: "\x7fELF fah"},
		{name: "fah-client_8.5.6-64bit-release/fah-client.service", body: "[Unit]\nExecStart=/usr/bin/fah-client\n"},
	})
	sum := sha256.Sum256(archive)
	hits := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		_, _ = w.Write(archive)
	}))
	t.Cleanup(srv.Close)

	root, home := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc/group"), []byte("root:x:0:\nvideo:x:985:\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sys := &fakeSystem{}
	in := &installer{
		root:         root,
		run:          sys.run,
		stream:       sys.run,
		out:          io.Discard,
		http:         srv.Client(),
		fahReachable: func(context.Context) bool { return reachable },
		user:         targetUser{Name: "ana", UID: os.Getuid(), GID: os.Getgid(), Home: home},
		bin:          payload{Daemon: []byte("\x7fELF daemon"), GUI: []byte("\x7fELF gui")},
		fahURL:       srv.URL + "/fah.tar.bz2",
		fahSHA256:    hex.EncodeToString(sum[:]),
		extract:      extractFAHTar,
		now:          func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) },
	}
	return testEnv{in: in, sys: sys, root: root, home: home, hits: hits}
}

func (e testEnv) file(t *testing.T, p string) (string, os.FileMode) {
	t.Helper()
	full := filepath.Join(e.root, p)
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("falta %s: %v", p, err)
	}
	st, _ := os.Stat(full)
	return string(data), st.Mode().Perm()
}

func (e testEnv) autostartPath(t *testing.T) string {
	t.Helper()
	p, err := autostart.Path("linux", e.home, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestInstallFresh: a machine without Folding@home gets EcoFold, the
// verified FAH client set to GPU only, both units enabled at boot, the
// GPU-only setup and the GUI login entry.
func TestInstallFresh(t *testing.T) {
	e := newTestEnv(t, false)
	if err := e.in.install(context.Background(), defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}

	for p, mode := range map[string]os.FileMode{
		pathDaemon: 0o755, pathGUI: 0o755, pathDaemonUnit: 0o644, pathMenuEntry: 0o644,
		pathIcon: 0o644, pathFAHClient: 0o755, pathFAHUnit: 0o644, pathFAHConfig: 0o644,
	} {
		if _, got := e.file(t, p); got != mode {
			t.Errorf("%s: permisos %v, se esperaba %v", p, got, mode)
		}
	}
	if cfg, _ := e.file(t, pathFAHConfig); !strings.Contains(cfg, `<cpus v="0"/>`) {
		t.Errorf("config.xml sin cpus 0:\n%s", cfg)
	}
	if unit, _ := e.file(t, pathDaemonUnit); !strings.Contains(unit, "ExecStart=/usr/bin/ecofold-daemon") {
		t.Errorf("unidad del daemon:\n%s", unit)
	}
	for _, d := range fahDirs {
		if st, err := os.Stat(filepath.Join(e.root, d)); err != nil || !st.IsDir() {
			t.Errorf("falta la carpeta %s", d)
		}
	}
	if *e.hits != 1 {
		t.Errorf("descargas = %d, se esperaba 1", *e.hits)
	}

	for _, cmd := range []string{
		"groupadd --system ecofold",
		"usermod --append --groups ecofold ana",
		"groupadd --system fah-client",
		"chown -R fah-client:fah-client /etc/fah-client /var/lib/fah-client /var/log/fah-client",
		"systemctl daemon-reload",
		"systemctl enable fah-client.service",
		"systemctl restart fah-client.service",
		"systemctl enable ecofold-daemon.service",
		"systemctl restart ecofold-daemon.service",
		"ecofold-daemon -setup-fah",
	} {
		if !e.sys.has(cmd) {
			t.Errorf("no se ejecutó %q; comandos: %q", cmd, e.sys.commands)
		}
	}
	// FAH must run before the setup that configures it.
	if e.sys.index("systemctl restart fah-client.service") > e.sys.index("ecofold-daemon -setup-fah") {
		t.Error("-setup-fah corrió antes de arrancar Folding@home")
	}

	if !autostart.Enabled(e.autostartPath(t)) {
		t.Error("no quedó la entrada de inicio de sesión de la GUI")
	}
	var m manifest
	data, _ := os.ReadFile(filepath.Join(e.root, pathManifest))
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if !m.InstalledFAH || !m.StartAtBoot || m.User != "ana" || m.Account != accountNone || m.InstalledAt != "2026-11-28T12:00:00Z" {
		t.Errorf("manifest = %+v", m)
	}
}

// TestInstallKeepsRunningFAH: a client that already answers (Docker) is not
// downloaded, installed or restarted.
func TestInstallKeepsRunningFAH(t *testing.T) {
	e := newTestEnv(t, true)
	if err := e.in.install(context.Background(), defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}
	if *e.hits != 0 || e.in.exists(pathFAHClient) {
		t.Fatal("instaló Folding@home aunque ya había uno respondiendo")
	}
	if e.sys.has("systemctl restart fah-client.service") {
		t.Error("tocó una unidad fah-client que no es nuestra")
	}
	if !e.sys.has("ecofold-daemon -setup-fah") {
		t.Error("no configuró el Folding@home existente")
	}
}

// TestInstallKeepsInstalledFAH: an installed client (AUR) and its config are
// left as they are.
func TestInstallKeepsInstalledFAH(t *testing.T) {
	e := newTestEnv(t, false)
	if err := e.in.writeFile(pathFAHClient, []byte("\x7fELF aur"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := e.in.writeFile(pathFAHConfig, []byte("<config><cpus v=\"4\"/></config>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.in.install(context.Background(), defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}
	if bin, _ := e.file(t, pathFAHClient); bin != "\x7fELF aur" {
		t.Error("reemplazó el fah-client instalado")
	}
	if cfg, _ := e.file(t, pathFAHConfig); !strings.Contains(cfg, `"4"`) {
		t.Error("reescribió el config.xml del usuario")
	}
	if *e.hits != 0 {
		t.Error("descargó Folding@home igual")
	}
}

func TestInstallWithoutStartAtBoot(t *testing.T) {
	e := newTestEnv(t, false)
	a := defaultAnswers()
	a.StartAtBoot = false
	if err := e.in.install(context.Background(), a); err != nil {
		t.Fatalf("install: %v", err)
	}
	for _, cmd := range []string{"systemctl disable fah-client.service", "systemctl disable ecofold-daemon.service", "systemctl restart ecofold-daemon.service"} {
		if !e.sys.has(cmd) {
			t.Errorf("no se ejecutó %q", cmd)
		}
	}
	if e.sys.has("systemctl enable ecofold-daemon.service") {
		t.Error("activó el arranque aunque el usuario lo apagó")
	}
	if autostart.Enabled(e.autostartPath(t)) {
		t.Error("dejó la entrada de inicio de sesión")
	}
}

func TestInstallRejectsBadPayload(t *testing.T) {
	e := newTestEnv(t, false)
	e.in.bin.GUI = []byte("#!/bin/sh\n")
	if err := e.in.install(context.Background(), defaultAnswers()); err == nil {
		t.Fatal("instaló un binario que no es ELF")
	}
	if e.in.exists(pathDaemon) {
		t.Error("escribió archivos antes de validar el payload")
	}
}

// TestInstallRejectsTamperedFAH: a download whose hash does not match stops
// the installation before Folding@home is written.
func TestInstallRejectsTamperedFAH(t *testing.T) {
	e := newTestEnv(t, false)
	e.in.fahSHA256 = strings.Repeat("0", 64)
	if err := e.in.install(context.Background(), defaultAnswers()); err == nil {
		t.Fatal("aceptó una descarga con otro hash")
	}
	if e.in.exists(pathFAHClient) || e.sys.has("systemctl daemon-reload") {
		t.Error("siguió instalando tras el hash distinto")
	}
}

func TestUninstall(t *testing.T) {
	e := newTestEnv(t, false)
	ctx := context.Background()
	if err := e.in.install(ctx, defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := e.in.uninstall(ctx, true); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	for _, p := range []string{pathDaemon, pathGUI, pathDaemonUnit, pathMenuEntry, pathIcon, pathFAHClient, pathFAHUnit, pathManifest} {
		if e.in.exists(p) {
			t.Errorf("quedó %s", p)
		}
	}
	for _, d := range fahDirs {
		if e.in.exists(d) {
			t.Errorf("quedó %s", d)
		}
	}
	if autostart.Enabled(e.autostartPath(t)) {
		t.Error("quedó la entrada de inicio de sesión")
	}
	for _, cmd := range []string{"systemctl disable --now ecofold-daemon.service", "systemctl disable --now fah-client.service", "userdel fah-client"} {
		if !e.sys.has(cmd) {
			t.Errorf("no se ejecutó %q", cmd)
		}
	}
}

// TestUninstallKeepsFAH: without removeFAH, or when FAH was not ours,
// Folding@home stays.
func TestUninstallKeepsFAH(t *testing.T) {
	e := newTestEnv(t, false)
	ctx := context.Background()
	if err := e.in.install(ctx, defaultAnswers()); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := e.in.uninstall(ctx, false); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if !e.in.exists(pathFAHClient) || e.sys.has("userdel fah-client") {
		t.Fatal("quitó Folding@home sin que se pidiera")
	}
}

// TestInstallPassesIdentity: the name reaches a Folding@home that was
// already running, through -setup-fah.
func TestInstallPassesIdentity(t *testing.T) {
	e := newTestEnv(t, true)
	a := defaultAnswers()
	a.FAH = fahIdentity{User: "Stellexd"}
	if err := e.in.install(context.Background(), a); err != nil {
		t.Fatalf("install: %v", err)
	}
	if !e.sys.has("ecofold-daemon -setup-fah -setup-fah-user Stellexd -setup-fah-team 0") {
		t.Fatalf("comandos: %q", e.sys.commands)
	}
}
