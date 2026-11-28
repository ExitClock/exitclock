// Package estimate turns an analysed AWS bill into a monthly EUR estimate per
// EU provider. Items it cannot price are carried at their current AWS cost
// and counted, so the estimate never looks better than the data allows.
package estimate

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/pricing"
)

// Line is one service kind at one provider, all amounts EUR per month.
type Line struct {
	Kind   catalog.Kind
	AWS    float64
	EU     float64 // estimate, or AWS when not Priced
	Priced bool
	Effort string
	Basis  string // how EU was computed, or why it was not
}

// Provider is the estimate for one provider.
type Provider struct {
	Catalog     catalog.Provider
	Lines       []Line // largest AWS cost first
	AWS         float64
	EU          float64
	PricedShare float64 // share of AWS cost that was priced, 0..1
	Blockers    []Line
}

// Savings is AWS minus EU, per month.
func (p Provider) Savings() float64 { return p.AWS - p.EU }

// Estimate is the full comparison.
type Estimate struct {
	Currency    string // currency of the bill
	AWS         float64
	EgressShare float64 // share of comparable AWS cost that is data transfer out
	Providers   []Provider
}

// Run computes the estimate. The bill must be in a single currency that
// prices.ToEUR can convert.
func Run(r analysis.Result, cat *catalog.Catalog, prices *pricing.Prices) (*Estimate, error) {
	if len(r.Currencies) > 1 {
		return nil, fmt.Errorf("the exports mix currencies (%s); run them separately", strings.Join(r.Currencies, ", "))
	}
	currency := ""
	if len(r.Currencies) == 1 {
		currency = r.Currencies[0]
	}
	eur := func(v float64) (float64, error) { return prices.ToEUR(v, currency) }

	months := float64(len(r.Months))
	if months == 0 {
		months = 1
	}
	est := &Estimate{Currency: currency}
	awsByKind := map[string]float64{}
	for _, id := range r.KindsByCost() {
		k := cat.Kinds[id]
		if k.Dropped {
			continue
		}
		v, err := eur(r.ByKind[id] / months)
		if err != nil {
			return nil, err
		}
		awsByKind[id] = v
		est.AWS += v
	}
	if est.AWS > 0 {
		est.EgressShare = awsByKind["egress"] / est.AWS
	}

	for _, cp := range cat.Providers {
		pe := Provider{Catalog: cp, AWS: est.AWS}
		ctx := &pricer{r: r, prices: prices, provider: cp.ID, cp: cp, periodHours: r.PeriodHours()}
		// Compute first: it determines included traffic for egress.
		ids := make([]string, 0, len(awsByKind))
		for id := range awsByKind {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			if (ids[i] == "compute") != (ids[j] == "compute") {
				return ids[i] == "compute"
			}
			return ids[i] < ids[j]
		})
		var priced float64
		for _, id := range ids {
			k := cat.Kinds[id]
			l := Line{Kind: k, AWS: awsByKind[id], Effort: cp.Effort(k)}
			switch {
			case l.Effort == catalog.EffortBlocker:
				l.Basis = "no equivalent at this provider; carried at AWS cost"
			case pricers[id] == nil:
				l.Basis = "not in the price list yet; carried at AWS cost"
			default:
				l.EU, l.Basis, l.Priced = pricers[id](ctx)
				if !l.Priced && l.Basis == "" {
					l.Basis = "price not published on the checked pages; carried at AWS cost"
				}
			}
			if !l.Priced {
				l.EU = l.AWS
			} else {
				priced += l.AWS
			}
			pe.EU += l.EU
			pe.Lines = append(pe.Lines, l)
			if l.Effort == catalog.EffortBlocker {
				pe.Blockers = append(pe.Blockers, l)
			}
		}
		sort.SliceStable(pe.Lines, func(i, j int) bool { return pe.Lines[i].AWS > pe.Lines[j].AWS })
		if est.AWS > 0 {
			pe.PricedShare = priced / est.AWS
		}
		est.Providers = append(est.Providers, pe)
	}
	return est, nil
}

// pricer carries per-provider state while pricing one bill.
type pricer struct {
	r           analysis.Result
	prices      *pricing.Prices
	provider    string
	cp          catalog.Provider
	periodHours float64
	includedTB  float64 // traffic included with the servers priced so far
}

func (p *pricer) unit(key string) (float64, bool) { return p.prices.Unit(p.provider, key) }

// running converts usage hours into a count of always-on units over the
// export's real calendar hours, so 31-day months do not add a phantom unit.
func (p *pricer) running(hours float64) float64 {
	return math.Ceil(hours/p.periodHours - 0.01)
}

// pricers price one kind at one provider: EUR per month, basis, ok.
var pricers = map[string]func(*pricer) (float64, string, bool){
	"compute":     func(p *pricer) (float64, string, bool) { return p.servers("compute", true) },
	"managed_sql": func(p *pricer) (float64, string, bool) { return p.servers("managed_sql", false) },
	"cache":       func(p *pricer) (float64, string, bool) { return p.servers("cache", false) },
	"search":      func(p *pricer) (float64, string, bool) { return p.servers("search", false) },
	"block_storage": func(p *pricer) (float64, string, bool) {
		return p.perUnit("block_storage", "GB-Mo", pricing.UnitBlockStorageGB, "GB")
	},
	"snapshot": func(p *pricer) (float64, string, bool) {
		return p.perUnit("snapshot", "GB-Mo", pricing.UnitSnapshotGB, "GB")
	},
	"public_ip": func(p *pricer) (float64, string, bool) {
		return p.perRunning("public_ip", pricing.UnitPublicIPv4, "public IPv4")
	},
	"load_balancer": func(p *pricer) (float64, string, bool) {
		return p.perRunning("load_balancer", pricing.UnitLoadBalancer, "load balancer (smallest plan)")
	},
	"object_storage":     (*pricer).objectStorage,
	"egress":             (*pricer).egress,
	"nat_gateway":        (*pricer).natGateway,
	"managed_kubernetes": (*pricer).kubernetes,
}

