// Package report renders the self-contained HTML report. It loads nothing
// from the network; the only links out are the pricing sources and one
// call-to-action link with fixed UTM tags that carry no data from the bill.
package report

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/estimate"
	"github.com/exitclock/exitclock/internal/pricing"
	"github.com/exitclock/exitclock/internal/readiness"
)

// Channels for the utm_source tag.
const (
	SourceCLI = "cli"
	SourceWeb = "web"
)

// ctaBase is the Exit Check page; UTM tags are added per channel.
const ctaBase = "https://exitclock.eu/services"

// Input is everything the report shows.
type Input struct {
	Result    analysis.Result
	Catalog   *catalog.Catalog
	Prices    *pricing.Prices
	Estimate  *estimate.Estimate
	Answers   readiness.Answers // nil when the questionnaire was skipped
	Source    string            // SourceCLI or SourceWeb
	Generated time.Time
}

type view struct {
	Input
	Assessment  *readiness.Assessment
	LockinScore float64
	LockinBand  string
	Kinds       []kindRow
	NotCompared []amount
	Unmapped    []amount
	Sources     []source
	CTA         string
}

type kindRow struct {
	Name  string
	AWS   float64
	Cells []estimate.Line // one per provider, same order as Estimate.Providers
}

type amount struct {
	Name string
	EUR  float64
}

type source struct {
	Provider, Checked, Region string
	URLs                      []string
}

//go:embed report.html.tmpl
var tmplText string

var tmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"eur": func(v float64) string { return "€" + thousands(math.Round(v)) },
	"pct": func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) },
	"savingsPct": func(p estimate.Provider) string {
		if p.AWS == 0 {
			return "–"
		}
		return fmt.Sprintf("%+.0f%%", -p.Savings()/p.AWS*100)
	},
	"date": func(t time.Time) string { return t.Format("2 January 2006") },
}).Parse(tmplText))

// Render writes the HTML report.
func Render(w io.Writer, in Input) error {
	v := view{Input: in, CTA: cta(in.Source)}
	if in.Answers != nil {
		as := readiness.Assess(in.Answers)
		v.Assessment = &as
	}
	v.LockinScore, v.LockinBand = readiness.LockinScore(in.Result, in.Catalog)

	months := math.Max(1, float64(len(in.Result.Months)))
	toEUR := func(native float64) float64 {
		e, err := in.Prices.ToEUR(native/months, in.Estimate.Currency)
		if err != nil {
			return 0 // Estimate already validated the currency
		}
		return e
	}
	if len(in.Estimate.Providers) > 0 {
		for i, l := range in.Estimate.Providers[0].Lines {
			row := kindRow{Name: l.Kind.Name, AWS: l.AWS}
			for _, p := range in.Estimate.Providers {
				row.Cells = append(row.Cells, lineFor(p, l.Kind.ID, i))
			}
			v.Kinds = append(v.Kinds, row)
		}
	}
	for _, id := range in.Result.KindsByCost() {
		if k := in.Catalog.Kinds[id]; k.Dropped {
			v.NotCompared = append(v.NotCompared, amount{k.Name, toEUR(in.Result.ByKind[id])})
		}
	}
	for _, code := range in.Result.UnmappedByCost() {
		v.Unmapped = append(v.Unmapped, amount{code, toEUR(in.Result.Unmapped[code])})
	}
	v.Sources = sources(in)
	return tmpl.Execute(w, v)
}

// lineFor finds the line for kind; providers share line order, so index i is
// tried first.
func lineFor(p estimate.Provider, kind string, i int) estimate.Line {
	if i < len(p.Lines) && p.Lines[i].Kind.ID == kind {
		return p.Lines[i]
	}
	for _, l := range p.Lines {
		if l.Kind.ID == kind {
			return l
		}
	}
	return estimate.Line{}
}

func cta(src string) string {
	if src != SourceWeb {
		src = SourceCLI
	}
	return ctaBase + "?utm_source=" + src + "&utm_medium=report&utm_campaign=exit_check#contact"
}

func sources(in Input) []source {
	var out []source
	for _, cp := range in.Catalog.Providers {
		pp, ok := in.Prices.Providers[cp.ID]
		if !ok {
			continue
		}
		seen := map[string]bool{}
		var urls []string
		addURL := func(u string) {
			if u != "" && !seen[u] {
				seen[u] = true
				urls = append(urls, u)
			}
		}
		for _, f := range pp.Servers {
			addURL(f.Source)
		}
		for _, u := range pp.Units {
			addURL(u.Source)
		}
		sort.Strings(urls)
		out = append(out, source{cp.Name, pp.Checked, pp.Region, urls})
	}
	return out
}

func thousands(v float64) string {
	neg := v < 0
	s := fmt.Sprintf("%.0f", math.Abs(v))
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
