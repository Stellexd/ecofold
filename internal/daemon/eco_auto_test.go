package daemon

import "testing"

// TestAutoEcoWatts covers the automatic eco limit (85 % of the default
// limit, clamped to the device range) on GPUs of different sizes.
func TestAutoEcoWatts(t *testing.T) {
	for _, c := range []struct {
		name                 string
		defaultW, minW, maxW int
		want                 int
	}{
		// RTX 5060 as measured on CachyOS: 145 W default, 123-145 W range.
		{"rtx5060", 145, 123, 145, 123},
		// RTX 4090: 450 W default, 150-600 W range. 382.5 rounds up.
		{"rtx4090", 450, 150, 600, 383},
		// RTX 3060: 170 W default, 100-170 W range. 144.5 rounds up.
		{"rtx3060", 170, 100, 170, 145},
		// A card whose minimum is above 85 % keeps its minimum.
		{"min_above_85", 115, 105, 115, 105},
		// A minimum equal to the default leaves no room: eco = default.
		{"no_range", 70, 70, 70, 70},
		// No default reported: 85 % of the maximum.
		{"no_default", 0, 100, 200, 170},
		// A default above the maximum still lands inside the range.
		{"default_above_max", 400, 100, 300, 300},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := AutoEcoWatts(c.defaultW, c.minW, c.maxW); got != c.want {
				t.Fatalf("AutoEcoWatts(%d, %d, %d) = %d, se esperaba %d",
					c.defaultW, c.minW, c.maxW, got, c.want)
			}
		})
	}
}

// TestEcoWattsAutomaticByDefault: without -eco-watts the daemon caps a large
// GPU at 85 % of its default limit, not at a fixed 123 W.
func TestEcoWattsAutomaticByDefault(t *testing.T) {
	if DefaultConfig().EcoWatts != 0 {
		t.Fatalf("DefaultConfig().EcoWatts = %d, se esperaba 0 (automático)", DefaultConfig().EcoWatts)
	}
	h := newHarness(t, true)
	h.gpu.set(func(g *fakeGPU) {
		g.tel.MinPowerLimitW, g.tel.MaxPowerLimitW, g.tel.DefaultPowerLimitW = 150, 600, 450
		g.tel.PowerLimitW = 450
	})
	h.start(t)

	h.ticks(1, snapIdle)
	if h.log.count("gpu.Set(383)") != 1 {
		t.Fatalf("se esperaba Set(383), el 85 %% de 450 W: %v", h.log.all())
	}
	if got := h.d.Status().EcoWatts; got != 383 {
		t.Fatalf("eco = %d, se esperaba 383", got)
	}
}

// TestEcoWattsExplicitOverridesAuto: an explicit value is used as given (only
// clamped), whatever the GPU's default limit.
func TestEcoWattsExplicitOverridesAuto(t *testing.T) {
	h := newHarness(t, true)
	h.d.cfg.EcoWatts = 200
	h.gpu.set(func(g *fakeGPU) {
		g.tel.MinPowerLimitW, g.tel.MaxPowerLimitW, g.tel.DefaultPowerLimitW = 150, 600, 450
		g.tel.PowerLimitW = 450
	})
	h.start(t)

	h.ticks(1, snapIdle)
	if h.log.count("gpu.Set(200)") != 1 {
		t.Fatalf("se esperaba Set(200) por -eco-watts: %v", h.log.all())
	}
}

// TestNewNegativeEcoWattsIsAutomatic: a negative value is treated as
// automatic, as a zero one.
func TestNewNegativeEcoWattsIsAutomatic(t *testing.T) {
	h := newHarness(t, true)
	cfg := h.d.cfg
	cfg.EcoWatts = -5
	d, err := New(cfg, Deps{GPU: h.gpu, FAH: h.fah, Collector: h.col, Evaluator: h.eval})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if d.cfg.EcoWatts != 0 {
		t.Fatalf("cfg.EcoWatts = %d, se esperaba 0", d.cfg.EcoWatts)
	}
}
