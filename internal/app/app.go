// Package app is the pipeline every front end shares: cost exports in,
// analysis and HTML report out. The CLI feeds it files, the browser build
// feeds it streams from the page; neither repeats the steps.
package app

import (
	"io"
	"os"
	"time"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/cur"
	"github.com/exitclock/exitclock/internal/estimate"
	"github.com/exitclock/exitclock/internal/pricing"
	"github.com/exitclock/exitclock/internal/readiness"
	"github.com/exitclock/exitclock/internal/report"
)

// Version is the release version, set at build time with
// -ldflags "-X github.com/exitclock/exitclock/internal/app.Version=...".
var Version = "dev"

// Exports calls yield once per cost export with its name (".gz" means gzip)
// and contents, stopping at the first error.
type Exports func(yield func(name string, r io.Reader) error) error

// Files is Exports for paths on disk, opened one at a time.
func Files(paths []string) Exports {
	return func(yield func(string, io.Reader) error) error {
		for _, p := range paths {
			if err := yieldFile(p, yield); err != nil {
				return err
			}
		}
		return nil
	}
}

func yieldFile(path string, yield func(string, io.Reader) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return yield(path, f)
}

// Analyse reads all exports into one result.
func Analyse(cat *catalog.Catalog, exports Exports) (analysis.Result, error) {
	a := analysis.New(cat)
	err := exports(func(name string, r io.Reader) error { return cur.ReadNamed(name, r, a.Add) })
	if err != nil {
		return analysis.Result{}, err
	}
	return a.Result(), nil
}

// Options are the report settings a front end can change.
type Options struct {
	Answers readiness.Answers // nil skips the readiness level
	FX      string            // optional "CURRENCY=units-per-EUR" override
	Source  string            // report.SourceCLI or report.SourceWeb
	Now     time.Time
}

// Report analyses the exports and writes the HTML report to w.
func Report(w io.Writer, exports Exports, opt Options) error {
	prices := pricing.Default()
	if opt.FX != "" {
		if err := prices.OverrideFX(opt.FX); err != nil {
			return err
		}
	}
	cat := catalog.Default()
	r, err := Analyse(cat, exports)
	if err != nil {
		return err
	}
	est, err := estimate.Run(r, cat, prices)
	if err != nil {
		return err
	}
	return report.Render(w, report.Input{Result: r, Catalog: cat, Prices: prices, Estimate: est,
		Answers: opt.Answers, Source: opt.Source, Generated: opt.Now})
}
