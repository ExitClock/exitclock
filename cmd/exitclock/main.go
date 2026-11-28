// Command exitclock reads a cloud cost export locally and shows what the same
// infrastructure would cost on EU providers. It makes no network calls.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"text/tabwriter"

	"github.com/exitclock/exitclock/internal/cur"
)

const usage = `Usage: exitclock <command> [arguments]

Commands:
  summary FILE...   amortised cost per service from CUR 2.0 CSV files (.csv or .csv.gz)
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
	perService := map[string]float64{}
	months := map[string]bool{}
	currencies := map[string]bool{}
	var total float64
	for _, p := range paths {
		err := cur.ReadFile(p, func(li cur.LineItem) error {
			c := li.EffectiveCost()
			perService[li.ProductCode] += c
			total += c
			if !li.UsageStart.IsZero() {
				months[li.UsageStart.Format("2006-01")] = true
			}
			if li.Currency != "" {
				currencies[li.Currency] = true
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	services := make([]string, 0, len(perService))
	for s := range perService {
		services = append(services, s)
	}
	sort.Slice(services, func(i, j int) bool { return perService[services[i]] > perService[services[j]] })

	fmt.Fprintf(out, "Months: %d  Currency: %s\n\n", len(months), keys(currencies))
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "Service\tAmortised cost\t")
	for _, s := range services {
		fmt.Fprintf(tw, "%s\t%.2f\t\n", s, perService[s])
	}
	fmt.Fprintf(tw, "Total\t%.2f\t\n", total)
	return tw.Flush()
}

func keys(m map[string]bool) string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	if len(ks) == 0 {
		return "unknown"
	}
	return fmt.Sprint(ks)
}
