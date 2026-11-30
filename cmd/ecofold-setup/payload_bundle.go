//go:build bundle

package main

import _ "embed"

// The binaries `make dist` builds into payload/ before compiling the
// installer with -tags bundle.
var (
	//go:embed payload/ecofold-daemon
	embeddedDaemon []byte
	//go:embed payload/ecofold-gui
	embeddedGUI []byte
)
