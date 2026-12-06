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

	"github.com/exitclock/exitclock/internal/app"
	"github.com/exitclock/exitclock/internal/catalog"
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
	"version": {"", "print the release version", runVersion},
	"level":   {"[-answers infra=2,apps=3,...]", "exit-readiness level L0-L4 from five questions (asked interactively\n\t\tunless -answers is given)", runLevel},
}

// version is set at release build time with -ldflags.
var version = "dev"

func runVersion(fs *flag.FlagSet, args []string, _ io.Reader, out io.Writer) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, err := fmt.Fprintln(out, "exitclock", version)
	return err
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
	f, err := os.Create(*output)
	if err != nil {
		return err
	}
	err = app.Report(f, app.Files(fs.Args()), app.Options{Answers: answers, FX: *fx, Source: report.SourceCLI, Now: time.Now()})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(*output)
		return err
	}
	fmt.Fprintf(out, "Report written to %s\n", *output)
	return nil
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
	r, err := app.Analyse(cat, app.Files(paths))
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
