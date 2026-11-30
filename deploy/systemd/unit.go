// Package systemd embeds EcoFold's systemd unit so the installer
// (cmd/ecofold-setup) ships the same file that is reviewed in this folder.
package systemd

import _ "embed"

// DaemonUnitName is the unit's file name.
const DaemonUnitName = "ecofold-daemon.service"

// DaemonUnit is ecofold-daemon.service.
//
//go:embed ecofold-daemon.service
var DaemonUnit []byte
