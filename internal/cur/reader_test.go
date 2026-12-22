package cur

import (
	"compress/gzip"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = "../../testdata/cur2/sample.csv"

func readAll(t *testing.T, path string) []LineItem {
	t.Helper()
	var items []LineItem
	if err := ReadFile(path, func(li LineItem) error { items = append(items, li); return nil }); err != nil {
		t.Fatal(err)
	}
	return items
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.005 }

func TestReadSample(t *testing.T) {
	items := readAll(t, sample)
	if len(items) != 21 {
		t.Fatalf("got %d items, want 21", len(items))
	}
	var unblended, effective float64
	for _, li := range items {
		unblended += li.UnblendedCost
		effective += li.EffectiveCost()
	}
	if !near(unblended, 2135.32) {
		t.Errorf("unblended total = %.2f, want 2135.32", unblended)
	}
	if !near(effective, 993.32) {
		t.Errorf("effective total = %.2f, want 993.32", effective)
	}

	first := items[0]
	want := LineItem{
		AccountID: "111122223333", Type: TypeUsage, ProductCode: "AmazonEC2",
		ProductFamily: "Compute Instance", UsageType: "EUC1-BoxUsage:m6i.xlarge",
		Operation: "RunInstances", ResourceID: "i-0example000000001", Region: "eu-central-1",
		InstanceType: "m6i.xlarge", PricingUnit: "Hrs", Currency: "USD",
		UsageStart:  time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		UsageAmount: 720, UnblendedCost: 138.24,
	}
	if first != want {
		t.Errorf("first item\n got %+v\nwant %+v", first, want)
	}
}

func TestEffectiveCost(t *testing.T) {
	byType := map[string]float64{}
	for _, li := range readAll(t, sample) {
		if li.ProductCode == "AmazonRDS" || li.ProductCode == "ComputeSavingsPlans" || strings.HasPrefix(li.Type, "SavingsPlan") {
			byType[li.Type] += li.EffectiveCost()
		}
	}
	for typ, want := range map[string]float64{
		TypeSavingsPlanCoveredUsage: 160,
		TypeSavingsPlanNegation:     0,
		TypeSavingsPlanRecurringFee: 20, // unused commitment only
		TypeDiscountedUsage:         150,
		TypeRIFee:                   8, // unused amortised upfront + unused recurring
		TypeFee:                     0, // RI upfront payment
	} {
		if !near(byType[typ], want) {
			t.Errorf("%s effective = %.2f, want %.2f", typ, byType[typ], want)
		}
	}
}

func TestFeeWithoutReservationKeepsCost(t *testing.T) {
	li := LineItem{Type: TypeFee, UnblendedCost: 29}
	if got := li.EffectiveCost(); got != 29 {
		t.Errorf("got %v, want 29", got)
	}
}

func TestNormaliseHeader(t *testing.T) {
	for in, want := range map[string]string{
		"lineItem/UsageAccountId":              "line_item_usage_account_id",
		"lineItem/LineItemType":                "line_item_line_item_type",
		"reservation/ReservationARN":           "reservation_reservation_a_r_n",
		"savingsPlan/SavingsPlanEffectiveCost": "savings_plan_savings_plan_effective_cost",
		"product/regionCode":                   "product_region_code",
		"pricing/unit":                         "pricing_unit",
		"\uFEFFline_item_product_code":         "line_item_product_code",

		"reservation_unused_amortized_upfront_fee_for_billing_period": "reservation_unused_amortized_upfront_fee_for_billing_period",
	} {
		if got := NormaliseHeader(in); got != want {
			t.Errorf("NormaliseHeader(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadLegacyHeaders(t *testing.T) {
	csv := "lineItem/LineItemType,lineItem/ProductCode,lineItem/UnblendedCost,lineItem/UsageStartDate\n" +
		"Usage,AmazonEC2,1.50,2026-10-01T00:00:00Z\n"
	var got []LineItem
	if err := Read(strings.NewReader(csv), func(li LineItem) error { got = append(got, li); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ProductCode != "AmazonEC2" || got[0].UnblendedCost != 1.5 {
		t.Errorf("got %+v", got)
	}
}

func TestReadMissingColumns(t *testing.T) {
	err := Read(strings.NewReader("date,amount\n2026-10-01,5\n"), func(LineItem) error { return nil })
	if !errors.Is(err, ErrMissingColumns) {
		t.Fatalf("got %v, want ErrMissingColumns", err)
	}
	if !strings.Contains(err.Error(), "line_item_product_code") {
		t.Errorf("error does not name the missing column: %v", err)
	}
}

func TestReadBadNumberReportsLine(t *testing.T) {
	csv := "line_item_line_item_type,line_item_product_code,line_item_unblended_cost,line_item_usage_start_date\n" +
		"Usage,AmazonEC2,1.00,2026-10-01\n" +
		"Usage,AmazonEC2,abc,2026-10-01\n"
	err := Read(strings.NewReader(csv), func(LineItem) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "line 3") || !strings.Contains(err.Error(), "line_item_unblended_cost") {
		t.Fatalf("got %v, want error on line 3 naming the column", err)
	}
}

func TestReadStopsOnCallbackError(t *testing.T) {
	stop := errors.New("stop")
	n := 0
	err := ReadFile(sample, func(LineItem) error { n++; return stop })
	if !errors.Is(err, stop) || n != 1 {
		t.Fatalf("got err=%v after %d items, want stop after 1", err, n)
	}
}

func TestReadFileGzip(t *testing.T) {
	src, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "export.csv.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	if _, err := gz.Write(src); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if n := len(readAll(t, path)); n != 21 {
		t.Errorf("got %d items from gzip, want 21", n)
	}
}
