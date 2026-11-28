package main

import (
	"strings"
	"testing"
)

func TestSummarySample(t *testing.T) {
	var out strings.Builder
	if err := run([]string{"summary", "../../testdata/cur2/sample.csv"}, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"Months: 1", "[USD]", "AmazonRDS", "158.00", "993.32"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestRunErrors(t *testing.T) {
	for _, args := range [][]string{nil, {"nope"}, {"summary"}, {"summary", "missing.csv"}} {
		if err := run(args, &strings.Builder{}); err == nil {
			t.Errorf("run(%q) returned nil error", args)
		}
	}
}
