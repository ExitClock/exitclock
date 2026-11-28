// Command exitclock reads a cloud cost export locally and shows what the same
// infrastructure would cost on EU providers. It makes no network calls.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/cur"
)

const usage = `Usage: exitclock <command> [arguments]

Commands:
  summary FILE...   amortised cost per service kind and migration effort per EU provider,
                    from CUR 2.0 CSV files (.csv or .csv.gz)
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "exitclock:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("see usage above")

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errUsage
	}
	switch args[0] {
	case "summary":
		fs := flag.NewFlagSet("summary", flag.ContinueOnError)
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			return errors.New("summary: no input files")
		}
		return summary(fs.Args(), out)
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func summary(paths []string, out io.Writer) error {
	cat := catalog.Default()
	a := analysis.New(cat)
	for _, p := range paths {
		if err := cur.ReadFile(p, a.Add); err != nil {
			return err
		}
	}
	r := a.Result()

	currency := "unknown"
	if len(r.Currencies) > 0 {
		currency = strings.Join(r.Currencies, ", ")
	}
	fmt.Fprintf(out, "Months: %d  Currency: %s  Comparable per month: %.2f\n\n", len(r.Months), currency, r.MonthlyComparable())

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
