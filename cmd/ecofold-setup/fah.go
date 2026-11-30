package main

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The Folding@home client the installer downloads: the official Linux build
// from download.foldingathome.org. FAH publishes no checksum or signature for
// it, so the SHA-256 is pinned here (measured 2026-11-28). A new FAH version
// means a new URL and hash in a reviewed commit, never a download of
// "latest".
const (
	fahVersion = "8.5.6"
	fahURL     = "https://download.foldingathome.org/releases/public/fah-client/debian-10-64bit/release/fah-client_8.5.6-64bit-release.tar.bz2"
	fahSHA256  = "27de4698d2759f05e8f61642a4719417e1c2c9c8ead02ee2e668b02881600ec1"

	// maxFAHDownload caps the archive (4 MB today) and maxFAHEntry each file
	// taken from it (the client is 10 MB unpacked).
	maxFAHDownload = 64 << 20
	maxFAHEntry    = 64 << 20
	maxFAHUnit     = 64 << 10

	fahDownloadTimeout = 5 * time.Minute
)

// fahFiles are the two files the installer takes from the FAH archive.
type fahFiles struct {
	Client []byte // the fah-client binary
	Unit   []byte // the official fah-client.service
}

// downloadFAH fetches url and returns its body once its SHA-256 matches
// want. Anything else is an error: a mismatch is never installed.
func downloadFAH(ctx context.Context, client *http.Client, url, want string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fahDownloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ecofold-setup")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download Folding@home: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download Folding@home: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFAHDownload+1))
	if err != nil {
		return nil, fmt.Errorf("download Folding@home: %w", err)
	}
	if len(body) > maxFAHDownload {
		return nil, fmt.Errorf("download Folding@home: larger than %d bytes", maxFAHDownload)
	}
	sum := sha256.Sum256(body)
	if got := hex.EncodeToString(sum[:]); got != want {
		return nil, fmt.Errorf("download Folding@home: SHA-256 %s does not match the pinned %s", got, want)
	}
	return body, nil
}

// extractFAH reads the client binary and its unit from the bzip2-compressed
// tar archive.
func extractFAH(archive io.Reader) (fahFiles, error) {
	return extractFAHTar(bzip2.NewReader(archive))
}

// extractFAHTar reads fah-client and fah-client.service from the top folder
// of an uncompressed tar stream. Other entries are skipped; nothing is
// written to disk here.
func extractFAHTar(r io.Reader) (fahFiles, error) {
	var out fahFiles
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out, fmt.Errorf("read Folding@home archive: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		dir, name := path.Split(path.Clean(h.Name))
		top := strings.Trim(dir, "/")
		if top == "" || top == "." || top == ".." || strings.Contains(top, "/") {
			continue // only files right inside the archive's top folder
		}
		var limit int64
		var dst *[]byte
		switch name {
		case "fah-client":
			limit, dst = maxFAHEntry, &out.Client
		case "fah-client.service":
			limit, dst = maxFAHUnit, &out.Unit
		default:
			continue
		}
		if h.Size > limit {
			return out, fmt.Errorf("read Folding@home archive: %s is %d bytes", name, h.Size)
		}
		data, err := io.ReadAll(io.LimitReader(tr, limit+1))
		if err != nil {
			return out, fmt.Errorf("read Folding@home archive: %w", err)
		}
		*dst = data
	}
	if len(out.Client) == 0 || len(out.Unit) == 0 {
		return out, errors.New("read Folding@home archive: fah-client or fah-client.service missing")
	}
	return out, nil
}

// fahIdentity is who Folding@home folds for. The zero value folds as
// Anonymous in team 0.
type fahIdentity struct {
	User string
	Team int
}

// maxFAHUser bounds the FAH user name.
const maxFAHUser = 100

// parseFAHUser validates a FAH user name typed at the prompt. Empty means
// Anonymous.
func parseFAHUser(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxFAHUser {
		return "", fmt.Errorf("the name must be at most %d characters", maxFAHUser)
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) && r != ' ' {
			return "", errors.New("the name cannot contain control characters or tabs")
		}
	}
	return s, nil
}

// parseFAHTeam validates a FAH team number. Empty means team 0.
func parseFAHTeam(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 2147483647 {
		return 0, errors.New("the team must be a number from 0 to 2147483647")
	}
	return n, nil
}

// fahConfigXML is the first-run /etc/fah-client/config.xml. FAH reads it on
// every start, but values set later in Web Control (stored in client.db)
// win, so it only sets the starting point: no CPU folding (the default
// resource group takes "cpus" from here on its first run), and the identity.
// GPUs are enabled afterwards through the API (ecofold-daemon -setup-fah),
// because config.xml cannot name them before FAH detects them.
func fahConfigXML(id fahIdentity) []byte {
	var b strings.Builder
	b.WriteString("<config>\n")
	b.WriteString("  <!-- Written by ecofold-setup: fold on the GPU only. -->\n")
	b.WriteString("  <cpus v=\"0\"/>\n")
	if id.User != "" {
		b.WriteString("  <user v=\"")
		_ = xml.EscapeText(&b, []byte(id.User))
		b.WriteString("\"/>\n")
	}
	if id.Team != 0 {
		fmt.Fprintf(&b, "  <team v=\"%d\"/>\n", id.Team)
	}
	b.WriteString("</config>\n")
	return []byte(b.String())
}
