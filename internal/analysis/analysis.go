// Package analysis aggregates CUR line items into the figures every output
// (CLI, HTML report, WASM page) shows, so they all agree.
package analysis

import (
	"sort"
	"time"

	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/cur"
)

// Result is the aggregate of one or more CUR exports. Costs are amortised
// (cur.LineItem.EffectiveCost) and in the export's currency.
type Result struct {
	Months     []string           // YYYY-MM, sorted
	Currencies []string           // sorted; more than one means mixed exports
	ByKind     map[string]float64 // kind ID -> cost
	Unmapped   map[string]float64 // product code -> cost, for kinds no rule matched
	Total      float64            // all line items
	Comparable float64            // Total minus dropped kinds (support, commitments, tax, credits)

	// Usage[kind][pricing unit] sums usage amounts of usage rows, e.g.
	// Usage["block_storage"]["GB-Mo"]. Hour units are normalised to "Hrs".
	Usage map[string]map[string]float64
	// InstanceHours[kind][instance type] sums hours of rows that name an
	// instance type (EC2, RDS, ElastiCache, OpenSearch).
	InstanceHours map[string]map[string]float64
}

// UnitHours is the normalised pricing unit for hourly usage.
const UnitHours = "Hrs"

// usageTypes are the line item types that represent consumed resources.
var usageTypes = map[string]bool{
	cur.TypeUsage: true, cur.TypeDiscountedUsage: true, cur.TypeSavingsPlanCoveredUsage: true,
}

// Analyzer accumulates line items; use Add as the cur.Read callback.
type Analyzer struct {
	cat        *catalog.Catalog
	res        Result
	months     map[string]bool
	currencies map[string]bool
}

// New returns an Analyzer that classifies with cat.
func New(cat *catalog.Catalog) *Analyzer {
	return &Analyzer{
		cat: cat,
		res: Result{
			ByKind: map[string]float64{}, Unmapped: map[string]float64{},
			Usage: map[string]map[string]float64{}, InstanceHours: map[string]map[string]float64{},
		},
		months:     map[string]bool{},
		currencies: map[string]bool{},
	}
}

// Add records one line item. It never fails; the error return lets it be
// passed straight to cur.Read.
func (a *Analyzer) Add(li cur.LineItem) error {
	c := li.EffectiveCost()
	k := a.cat.Classify(li)
	a.res.ByKind[k.ID] += c
	a.res.Total += c
	if !k.Dropped {
		a.res.Comparable += c
	}
	if k.ID == catalog.KindUnmapped {
		a.res.Unmapped[li.ProductCode] += c
	}
	if usageTypes[li.Type] && li.UsageAmount != 0 {
		unit := li.PricingUnit
		if unit == "Hours" || unit == "Hrs" {
			unit = UnitHours
		}
		if unit == UnitHours && li.InstanceType != "" {
			add(a.res.InstanceHours, k.ID, li.InstanceType, li.UsageAmount)
		} else {
			add(a.res.Usage, k.ID, unit, li.UsageAmount)
		}
	}
	if !li.UsageStart.IsZero() {
		a.months[li.UsageStart.Format("2006-01")] = true
	}
	if li.Currency != "" {
		a.currencies[li.Currency] = true
	}
	return nil
}

// Result returns the aggregate so far.
func (a *Analyzer) Result() Result {
	r := a.res
	r.Months = sortedKeys(a.months)
	r.Currencies = sortedKeys(a.currencies)
	return r
}

// KindsByCost returns the kind IDs with spend, largest first.
func (r Result) KindsByCost() []string {
	return byValueDesc(r.ByKind)
}

// UnmappedByCost returns unmapped product codes, largest first.
func (r Result) UnmappedByCost() []string {
	return byValueDesc(r.Unmapped)
}

// MonthlyComparable is the comparable cost per month covered by the export.
func (r Result) MonthlyComparable() float64 {
	return r.Comparable / r.monthCount()
}

// MonthlyUsage is Usage[kind][unit] per month covered by the export.
func (r Result) MonthlyUsage(kind, unit string) float64 {
	return r.Usage[kind][unit] / r.monthCount()
}

// PeriodHours is the number of hours in the months the export covers,
// assuming whole months; 730 when the export has no dates.
func (r Result) PeriodHours() float64 {
	if len(r.Months) == 0 {
		return 730
	}
	var h float64
	for _, m := range r.Months {
		t, err := time.Parse("2006-01", m)
		if err != nil {
			return 730 * r.monthCount()
		}
		h += t.AddDate(0, 1, 0).Sub(t).Hours()
	}
	return h
}

func (r Result) monthCount() float64 {
	if len(r.Months) == 0 {
		return 1
	}
	return float64(len(r.Months))
}

func add(m map[string]map[string]float64, k1, k2 string, v float64) {
	if m[k1] == nil {
		m[k1] = map[string]float64{}
	}
	m[k1][k2] += v
}

func byValueDesc(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