// servers sizes one server per running AWS instance and prices the cheapest
// plan that fits. countTraffic adds the plans' included traffic.
func (p *pricer) servers(kind string, countTraffic bool) (float64, string, bool) {
	hours := p.r.InstanceHours[kind]
	if len(hours) == 0 {
		return 0, "no instance usage in the export", false
	}
	types := make([]string, 0, len(hours))
	for t := range hours {
		types = append(types, t)
	}
	sort.Strings(types)
	var total, trafficTB float64
	var basis []string
	for _, t := range types {
		spec, ok := ParseInstanceType(t)
		if !ok {
			return 0, fmt.Sprintf("instance type %s is not estimated yet; carried at AWS cost", t), false
		}
		n := p.running(hours[t])
		if n == 0 {
			continue
		}
		plan, ok := p.prices.Cheapest(p.provider, pricing.Need{
			VCPU: spec.VCPU, RAMGB: spec.RAMGB, Dedicated: !spec.Burstable, AllowArm: spec.Arm,
		})
		if !ok {
			return 0, fmt.Sprintf("no plan with %g vCPU / %g GB in the price list", spec.VCPU, spec.RAMGB), false
		}
		total += n * p.prices.Monthly(plan.Price)
		trafficTB += n * p.familyTrafficTB(plan)
		basis = append(basis, fmt.Sprintf("%g× %s for %s", n, plan.Name, t))
	}
	// Credit traffic only once every instance type was priced.
	if countTraffic {
		p.includedTB += trafficTB
	}
	note := ""
	if kind != "compute" {
		note = " (self-managed on servers)"
	}
	return total, strings.Join(basis, ", ") + note, true
}

func (p *pricer) familyTrafficTB(plan pricing.Plan) float64 {
	for _, f := range p.prices.Providers[p.provider].Servers {
		if f.Family == plan.Family {
			return f.TrafficTB
		}
	}
	return 0
}

// perUnit prices monthly usage in usageUnit at the provider's unit price.
func (p *pricer) perUnit(kind, usageUnit, priceKey, label string) (float64, string, bool) {
	price, ok := p.unit(priceKey)
	if !ok {
		return 0, "", false
	}
	q := p.r.MonthlyUsage(kind, usageUnit)
	return q * price, fmt.Sprintf("%.0f %s × %.4f EUR", q, label, price), true
}

// perRunning prices always-on units (IPs, load balancers) from their hours.
func (p *pricer) perRunning(kind, priceKey, label string) (float64, string, bool) {
	price, ok := p.unit(priceKey)
	if !ok {
		return 0, "", false
	}
	n := p.running(p.r.Usage[kind][analysis.UnitHours])
	return n * price, fmt.Sprintf("%g× %s", n, label), true
}

func (p *pricer) objectStorage() (float64, string, bool) {
	gb := p.r.MonthlyUsage("object_storage", "GB-Mo")
	if price, ok := p.unit(pricing.UnitObjectStorageGB); ok {
		return gb * price, fmt.Sprintf("%.0f GB × %.4f EUR", gb, price), true
	}
	base, okBase := p.unit(pricing.UnitObjectStorageBase)
	perTB, okTB := p.unit(pricing.UnitObjectStorageTB)
	if okBase && okTB {
		extra := math.Max(0, gb/1000-1)
		return base + extra*perTB, fmt.Sprintf("base incl. 1 TB + %.2f TB × %.2f EUR", extra, perTB), true
	}
	return 0, "", false
}

func (p *pricer) egress() (float64, string, bool) {
	price, ok := p.unit(pricing.UnitEgressTB)
	if !ok {
		return 0, "", false
	}
	tb := p.r.MonthlyUsage("egress", "GB") / 1000
	extra := math.Max(0, tb-p.includedTB)
	return extra * price, fmt.Sprintf("%.2f TB out, %.0f TB included with servers", tb, p.includedTB), true
}

// natGateway: only providers where NAT is self-hosted get the smallest server.
func (p *pricer) natGateway() (float64, string, bool) {
	return p.selfHostedServers("nat_gateway", 1, pricing.Need{VCPU: 1, RAMGB: 1, AllowArm: true}, "NAT server per gateway")
}

// kubernetes: self-hosted control plane as three small servers per cluster.
func (p *pricer) kubernetes() (float64, string, bool) {
	return p.selfHostedServers("managed_kubernetes", 3, pricing.Need{VCPU: 2, RAMGB: 4, AllowArm: true}, "control-plane servers per cluster (assumption)")
}

func (p *pricer) selfHostedServers(kind string, perUnit float64, need pricing.Need, label string) (float64, string, bool) {
	if p.cp.Offering(kind).Fit != catalog.FitSelfHosted {
		return 0, "", false
	}
	plan, ok := p.prices.Cheapest(p.provider, need)
	if !ok {
		return 0, "", false
	}
	n := p.running(p.r.Usage[kind][analysis.UnitHours]) * perUnit
	return n * p.prices.Monthly(plan.Price), fmt.Sprintf("%g× %s (%s)", n, plan.Name, label), true
}
