package fah

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ErrNoSupportedGPU is returned by SetupGPUFolding when FAH reports no
// supported GPU of the requested vendor. FAH detects GPUs a few seconds after
// it starts, so callers that just started the client should retry.
var ErrNoSupportedGPU = errors.New("fah: no supported GPU reported")

// maxSetupGPUs bounds the GPUs one setup enables; a snapshot listing more is
// not a real machine.
const maxSetupGPUs = 16

// GPUSetup is implemented by controllers that can switch Folding@home to
// GPU-only folding (FAH v8.3+ resource groups).
type GPUSetup interface {
	// SetupGPUFolding enables every supported GPU of vendor (FAH's lower
	// case "type", for example "nvidia") in the default resource group, sets
	// its "cpus" to 0 and returns the enabled GPU ids once FAH reports them.
	// It does not start folding.
	SetupGPUFolding(ctx context.Context, vendor string) ([]string, error)
}

var _ GPUSetup = (*ClientV8)(nil)

// setupSnapshot holds the fields SetupGPUFolding reads from the snapshot.
type setupSnapshot struct {
	Info struct {
		GPUs map[string]struct {
			Type      string `json:"type"`
			Supported bool   `json:"supported"`
		} `json:"gpus"`
	} `json:"info"`
	Groups map[string]struct {
		Config struct {
			CPUs json.RawMessage            `json:"cpus"`
			GPUs map[string]json.RawMessage `json:"gpus"`
		} `json:"config"`
	} `json:"groups"`
}

// parseSetupSnapshot decodes raw and returns the sorted ids of the supported
// GPUs of vendor.
func parseSetupSnapshot(raw []byte, vendor string) (setupSnapshot, []string, error) {
	var snap setupSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return snap, nil, fmt.Errorf("fah: invalid state snapshot: %w", err)
	}
	var ids []string
	for id, g := range snap.Info.GPUs {
		if g.Supported && strings.EqualFold(g.Type, vendor) && strings.HasPrefix(id, "gpu:") {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if len(ids) > maxSetupGPUs {
		ids = ids[:maxSetupGPUs]
	}
	return snap, ids, nil
}

// gpuSetupApplied reports whether the default group has every id enabled
// and cpus 0.
func gpuSetupApplied(snap setupSnapshot, ids []string) bool {
	g, ok := snap.Groups[""]
	if !ok || strings.TrimSpace(string(g.Config.CPUs)) != "0" {
		return false
	}
	for _, id := range ids {
		var gpu struct {
			Enabled bool `json:"enabled"`
		}
		if json.Unmarshal(g.Config.GPUs[id], &gpu) != nil || !gpu.Enabled {
			return false
		}
	}
	return true
}

// gpuSetupCommand builds the config command. FAH v8 deletes every named group
// missing from "groups" (see SetCPUs), so all of them are listed unchanged,
// and replaces a group's "gpus" as a whole, so the default group keeps the
// entries it already had.
func gpuSetupCommand(snap setupSnapshot, ids []string, now time.Time) ([]byte, error) {
	gpus := map[string]json.RawMessage{}
	if g, ok := snap.Groups[""]; ok {
		for id, v := range g.Config.GPUs {
			gpus[id] = v
		}
	}
	for _, id := range ids {
		gpus[id] = json.RawMessage(`{"enabled":true}`)
	}
	groups := map[string]any{}
	for name := range snap.Groups {
		groups[name] = map[string]any{}
	}
	groups[""] = map[string]any{"cpus": 0, "gpus": gpus}
	cmd, err := json.Marshal(map[string]any{
		"cmd":    "config",
		"time":   formatChangeTime(now),
		"config": map[string]any{"groups": groups},
	})
	if err != nil {
		return nil, fmt.Errorf("fah: encode command: %w", err)
	}
	return cmd, nil
}

// SetupGPUFolding implements GPUSetup. It needs a client with resource
// groups (v8.3+).
func (c *ClientV8) SetupGPUFolding(ctx context.Context, vendor string) ([]string, error) {
	ctx, cancel := c.withDefaultTimeout(ctx)
	defer cancel()
	now := c.changeTime("config")

	var ids []string
	err := c.do(ctx, "config", func(ws *wsConn) error {
		_, groups, raw, err := ws.readSnapshotRaw()
		if err != nil {
			return err
		}
		if groups == nil {
			return errors.New("fah: client has no resource groups (v8.3+ required)")
		}
		snap, found, err := parseSetupSnapshot(raw, vendor)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return ErrNoSupportedGPU
		}
		ids = found
		if gpuSetupApplied(snap, ids) {
			return nil
		}
		cmd, err := gpuSetupCommand(snap, ids, now)
		if err != nil {
			return err
		}
		return ws.writeFrame(opText, cmd)
	})
	if err != nil {
		return nil, err
	}
	return ids, c.confirmSetup(ctx, ids)
}

