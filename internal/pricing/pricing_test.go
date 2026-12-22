package pricing

import (
	"math"
	"strings"
	"testing"

	"github.com/exitclock/exitclock/internal/catalog"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.005 }

func TestDefaultMatchesCatalog(t *testing.T) {
	p := Default()
	for _, cp := range catalog.Default().Providers {
		prov, ok := p.Providers[cp.ID]
		if !ok {
			t.Errorf("no prices for catalog provider %s", cp.ID)
			continue
		}
		if len(prov.Servers) == 0 {
			t.Errorf("%s has no server prices", cp.ID)
		}
	}
	if len(p.Providers) != len(catalog.Default().Providers) {
		t.Errorf("prices list %d providers, catalog %d", len(p.Providers), len(catalog.Default().Providers))
	}
}

func TestCheapest(t *testing.T) {
	p := Default()
	for _, tc := range []struct {
		provider string
		need     Need
		plan     string
		monthly  float64
	}{
		{"hetzner", Need{VCPU: 4, RAMGB: 16}, "CX43", 16.49},
		{"hetzner", Need{VCPU: 4, RAMGB: 8, AllowArm: true}, "CX33", 8.99},
		{"hetzner", Need{VCPU: 4, RAMGB: 16, Dedicated: true}, "CCX23", 86.49},
		{"ovh", Need{VCPU: 2, RAMGB: 16}, "r3-16", 56},
		{"scaleway", Need{VCPU: 4, RAMGB: 16, Dedicated: true}, "POP2-4C-16G", 0.147 * 730},
		{"scaleway", Need{VCPU: 1, RAMGB: 2}, "PLAY2-PICO", 0.014 * 730},
	} {
		pl, ok := p.Cheapest(tc.provider, tc.need)
		if !ok || pl.Name != tc.plan || !near(p.Monthly(pl.Price), tc.monthly) {
			t.Errorf("%s %+v: got %s %.2f (ok=%v), want %s %.2f", tc.provider, tc.need, pl.Name, p.Monthly(pl.Price), ok, tc.plan, tc.monthly)
		}
		if pl.Source == "" || pl.Family == "" {
			t.Errorf("%s: plan lacks family or source", pl.Name)
		}
	}
	if _, ok := p.Cheapest("hetzner", Need{VCPU: 1000, RAMGB: 1}); ok {
		t.Error("found a plan with 1000 vCPUs")
	}
	if _, ok := p.Cheapest("nope", Need{VCPU: 1, RAMGB: 1}); ok {
		t.Error("found a plan for an unknown provider")
	}
}

func TestUnit(t *testing.T) {
	p := Default()
	if v, ok := p.Unit("scaleway", UnitPublicIPv4); !ok || !near(v, 2.92) {
		t.Errorf("scaleway ipv4 = %v %v, want 2.92", v, ok)
	}
	if v, ok := p.Unit("hetzner", UnitPublicIPv4); !ok || v != 0 {
		t.Errorf("hetzner ipv4 = %v %v, want 0 (included)", v, ok)
	}
	if _, ok := p.Unit("hetzner", UnitBlockStorageGB); ok {
		t.Error("hetzner block storage price should be absent until verified")
	}
	if v, ok := p.Unit("ovh", UnitBlockStorageGB); !ok || v <= 0 {
		t.Errorf("ovh block storage = %v %v, want a positive price", v, ok)
	}
}

func TestToEUR(t *testing.T) {
	p := Default()
	if v, err := p.ToEUR(109.89, "USD"); err != nil || !near(v, 100) {
		t.Errorf("109.89 USD = %v %v, want 100", v, err)
	}
	if v, err := p.ToEUR(5, "EUR"); err != nil || v != 5 {
		t.Errorf("EUR passthrough = %v %v", v, err)
	}
	for _, c := range []string{"", "JPY"} {
		if _, err := p.ToEUR(1, c); err == nil {
			t.Errorf("currency %q converted without a rate", c)
		}
	}
}

func TestParseRejectsBadData(t *testing.T) {
	const head = "hours_per_month: 730\nfx: {rate: {USD: 1.1}, date: d, source: s}\n"
	for name, tc := range map[string]struct{ yaml, want string }{
		"both prices":   {head + "providers:\n  x:\n    checked: d\n    units:\n      public_ipv4: {eur: 1, eur_hour: 1, source: s}\n", "exactly one"},
		"no price":      {head + "providers:\n  x:\n    checked: d\n    units:\n      public_ipv4: {source: s}\n", "exactly one"},
		"unknown unit":  {head + "providers:\n  x:\n    checked: d\n    units:\n      gpu: {eur: 1, source: s}\n", `unknown unit "gpu"`},
		"no source":     {head + "providers:\n  x:\n    checked: d\n    units:\n      public_ipv4: {eur: 1}\n", "missing source"},
		"no checked":    {head + "providers:\n  x: {}\n", "missing checked"},
		"bad plan":      {head + "providers:\n  x:\n    checked: d\n    servers:\n      - {family: f, source: s, plans: [{name: a, vcpu: 0, ram_gb: 1, eur: 1}]}\n", "needs name, vcpu"},
		"negative":      {head + "providers:\n  x:\n    checked: d\n    units:\n      public_ipv4: {eur: -1, source: s}\n", "negative"},
		"unknown field": {head + "colour: blue\n", "colour"},
		"no fx source":  {"hours_per_month: 730\nfx: {rate: {USD: 1.1}}\n", "fx needs date"},
	} {
		_, err := Parse([]byte(tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want error containing %q", name, err, tc.want)
		}
	}
}
