//go:build linux

package main

import (
	"testing"

	"github.com/Stellexd/ecofold/internal/ipc"
)

// TestSocketGroupMatchesDaemon: the group the installer creates must be the
// one the daemon gives the socket to.
func TestSocketGroupMatchesDaemon(t *testing.T) {
	if socketGroup != ipc.DefaultGroup {
		t.Fatalf("socketGroup = %q, ipc.DefaultGroup = %q", socketGroup, ipc.DefaultGroup)
	}
}
