// Package analysis aggregates CUR line items into the figures every output
// (CLI, HTML report, WASM page) shows, so they all agree.
package analysis

import (
	"sort"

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
		cat:        cat,
		res:        Result{ByKind: map[string]float64{}, Unmapped: map[string]float64{}},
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
	if len(r.Months) == 0 {
		return r.Comparable
	}
	return r.Comparable / float64(len(r.Months))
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
