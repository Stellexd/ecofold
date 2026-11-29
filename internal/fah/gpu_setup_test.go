package fah

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// gpuGroup is one resource group of gpuState.
type gpuGroup struct {
	CPUs int                        `json:"cpus"`
	GPUs map[string]json.RawMessage `json:"gpus"`
}

// gpuState is a fake FAH v8 client for SetupGPUFolding. It applies config
// commands like fah-client-bastet: named groups missing from "groups" are
// deleted, and each key of a group's dict replaces that key as a whole
// (Config::configure), so "gpus" is replaced, not merged.
type gpuState struct {
	mu       sync.Mutex
	info     string // JSON of info.gpus
	groups   map[string]*gpuGroup
	ignore   bool
	commands int
	user     string
	team     int
}

func (st *gpuState) snapshot() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	groups := map[string]any{}
	for name, g := range st.groups {
		groups[name] = map[string]any{"config": map[string]any{"paused": true, "cpus": g.CPUs, "gpus": g.GPUs}}
	}
	b, _ := json.Marshal(groups)
	user := st.user
	if user == "" {
		user = "Anonymous"
	}
	cfg, _ := json.Marshal(map[string]any{"user": user, "team": st.team, "passkey": "", "cause": "any"})
	return `{"info":{"version":"8.5.6","cpus":12,"gpus":` + st.info + `},"config":` + string(cfg) +
		`,"groups":` + string(b) + `,"units":[]}`
}

