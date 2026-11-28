package estimate

import (
	"math"
	"strings"
	"testing"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/cur"
	"github.com/exitclock/exitclock/internal/pricing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func sampleEstimate(t *testing.T) *Estimate {
	t.Helper()
	cat := catalog.Default()
	a := analysis.New(cat)
	if err := cur.ReadFile("../../testdata/cur2/sample.csv", a.Add); err != nil {
		t.Fatal(err)
	}
	e, err := Run(a.Result(), cat, pricing.Default())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func line(t *testing.T, p Provider, kind string) Line {
	t.Helper()
	for _, l := range p.Lines {
		if l.Kind.ID == kind {
			return l
		}
	}
	t.Fatalf("%s: no line for %s", p.Catalog.ID, kind)
	return Line{}
}

func provider(t *testing.T, e *Estimate, id string) Provider {
	t.Helper()
	for _, p := range e.Providers {
		if p.Catalog.ID == id {
			return p
		}
	}
	t.Fatalf("no provider %s", id)
	return Provider{}
}

func TestSampleTotals(t *testing.T) {
	e := sampleEstimate(t)
	const fx = 1.0989
	if !near(e.AWS, 895.32/fx) {
		t.Errorf("AWS = %.2f EUR, want %.2f", e.AWS, 895.32/fx)
	}
	if !near(e.EgressShare, 160/895.32) {
		t.Errorf("egress share = %.4f", e.EgressShare)
	}
	for _, p := range e.Providers {
		var sum float64
		for _, l := range p.Lines {
			sum += l.EU
			if !l.Priced && l.EU != l.AWS {
				t.Errorf("%s/%s unpriced but EU %.2f != AWS %.2f", p.Catalog.ID, l.Kind.ID, l.EU, l.AWS)
			}
		}
		if !near(sum, p.EU) {
			t.Errorf("%s: lines sum %.2f, total %.2f", p.Catalog.ID, sum, p.EU)
		}
		if p.PricedShare <= 0 || p.PricedShare > 1 {
			t.Errorf("%s: priced share %.2f", p.Catalog.ID, p.PricedShare)
		}
	}
}

func TestSampleHetzner(t *testing.T) {
	p := provider(t, sampleEstimate(t), "hetzner")
	// m6i.xlarge (4/16, dedicated) -> CCX23 86.49; c6i.2xlarge (8/16) -> CCX33 138.99.
	if c := line(t, p, "compute"); !c.Priced || !near(c.EU, 86.49+138.99) {
		t.Errorf("compute = %.2f (%s), want 225.48", c.EU, c.Basis)
	}
	// db.r6g.large (2/16, Arm allowed) -> CCX23 86.49 (cheapest dedicated with 16 GB).
	if c := line(t, p, "managed_sql"); !c.Priced || !near(c.EU, 86.49) || !strings.Contains(c.Basis, "self-managed") {
		t.Errorf("managed_sql = %.2f (%s)", c.EU, c.Basis)
	}
	// 1.79 TB egress is within 2 × 20 TB included.
	if c := line(t, p, "egress"); !c.Priced || c.EU != 0 {
		t.Errorf("egress = %.2f (%s), want 0", c.EU, c.Basis)
	}
	// 2000 GB -> base 6.49 + 1 TB × 0.0087 × 730.
	if c := line(t, p, "object_storage"); !near(c.EU, 6.49+0.0087*730) {
		t.Errorf("object_storage = %.2f", c.EU)
	}
	// Volumes have no published per-GB price.
	if c := line(t, p, "block_storage"); c.Priced {
		t.Errorf("block_storage priced: %s", c.Basis)
	}
	// Self-hosted NAT and Kubernetes control plane on the cheapest fitting servers.
	if c := line(t, p, "nat_gateway"); !c.Priced || !near(c.EU, 5.99) {
		t.Errorf("nat = %.2f (%s), want 5.99", c.EU, c.Basis)
	}
	if c := line(t, p, "managed_kubernetes"); !c.Priced || !near(c.EU, 3*5.99) {
		t.Errorf("kubernetes = %.2f (%s), want 17.97", c.EU, c.Basis)
	}
	if c := line(t, p, "load_balancer"); !near(c.EU, 7.49) {
		t.Errorf("lb = %.2f", c.EU)
	}
	if len(p.Blockers) != 3 { // DynamoDB, Lambda, SQS
		t.Errorf("blockers = %d, want 3", len(p.Blockers))
	}
}

func TestSampleScalewayManagedNotSelfHosted(t *testing.T) {
	p := provider(t, sampleEstimate(t), "scaleway")
	// Kapsule is managed; its price is not in the list, so it is carried.
	if c := line(t, p, "managed_kubernetes"); c.Priced {
		t.Errorf("scaleway kubernetes priced as self-hosted: %s", c.Basis)
	}
	if c := line(t, p, "block_storage"); !near(c.EU, 500*0.000118*730) {
		t.Errorf("block = %.2f", c.EU)
	}
	if len(p.Blockers) != 1 { // DynamoDB only
		t.Errorf("blockers = %d, want 1", len(p.Blockers))
	}
}

func TestRunErrors(t *testing.T) {
	cat, prices := catalog.Default(), pricing.Default()
	if _, err := Run(analysis.Result{Currencies: []string{"USD", "EUR"}}, cat, prices); err == nil {
		t.Error("mixed currencies accepted")
	}
	r := analysis.Result{Currencies: []string{"JPY"}, ByKind: map[string]float64{"compute": 1}}
	if _, err := Run(r, cat, prices); err == nil {
		t.Error("unknown currency accepted")
	}
}

func TestRunningTolerance(t *testing.T) {
	oct := analysis.Result{Months: []string{"2026-10"}}
	if h := oct.PeriodHours(); h != 744 {
		t.Fatalf("October hours = %v, want 744", h)
	}
	p := &pricer{periodHours: oct.PeriodHours()}
	for _, tc := range []struct{ hours, want float64 }{
		{744, 1}, {720, 1}, {3 * 744, 3}, {10 * 744, 10}, {50 * 744, 50},
		{372, 1}, // half a month still needs a server
		{0, 0},
	} {
		if got := p.running(tc.hours); got != tc.want {
			t.Errorf("running(%v) = %v, want %v", tc.hours, got, tc.want)
		}
	}
}

func TestUnpricedTypeGivesNoTrafficCredit(t *testing.T) {
	r := analysis.Result{
		Months: []string{"2026-10"}, Currencies: []string{"EUR"},
		ByKind:        map[string]float64{"compute": 100, "egress": 90},
		InstanceHours: map[string]map[string]float64{"compute": {"m5.large": 730, "x2gd.large": 730}},
		Usage:         map[string]map[string]float64{"egress": {"GB": 5000}},
	}
	e, err := Run(r, catalog.Default(), pricing.Default())
	if err != nil {
		t.Fatal(err)
	}
	h := provider(t, e, "hetzner")
	if c := line(t, h, "compute"); c.Priced {
		t.Fatalf("compute priced despite x2gd: %s", c.Basis)
	}
	if c := line(t, h, "egress"); !near(c.EU, 5) { // 5 TB × 1 EUR, no included traffic
		t.Errorf("egress = %.2f (%s), want 5", c.EU, c.Basis)
	}
}