// confirmSetup polls the snapshot until the default group reports ids
// enabled and cpus 0, like confirm.
func (c *ClientV8) confirmSetup(ctx context.Context, ids []string) error {
	wait := confirmInterval
	for {
		var applied bool
		err := c.do(ctx, "config", func(ws *wsConn) error {
			_, _, raw, err := ws.readSnapshotRaw()
			if err != nil {
				return err
			}
			snap, _, err := parseSetupSnapshot(raw, "")
			applied = err == nil && gpuSetupApplied(snap, ids)
			return err
		})
		if err == nil && applied {
			return nil
		}
		if errors.Is(err, ErrClosed) {
			return fmt.Errorf("fah: gpu setup not confirmed: %w", ErrClosed)
		}
		t := time.NewTimer(wait)
		wait = min(2*wait, maxConfirmInterval)
		select {
		case <-ctx.Done():
			t.Stop()
			return fmt.Errorf("fah: gpu setup not confirmed: %w", ctx.Err())
		case <-t.C:
		}
	}
}

// identitySnapshot holds the global config fields SetIdentity checks.
type identitySnapshot struct {
	Config struct {
		User string          `json:"user"`
		Team json.RawMessage `json:"team"`
	} `json:"config"`
}

func identityApplied(raw []byte, user string, team int) bool {
	var snap identitySnapshot
	if json.Unmarshal(raw, &snap) != nil {
		return false
	}
	return snap.Config.User == user && strings.TrimSpace(string(snap.Config.Team)) == fmt.Sprint(team)
}

// SetIdentity sets the name and team Folding@home credits work to (the
// global "user" and "team" options) and returns nil once a fresh snapshot
// reports them. The command carries no "groups", so FAH leaves the resource
// groups alone (App::configure).
func (c *ClientV8) SetIdentity(ctx context.Context, user string, team int) error {
	if user == "" || len(user) > 400 || team < 0 {
		return fmt.Errorf("fah: invalid identity %q, team %d", user, team)
	}
	ctx, cancel := c.withDefaultTimeout(ctx)
	defer cancel()
	cmd, err := json.Marshal(map[string]any{
		"cmd":    "config",
		"time":   formatChangeTime(c.changeTime("config")),
		"config": map[string]any{"user": user, "team": team},
	})
	if err != nil {
		return fmt.Errorf("fah: encode command: %w", err)
	}
	err = c.do(ctx, "config", func(ws *wsConn) error {
		_, _, raw, err := ws.readSnapshotRaw()
		if err != nil {
			return err
		}
		if identityApplied(raw, user, team) {
			return nil
		}
		return ws.writeFrame(opText, cmd)
	})
	if err != nil {
		return err
	}
	wait := confirmInterval
	for {
		var applied bool
		err := c.do(ctx, "config", func(ws *wsConn) error {
			_, _, raw, err := ws.readSnapshotRaw()
			applied = err == nil && identityApplied(raw, user, team)
			return err
		})
		if err == nil && applied {
			return nil
		}
		if errors.Is(err, ErrClosed) {
			return fmt.Errorf("fah: identity not confirmed: %w", ErrClosed)
		}
		t := time.NewTimer(wait)
		wait = min(2*wait, maxConfirmInterval)
		select {
		case <-ctx.Done():
			t.Stop()
			return fmt.Errorf("fah: identity not confirmed: %w", ctx.Err())
		case <-t.C:
		}
	}
}
