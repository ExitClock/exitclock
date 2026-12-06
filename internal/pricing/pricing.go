// Package pricing holds EU provider prices with their sources, and the
// helpers that turn them into monthly EUR figures.
package pricing

import (
	_ "embed"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Price is an amount in EUR excluding VAT, given per month (EUR) or per hour
// (EURHour). Exactly one is set.
type Price struct {
	EUR     *float64 `yaml:"eur"`
	EURHour *float64 `yaml:"eur_hour"`
}

// Plan is one server size.
type Plan struct {
	Name   string  `yaml:"name"`
	VCPU   float64 `yaml:"vcpu"`
	RAMGB  float64 `yaml:"ram_gb"`
	DiskGB float64 `yaml:"disk_gb"`
	Arch   string  `yaml:"arch"` // "" = x86
	Price  `yaml:",inline"`

	Family    string `yaml:"-"`
	Dedicated bool   `yaml:"-"`
	Source    string `yaml:"-"`
}

// Family is a group of plans from one price page.
type Family struct {
	Family    string  `yaml:"family"`
	Source    string  `yaml:"source"`
	Note      string  `yaml:"note"`
	TrafficTB float64 `yaml:"traffic_tb"`
	Dedicated bool    `yaml:"dedicated"`
	Plans     []Plan  `yaml:"plans"`
}

// Unit is a per-unit price such as a GB of storage or a public IP.
type Unit struct {
	Price  `yaml:",inline"`
	Source string `yaml:"source"`
	Note   string `yaml:"note"`
}

// Unit keys. A provider lists only the ones its price pages showed.
const (
	UnitEgressTB            = "egress_tb"         // per TB above included traffic
	UnitObjectEgressGB      = "object_egress_gb"  // per GB from object storage
	UnitPublicIPv4          = "public_ipv4"       // per address per month
	UnitSnapshotGB          = "snapshot_gb"       // per GB-month
	UnitBlockStorageGB      = "block_storage_gb"  // per GB-month
	UnitLocalStorageGB      = "local_storage_gb"  // per GB-month
	UnitObjectStorageGB     = "object_storage_gb" // per GB-month
	UnitObjectStorageColdGB = "object_storage_cold_gb"
	UnitObjectStorageTB     = "object_storage_tb"   // per TB-month above the base allowance
	UnitObjectStorageBase   = "object_storage_base" // flat monthly base
	UnitLoadBalancer        = "load_balancer"       // smallest plan, per month
)

var knownUnits = map[string]bool{
	UnitEgressTB: true, UnitObjectEgressGB: true, UnitPublicIPv4: true, UnitSnapshotGB: true,
	UnitBlockStorageGB: true, UnitLocalStorageGB: true, UnitObjectStorageGB: true,
	UnitObjectStorageColdGB: true, UnitObjectStorageTB: true, UnitObjectStorageBase: true,
	UnitLoadBalancer: true,
}

// Provider is one provider's prices.
type Provider struct {
	ID      string          `yaml:"-"`
	Checked string          `yaml:"checked"`
	Region  string          `yaml:"region"`
	Servers []Family        `yaml:"servers"`
	Units   map[string]Unit `yaml:"units"`
}

// FX converts bill currencies to EUR.
type FX struct {
	Rate   map[string]float64 `yaml:"rate"` // units of currency per 1 EUR
	Date   string             `yaml:"date"`
	Source string             `yaml:"source"`
}

// Prices is the loaded, validated price data.
type Prices struct {
	HoursPerMonth float64              `yaml:"hours_per_month"`
	FX            FX                   `yaml:"fx"`
	Providers     map[string]*Provider `yaml:"providers"`
}

//go:embed prices.yaml
var pricesYAML []byte

// Default returns the embedded prices; invalid embedded data is ruled out by tests.
func Default() *Prices {
	p, err := Parse(pricesYAML)
	if err != nil {
		panic(err)
	}
	return p
}

// Parse loads and validates price data.
func Parse(data []byte) (*Prices, error) {
	var p Prices
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("prices: %w", err)
	}
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }
	if p.HoursPerMonth <= 0 {
		bad("hours_per_month must be positive")
	}
	if p.FX.Date == "" || p.FX.Source == "" {
		bad("fx needs date and source")
	}
	for cur, r := range p.FX.Rate {
		if r <= 0 {
			bad("fx %s: rate must be positive", cur)
		}
	}
	for id, prov := range p.Providers {
		prov.ID = id
		if prov.Checked == "" {
			bad("%s: missing checked date", id)
		}
		for fi := range prov.Servers {
			f := &prov.Servers[fi]
			if f.Source == "" {
				bad("%s/%s: missing source", id, f.Family)
			}
			for pi := range f.Plans {
				pl := &f.Plans[pi]
				pl.Family, pl.Dedicated, pl.Source = f.Family, f.Dedicated, f.Source
				if pl.Name == "" || pl.VCPU <= 0 || pl.RAMGB <= 0 {
					bad("%s/%s: plan %q needs name, vcpu and ram_gb", id, f.Family, pl.Name)
				}
				if err := pl.Price.check(); err != nil {
					bad("%s/%s: plan %s: %v", id, f.Family, pl.Name, err)
				}
			}
		}
		for key, u := range prov.Units {
			if !knownUnits[key] {
				bad("%s: unknown unit %q", id, key)
			}
			if u.Source == "" {
				bad("%s: unit %s: missing source", id, key)
			}
			if err := u.Price.check(); err != nil {
				bad("%s: unit %s: %v", id, key, err)
			}
		}
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		return nil, fmt.Errorf("invalid prices:\n  %s", strings.Join(errs, "\n  "))
	}
	return &p, nil
}