func (st *gpuState) apply(payload []byte) {
	var cmd struct {
		Cmd    string `json:"cmd"`
		Config struct {
			Groups map[string]map[string]json.RawMessage `json:"groups"`
			User   *string                               `json:"user"`
			Team   *int                                  `json:"team"`
		} `json:"config"`
	}
	if json.Unmarshal(payload, &cmd) != nil || cmd.Cmd != "config" {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.commands++
	if st.ignore {
		return
	}
	if cmd.Config.User != nil {
		st.user = *cmd.Config.User
	}
	if cmd.Config.Team != nil {
		st.team = *cmd.Config.Team
	}
	if cmd.Config.Groups == nil {
		return
	}
	for name := range st.groups {
		if _, ok := cmd.Config.Groups[name]; !ok && name != "" {
			delete(st.groups, name)
		}
	}
	for name, keys := range cmd.Config.Groups {
		g := st.groups[name]
		if g == nil {
			g = &gpuGroup{GPUs: map[string]json.RawMessage{}}
			st.groups[name] = g
		}
		if raw, ok := keys["cpus"]; ok {
			_ = json.Unmarshal(raw, &g.CPUs)
		}
		if raw, ok := keys["gpus"]; ok {
			g.GPUs = map[string]json.RawMessage{}
			_ = json.Unmarshal(raw, &g.GPUs)
		}
	}
}

func (st *gpuState) serve(sc *serverConn) {
	if sc.upgrade() != nil || sc.sendText(st.snapshot()) != nil {
		return
	}
	for {
		op, payload, err := sc.readFrame()
		if err != nil {
			return
		}
		switch op {
		case opClose:
			_ = sc.send(frame(true, opClose, payload))
			return
		case opText:
			st.apply(payload)
		}
	}
}

func newGPUClient(t *testing.T, st *gpuState) *ClientV8 {
	t.Helper()
	srv := startFakeFAH(t, st.serve)
	c, err := NewClientV8(srv.endpoint)
	if err != nil {
		t.Fatalf("NewClientV8: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

const twoGPUsInfo = `{
	"gpu:01:00:00":{"type":"nvidia","description":"GeForce RTX 5060","supported":true,"cuda":{}},
	"gpu:02:00:00":{"type":"amd","supported":true},
	"gpu:03:00:00":{"type":"nvidia","supported":false}}`

// TestSetupGPUFoldingEnablesNvidiaAndZeroCPUs: a fresh client (cpus 11, no
// GPU enabled) ends with the supported NVIDIA GPU enabled and cpus 0; other
// vendors, unsupported GPUs and other groups are left alone.
func TestSetupGPUFoldingEnablesNvidiaAndZeroCPUs(t *testing.T) {
	st := &gpuState{info: twoGPUsInfo, groups: map[string]*gpuGroup{
		"":       {CPUs: 11, GPUs: map[string]json.RawMessage{"gpu:09:00:00": json.RawMessage(`{"enabled":true}`)}},
		"/night": {CPUs: 4, GPUs: map[string]json.RawMessage{}},
	}}
	c := newGPUClient(t, st)

	ids, err := c.SetupGPUFolding(context.Background(), "nvidia")
	if err != nil {
		t.Fatalf("SetupGPUFolding: %v", err)
	}
	if !slices.Equal(ids, []string{"gpu:01:00:00"}) {
		t.Fatalf("ids = %v", ids)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	def := st.groups[""]
	if def.CPUs != 0 {
		t.Errorf("cpus = %d, se esperaba 0", def.CPUs)
	}
	if string(def.GPUs["gpu:01:00:00"]) != `{"enabled":true}` {
		t.Errorf("gpu:01:00:00 = %s", def.GPUs["gpu:01:00:00"])
	}
	if _, ok := def.GPUs["gpu:09:00:00"]; !ok {
		t.Error("se perdió la entrada gpu:09:00:00 que ya existía")
	}
	if _, ok := def.GPUs["gpu:02:00:00"]; ok {
		t.Error("se activó la GPU AMD")
	}
	if g := st.groups["/night"]; g == nil || g.CPUs != 4 {
		t.Errorf("grupo /night = %+v, debía quedar igual", g)
	}
}

// TestSetupGPUFoldingAlreadyApplied sends no command when nothing changes.
func TestSetupGPUFoldingAlreadyApplied(t *testing.T) {
	st := &gpuState{info: twoGPUsInfo, groups: map[string]*gpuGroup{
		"": {CPUs: 0, GPUs: map[string]json.RawMessage{"gpu:01:00:00": json.RawMessage(`{"enabled":true}`)}},
	}}
	c := newGPUClient(t, st)
	if _, err := c.SetupGPUFolding(context.Background(), "nvidia"); err != nil {
		t.Fatalf("SetupGPUFolding: %v", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.commands != 0 {
		t.Fatalf("se enviaron %d comandos, se esperaba 0", st.commands)
	}
}

// TestSetupGPUFoldingNoGPU: before FAH detects the GPU it reports none, and
// the caller gets ErrNoSupportedGPU to retry.
func TestSetupGPUFoldingNoGPU(t *testing.T) {
	st := &gpuState{info: `{}`, groups: map[string]*gpuGroup{"": {CPUs: 11}}}
	c := newGPUClient(t, st)
	if _, err := c.SetupGPUFolding(context.Background(), "nvidia"); !errors.Is(err, ErrNoSupportedGPU) {
		t.Fatalf("err = %v, se esperaba ErrNoSupportedGPU", err)
	}
}

// TestSetupGPUFoldingNotConfirmed: a client that drops the command makes the
// call fail at the deadline instead of reporting success.
func TestSetupGPUFoldingNotConfirmed(t *testing.T) {
	st := &gpuState{info: twoGPUsInfo, ignore: true, groups: map[string]*gpuGroup{"": {CPUs: 11}}}
	c := newGPUClient(t, st)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := c.SetupGPUFolding(ctx, "nvidia"); err == nil {
		t.Fatal("SetupGPUFolding confirmó un cambio que FAH descartó")
	}
}

// TestSetIdentity: the name and team go to the global config and the
// resource groups are left alone.
func TestSetIdentity(t *testing.T) {
	st := &gpuState{info: twoGPUsInfo, groups: map[string]*gpuGroup{
		"":       {CPUs: 0},
		"/night": {CPUs: 4},
	}}
	c := newGPUClient(t, st)
	if err := c.SetIdentity(context.Background(), "Stellexd", 223518); err != nil {
		t.Fatalf("SetIdentity: %v", err)
	}
	st.mu.Lock()
	if st.user != "Stellexd" || st.team != 223518 || len(st.groups) != 2 {
		t.Fatalf("user %q team %d grupos %d", st.user, st.team, len(st.groups))
	}
	st.mu.Unlock()
	// Already applied: no second command.
	if err := c.SetIdentity(context.Background(), "Stellexd", 223518); err != nil {
		t.Fatalf("segundo SetIdentity: %v", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.commands != 1 {
		t.Fatalf("comandos = %d, se esperaba 1", st.commands)
	}
}

func TestSetIdentityNotConfirmed(t *testing.T) {
	st := &gpuState{info: twoGPUsInfo, ignore: true, groups: map[string]*gpuGroup{"": {}}}
	c := newGPUClient(t, st)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := c.SetIdentity(ctx, "Ana", 0); err == nil {
		t.Fatal("confirmó un cambio que FAH descartó")
	}
}
