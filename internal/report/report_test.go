package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/cur"
	"github.com/exitclock/exitclock/internal/estimate"
	"github.com/exitclock/exitclock/internal/pricing"
	"github.com/exitclock/exitclock/internal/readiness"
)

func render(t *testing.T, answers readiness.Answers, src string) string {
	t.Helper()
	cat, prices := catalog.Default(), pricing.Default()
	a := analysis.New(cat)
	if err := cur.ReadFile("../../testdata/cur2/sample.csv", a.Add); err != nil {
		t.Fatal(err)
	}
	est, err := estimate.Run(a.Result(), cat, prices)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	err = Render(&b, Input{Result: a.Result(), Catalog: cat, Prices: prices, Estimate: est,
		Answers: answers, Source: src, Generated: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestRenderSample(t *testing.T) {
	answers, _ := readiness.ParseAnswers("infra=2,apps=3,deploy=2,rebuild=1,restore=1")
	html := render(t, answers, SourceCLI)
	for _, want := range []string{
		"Exitclock report", "28 November 2026", "billed in USD", "ECB rate of 2026-11-17",
		"€815", // 895.32 USD / 1.0989
		"Hetzner estimate", "OVHcloud estimate", "Scaleway estimate",
		">L4<", "Lock-in score", "18%", // egress share 160/903.32
		"DynamoDB (€27)", "Managed PostgreSQL / MySQL",
		"Tax, credits and refunds", "Unused Savings Plan / RI commitment",
		"https://www.hetzner.com/cloud/cost-optimized",
		"utm_source=cli&amp;utm_medium=report&amp;utm_campaign=exit_check#contact",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("report missing %q", want)
		}
	}
}

func TestRenderWithoutAnswersAndWebSource(t *testing.T) {
	html := render(t, nil, SourceWeb)
	if !strings.Contains(html, "exitclock level") || !strings.Contains(html, "utm_source=web") {
		t.Error("report without answers should prompt for the questionnaire and tag web source")
	}
}

func TestReportLoadsNothingExternal(t *testing.T) {
	html := render(t, nil, SourceCLI)
	for _, bad := range []string{"<script", "<link", "<img", "@import", "src="} {
		if strings.Contains(html, bad) {
			t.Errorf("report contains %q; it must be self-contained", bad)
		}
	}
	// The only exitclock.eu link is the call to action.
	if n := strings.Count(html, "exitclock.eu"); n != 1 {
		t.Errorf("exitclock.eu appears %d times, want 1", n)
	}
}

func TestThousands(t *testing.T) {
	for in, want := range map[float64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1500: "-1,500"} {
		if got := thousands(in); got != want {
			t.Errorf("thousands(%v) = %q, want %q", in, got, want)
		}
	}
}
