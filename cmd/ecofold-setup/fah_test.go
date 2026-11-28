package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type tarEntry struct {
	name string
	body string
	typ  byte
}

func makeTar(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: typ}
		if typ != tar.TypeReg {
			h.Size = 0
			h.Linkname = "/etc/shadow"
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractFAHTar(t *testing.T) {
	data := makeTar(t, []tarEntry{
		{name: "fah-client_8.5.6-64bit-release/README.md", body: "readme"},
		{name: "fah-client_8.5.6-64bit-release/fah-client", body: "ELF"},
		{name: "fah-client_8.5.6-64bit-release/fah-client.service", body: "[Unit]"},
	})
	got, err := extractFAHTar(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("extractFAHTar: %v", err)
	}
	if string(got.Client) != "ELF" || string(got.Unit) != "[Unit]" {
		t.Fatalf("got %q / %q", got.Client, got.Unit)
	}
}

// TestExtractFAHTarIgnoresTricks: links, nested folders and files outside
// the top folder are not taken, so a missing real file is an error.
func TestExtractFAHTarIgnoresTricks(t *testing.T) {
	data := makeTar(t, []tarEntry{
		{name: "fah/fah-client", typ: tar.TypeSymlink},
		{name: "fah/deep/fah-client.service", body: "[Unit]"},
		{name: "fah-client", body: "top level"},
		{name: "../fah-client.service", body: "escape"},
	})
	if _, err := extractFAHTar(bytes.NewReader(data)); err == nil {
		t.Fatal("extractFAHTar aceptó un archivo sin las entradas reales")
	}
}

func TestExtractFAHTarTooLarge(t *testing.T) {
	data := makeTar(t, []tarEntry{
		{name: "fah/fah-client", body: "ELF"},
		{name: "fah/fah-client.service", body: strings.Repeat("x", maxFAHUnit+1)},
	})
	if _, err := extractFAHTar(bytes.NewReader(data)); err == nil {
		t.Fatal("extractFAHTar aceptó una unidad demasiado grande")
	}
}

func TestDownloadFAH(t *testing.T) {
	body := []byte("archivo de prueba")
	sum := sha256.Sum256(body)
	good := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	ctx := context.Background()

	got, err := downloadFAH(ctx, srv.Client(), srv.URL+"/fah", good)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("descarga correcta: %q, %v", got, err)
	}
	if _, err := downloadFAH(ctx, srv.Client(), srv.URL+"/fah", strings.Repeat("0", 64)); err == nil ||
		!strings.Contains(err.Error(), "does not match") {
		t.Fatalf("hash distinto: err = %v", err)
	}
	if _, err := downloadFAH(ctx, srv.Client(), srv.URL+"/missing", good); err == nil {
		t.Fatal("aceptó un 404")
	}
}

func TestFAHConfigXML(t *testing.T) {
	if got := string(fahConfigXML(fahIdentity{})); !strings.Contains(got, `<cpus v="0"/>`) ||
		strings.Contains(got, "<user") || strings.Contains(got, "<team") {
		t.Fatalf("anónimo:\n%s", got)
	}
	got := string(fahConfigXML(fahIdentity{User: `Ana "<x>" & co`, Team: 1066107}))
	if !strings.Contains(got, `<user v="Ana &#34;&lt;x&gt;&#34; &amp; co"/>`) || !strings.Contains(got, `<team v="1066107"/>`) {
		t.Fatalf("con identidad:\n%s", got)
	}
}

func TestParseFAHUserAndTeam(t *testing.T) {
	if u, err := parseFAHUser("  Ana Pérez  "); err != nil || u != "Ana Pérez" {
		t.Errorf("parseFAHUser = %q, %v", u, err)
	}
	for _, bad := range []string{"a\tb", "a\x00b", strings.Repeat("a", maxFAHUser+1)} {
		if _, err := parseFAHUser(bad); err == nil {
			t.Errorf("parseFAHUser aceptó %q", bad)
		}
	}
	if n, err := parseFAHTeam(""); err != nil || n != 0 {
		t.Errorf("equipo vacío = %d, %v", n, err)
	}
	if n, err := parseFAHTeam(" 223518 "); err != nil || n != 223518 {
		t.Errorf("equipo = %d, %v", n, err)
	}
	for _, bad := range []string{"-1", "abc", "9999999999"} {
		if _, err := parseFAHTeam(bad); err == nil {
			t.Errorf("parseFAHTeam aceptó %q", bad)
		}
	}
}

// TestExtractFAHReal checks the real archive when ECOFOLD_FAH_ARCHIVE points
// to it (downloaded by hand from fahURL); it is skipped otherwise.
func TestExtractFAHReal(t *testing.T) {
	p := os.Getenv("ECOFOLD_FAH_ARCHIVE")
	if p == "" {
		t.Skip("ECOFOLD_FAH_ARCHIVE not set")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != fahSHA256 {
		t.Fatal("el archivo no tiene el hash fijado")
	}
	got, err := extractFAH(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got.Client, []byte("\x7fELF")) || !bytes.Contains(got.Unit, []byte("ExecStart=/usr/bin/fah-client")) {
		t.Fatalf("contenido inesperado: %d bytes de cliente, unidad %q", len(got.Client), got.Unit)
	}
}
