package analysis

import (
	"math"
	"testing"

	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/cur"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.005 }

func TestAnalyzeSample(t *testing.T) {
	a := New(catalog.Default())
	if err := cur.ReadFile("../../testdata/cur2/sample.csv", a.Add); err != nil {
		t.Fatal(err)
	}
	r := a.Result()
	if len(r.Months) != 1 || r.Months[0] != "2026-10" {
		t.Errorf("months = %v", r.Months)
	}
	if len(r.Currencies) != 1 || r.Currencies[0] != "USD" {
		t.Errorf("currencies = %v", r.Currencies)
	}
	if !near(r.Total, 993.32) {
		t.Errorf("total = %.2f, want 993.32", r.Total)
	}
	// Dropped: tax 120, credit -50, unused Savings Plan commitment 20.
	if !near(r.Comparable, 903.32) {
		t.Errorf("comparable = %.2f, want 903.32", r.Comparable)
	}
	if !near(r.MonthlyComparable(), 903.32) {
		t.Errorf("monthly = %.2f", r.MonthlyComparable())
	}
	// EC2 on demand 138.24 + SP-covered 160 (the negation row is zero).
	if !near(r.ByKind["compute"], 298.24) {
		t.Errorf("compute = %.2f, want 298.24", r.ByKind["compute"])
	}
	// Egress: EC2 1500 GB 135 + CloudFront 25.
	if !near(r.ByKind["egress"], 160) {
		t.Errorf("egress = %.2f, want 160", r.ByKind["egress"])
	}
	if len(r.Unmapped) != 0 {
		t.Errorf("unmapped = %v", r.Unmapped)
	}
	if got := r.KindsByCost()[0]; got != "compute" {
		t.Errorf("largest kind = %s, want compute", got)
	}
}

func TestUnmappedAndMonthly(t *testing.T) {
	a := New(catalog.Default())
	for _, li := range []cur.LineItem{
		{Type: cur.TypeUsage, ProductCode: "AmazonNew", UnblendedCost: 10},
		{Type: cur.TypeUsage, ProductCode: "AmazonEC2", UnblendedCost: 30},
	} {
		_ = a.Add(li)
	}
	r := a.Result()
	if r.Unmapped["AmazonNew"] != 10 || r.UnmappedByCost()[0] != "AmazonNew" {
		t.Errorf("unmapped = %v", r.Unmapped)
	}
	if r.MonthlyComparable() != 40 { // no dates: whole export counts as one period
		t.Errorf("monthly = %v, want 40", r.MonthlyComparable())
	}
}
