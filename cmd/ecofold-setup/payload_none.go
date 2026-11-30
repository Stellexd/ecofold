//go:build !bundle

package main

// Without -tags bundle the installer carries no binaries and needs
// -from-dir (for example -from-dir bin after `make build`). This keeps
// `go build ./...` working without the payload.
var (
	embeddedDaemon []byte
	embeddedGUI    []byte
)