func (pr Price) check() error {
	switch {
	case (pr.EUR == nil) == (pr.EURHour == nil):
		return fmt.Errorf("set exactly one of eur and eur_hour")
	case pr.EUR != nil && *pr.EUR < 0, pr.EURHour != nil && *pr.EURHour < 0:
		return fmt.Errorf("negative price")
	}
	return nil
}

// Monthly returns the price per month (or per unit) in EUR.
func (p *Prices) Monthly(pr Price) float64 {
	if pr.EUR != nil {
		return *pr.EUR
	}
	return *pr.EURHour * p.HoursPerMonth
}

// Unit returns the monthly EUR price of a unit and whether the provider
// publishes it.
func (p *Prices) Unit(provider, key string) (float64, bool) {
	prov, ok := p.Providers[provider]
	if !ok {
		return 0, false
	}
	u, ok := prov.Units[key]
	if !ok {
		return 0, false
	}
	return p.Monthly(u.Price), true
}

// Need describes a server to match.
type Need struct {
	VCPU, RAMGB float64
	Dedicated   bool // only plans with dedicated vCPUs
	AllowArm    bool
}

// Cheapest returns the cheapest plan of provider that meets need.
func (p *Prices) Cheapest(provider string, need Need) (Plan, bool) {
	prov, ok := p.Providers[provider]
	if !ok {
		return Plan{}, false
	}
	var best Plan
	bestPrice := math.Inf(1)
	for _, f := range prov.Servers {
		for _, pl := range f.Plans {
			if pl.VCPU < need.VCPU || pl.RAMGB < need.RAMGB ||
				(need.Dedicated && !pl.Dedicated) || (!need.AllowArm && pl.Arch == "arm") {
				continue
			}
			if m := p.Monthly(pl.Price); m < bestPrice {
				best, bestPrice = pl, m
			}
		}
	}
	return best, !math.IsInf(bestPrice, 1)
}

// ToEUR converts an amount in currency to EUR. EUR passes through; a missing
// or unknown currency is an error rather than a silent 1:1.
func (p *Prices) ToEUR(amount float64, currency string) (float64, error) {
	if currency == "EUR" {
		return amount, nil
	}
	if currency == "" {
		return 0, fmt.Errorf("the export has no currency column; cannot convert to EUR")
	}
	r, ok := p.FX.Rate[currency]
	if !ok {
		return 0, fmt.Errorf("no exchange rate for %s; pass -fx %s=<units per EUR>", currency, currency)
	}
	return amount / r, nil
}

// OverrideFX replaces one exchange rate from "CURRENCY=units-per-EUR", for
// bills in a currency the embedded rates lack or when a fixed rate is wanted.
func (p *Prices) OverrideFX(spec string) error {
	cur, rate, ok := strings.Cut(spec, "=")
	r, err := strconv.ParseFloat(rate, 64)
	if !ok || cur == "" || err != nil || r <= 0 {
		return fmt.Errorf("exchange rate %q: want CURRENCY=units-per-EUR, e.g. USD=1.10", spec)
	}
	p.FX.Rate[cur] = r
	p.FX.Date, p.FX.Source = "", "-fx"
	return nil
}
