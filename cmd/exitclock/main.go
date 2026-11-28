// Command exitclock reads a cloud cost export locally and shows what the same
// infrastructure would cost on EU providers. It makes no network calls.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/cur"
	"github.com/exitclock/exitclock/internal/estimate"
	"github.com/exitclock/exitclock/internal/pricing"
	"github.com/exitclock/exitclock/internal/readiness"
	"github.com/exitclock/exitclock/internal/report"
)

// command is one subcommand. Usage lines and dispatch both come from commands.
type command struct {
	args, help string
	run        func(fs *flag.FlagSet, args []string, in io.Reader, out io.Writer) error
}

var commands = map[string]command{
	"summary": {"FILE...", "amortised cost per service kind and migration effort per EU provider,\n\t\tfrom CUR 2.0 CSV files (.csv or .csv.gz)", runSummary},
	"report":  {"[-o FILE] [-answers ...] [-fx USD=1.10] FILE...", "self-contained HTML report: EUR estimate per EU provider, blockers,\n\t\treadiness level and lock-in score (print it to PDF from the browser)", runReport},
	"level":   {"[-answers infra=2,apps=3,...]", "exit-readiness level L0-L4 from five questions (asked interactively\n\t\tunless -answers is given)", runLevel},
}

func usage() string {
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("Usage: exitclock <command> [arguments]\n\nCommands:\n")
	for _, n := range names {
		c := commands[n]
		fmt.Fprintf(&b, "  %s %s\n\t\t%s\n", n, c.args, c.help)
	}
	return b.String()
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "exitclock:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("see usage above")

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage())
		return errUsage
	}
	c, ok := commands[args[0]]
	if !ok {
		fmt.Fprint(os.Stderr, usage())
		return fmt.Errorf("unknown command %q", args[0])
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	return c.run(fs, args[1:], in, out)
}

func runReport(fs *flag.FlagSet, args []string, _ io.Reader, out io.Writer) error {
	output := fs.String("o", "exitclock-report.html", "output file")
	answersFlag := fs.String("answers", "", "readiness answers from 'exitclock level' (optional)")
	fx := fs.String("fx", "", "override exchange rate, e.g. USD=1.10 (units per EUR)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("report: no input files")
	}
	var answers readiness.Answers
	if *answersFlag != "" {
		var err error
		if answers, err = readiness.ParseAnswers(*answersFlag); err != nil {
			return err
		}
	}
	prices := pricing.Default()
	if *fx != "" {
		cur, rate, ok := strings.Cut(*fx, "=")
		r, err := strconv.ParseFloat(rate, 64)
		if !ok || err != nil || r <= 0 {
			return fmt.Errorf("-fx %q: want CURRENCY=units-per-EUR", *fx)
		}
		prices.FX.Rate[cur] = r
		prices.FX.Date, prices.FX.Source = "", "-fx"
	}
	cat := catalog.Default()
	r, err := analyse(cat, fs.Args())
	if err != nil {
		return err
	}
	est, err := estimate.Run(r, cat, prices)
	if err != nil {
		return err
	}
	f, err := os.Create(*output)
	if err != nil {
		return err
	}
	err = report.Render(f, report.Input{Result: r, Catalog: cat, Prices: prices, Estimate: est,
		Answers: answers, Source: report.SourceCLI, Generated: time.Now()})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Report written to %s\n", *output)
	return nil
}

// analyse reads all paths into one analysis result.
func analyse(cat *catalog.Catalog, paths []string) (analysis.Result, error) {
	a := analysis.New(cat)
	for _, p := range paths {
		if err := cur.ReadFile(p, a.Add); err != nil {
			return analysis.Result{}, err
		}
	}
	return a.Result(), nil
}

func runSummary(fs *flag.FlagSet, args []string, _ io.Reader, out io.Writer) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("summary: no input files")
	}
	return summary(fs.Args(), out)
}

func runLevel(fs *flag.FlagSet, args []string, in io.Reader, out io.Writer) error {
	given := fs.String("answers", "", "comma-separated question=value pairs; skips the prompts")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var answers readiness.Answers
	var err error
	if *given != "" {
		answers, err = readiness.ParseAnswers(*given)
	} else {
		answers, err = ask(in, out)
	}
	if err != nil {
		return err
	}
	as := readiness.Assess(answers)
	fmt.Fprintf(out, "\nExit readiness: %s - %s\n", as.Level.Name, as.Level.Description)
	for _, f := range as.Findings {
		fmt.Fprintf(out, "  - %s\n", f)
	}
	fmt.Fprintf(out, "\nNon-interactive: exitclock level -answers %s\n", answers)
	return nil
}

// ask runs the questionnaire on in/out.
func ask(in io.Reader, out io.Writer) (readiness.Answers, error) {
	sc := bufio.NewScanner(in)
	a := readiness.Answers{}
	for i, q := range readiness.Questions {
		fmt.Fprintf(out, "\n%d/%d %s\n", i+1, len(readiness.Questions), q.Text)
		for _, o := range q.Options {
			fmt.Fprintf(out, "  %d) %s\n", o.Value, o.Label)
		}
		for {
			fmt.Fprint(out, "> ")
			if !sc.Scan() {
				return nil, errors.New("level: input ended before all questions were answered")
			}
			v, err := strconv.Atoi(strings.TrimSpace(sc.Text()))
			if err == nil && v >= 0 && v < len(q.Options) && q.Options[v].Value == v {
				a[q.ID] = v
				break
			}
			fmt.Fprintf(out, "Please enter a number from 0 to %d.\n", len(q.Options)-1)
		}
	}
	return a, a.Validate()
}

func summary(paths []string, out io.Writer) error {
	cat := catalog.Default()
	r, err := analyse(cat, paths)
	if err != nil {
		return err
	}

	currency := "unknown"
	if len(r.Currencies) > 0 {
		currency = strings.Join(r.Currencies, ", ")
	}
	score, band := readiness.LockinScore(r, cat)
	fmt.Fprintf(out, "Months: %d  Currency: %s  Comparable per month: %.2f  Lock-in score: %.0f/100 (%s)\n\n",
		len(r.Months), currency, r.MonthlyComparable(), score, band)

	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	header := []string{"Service", "Amortised", "Lock-in"}
	for _, p := range cat.Providers {
		header = append(header, p.Name)
	}
	fmt.Fprintln(tw, strings.Join(header, "\t"))
	for _, id := range r.KindsByCost() {
		k := cat.Kinds[id]
		row := []string{k.Name, fmt.Sprintf("%.2f", r.ByKind[id]), k.Lockin}
		if k.Dropped {
			row[2] = "not compared"
		}
		for _, p := range cat.Providers {
			effort := p.Effort(k)
			if k.Dropped {
				effort = "-"
			}
			row = append(row, effort)
		}
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	fmt.Fprintf(tw, "Total\t%.2f%s\n", r.Total, strings.Repeat("\t", len(header)-2))
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(r.Unmapped) > 0 {
		fmt.Fprintln(out, "\nNot yet mapped (please open an issue):")
		for _, code := range r.UnmappedByCost() {
			fmt.Fprintf(out, "  %s  %.2f\n", code, r.Unmapped[code])
		}
	}
	return nil
}
