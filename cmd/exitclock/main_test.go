package main

import (
	"os"
	"strings"
	"testing"
)

func runOut(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	var out strings.Builder
	if err := run(args, strings.NewReader(stdin), &out); err != nil {
		t.Fatalf("run(%q): %v", args, err)
	}
	return out.String()
}

func assertContains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestSummarySample(t *testing.T) {
	got := runOut(t, "", "summary", "../../testdata/cur2/sample.csv")
	assertContains(t, got, "Months: 1", "USD", "Comparable per month: 895.32", "Lock-in score: 14/100 (low)",
		"Managed PostgreSQL / MySQL", "150.00", "993.32", "Hetzner", "blocker")
}

func TestLevelFlag(t *testing.T) {
	got := runOut(t, "", "level", "-answers", "infra=2,apps=3,deploy=2,rebuild=2,restore=1")
	assertContains(t, got, "Exit readiness: L4")
}

func TestLevelInteractive(t *testing.T) {
	// "x" and "7" are rejected and re-asked.
	got := runOut(t, "x\n7\n2\n3\n1\n1\n0\n", "level")
	assertContains(t, got, "1/5", "Please enter a number from 0 to 2.", "Exit readiness: L3",
		"-answers infra=2,apps=3,deploy=1,rebuild=1,restore=0")
}

func TestReport(t *testing.T) {
	out := t.TempDir() + "/r.html"
	got := runOut(t, "", "report", "-o", out, "-fx", "USD=1.25", "-answers", "infra=2,apps=3,deploy=2,rebuild=1,restore=1", "../../testdata/cur2/sample.csv")
	assertContains(t, got, "Report written to")
	html, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, string(html), "€716", ">L4<", "rate given with -fx") // 895.32 / 1.25
}

func TestRunErrors(t *testing.T) {
	for _, args := range [][]string{nil, {"nope"}, {"summary"}, {"summary", "missing.csv"}, {"level", "-answers", "infra=1"}, {"report"}, {"report", "-fx", "USD", "x.csv"}} {
		if err := run(args, strings.NewReader(""), &strings.Builder{}); err == nil {
			t.Errorf("run(%q) returned nil error", args)
		}
	}
	if err := run([]string{"level"}, strings.NewReader("2\n"), &strings.Builder{}); err == nil {
		t.Error("level with truncated input returned nil error")
	}
}
