package cur

import (
	"bufio"
	"compress/gzip"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// column binds one CUR 2.0 column to a LineItem field.
type column struct {
	name     string
	required bool
	set      func(li *LineItem, v string) error
}

func str(dst func(*LineItem) *string) func(*LineItem, string) error {
	return func(li *LineItem, v string) error { *dst(li) = v; return nil }
}

func num(dst func(*LineItem) *float64) func(*LineItem, string) error {
	return func(li *LineItem, v string) error {
		if v == "" {
			return nil
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return fmt.Errorf("not a number: %q", v)
		}
		*dst(li) = f
		return nil
	}
}

func timestamp(dst func(*LineItem) *time.Time) func(*LineItem, string) error {
	return func(li *LineItem, v string) error {
		if v == "" {
			return nil
		}
		for _, layout := range timeLayouts {
			if t, err := time.Parse(layout, v); err == nil {
				*dst(li) = t.UTC()
				return nil
			}
		}
		return fmt.Errorf("not a timestamp: %q", v)
	}
}

// timeLayouts covers the formats seen in CUR 2.0 data exports and legacy CUR.
var timeLayouts = []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02"}

// columns is the single source of truth for which CUR columns are read.
var columns = []column{
	{"line_item_line_item_type", true, str(func(l *LineItem) *string { return &l.Type })},
	{"line_item_product_code", true, str(func(l *LineItem) *string { return &l.ProductCode })},
	{"line_item_unblended_cost", true, num(func(l *LineItem) *float64 { return &l.UnblendedCost })},
	{"line_item_usage_start_date", true, timestamp(func(l *LineItem) *time.Time { return &l.UsageStart })},
	{"line_item_usage_account_id", false, str(func(l *LineItem) *string { return &l.AccountID })},
	{"line_item_usage_type", false, str(func(l *LineItem) *string { return &l.UsageType })},
	{"line_item_operation", false, str(func(l *LineItem) *string { return &l.Operation })},
	{"line_item_resource_id", false, str(func(l *LineItem) *string { return &l.ResourceID })},
	{"line_item_usage_amount", false, num(func(l *LineItem) *float64 { return &l.UsageAmount })},
	{"line_item_currency_code", false, str(func(l *LineItem) *string { return &l.Currency })},
	{"product_region_code", false, str(func(l *LineItem) *string { return &l.Region })},
	{"product_product_family", false, str(func(l *LineItem) *string { return &l.ProductFamily })},
	{"product_instance_type", false, str(func(l *LineItem) *string { return &l.InstanceType })},
	{"pricing_unit", false, str(func(l *LineItem) *string { return &l.PricingUnit })},
	{"reservation_reservation_a_r_n", false, str(func(l *LineItem) *string { return &l.ReservationARN })},
	{"reservation_effective_cost", false, num(func(l *LineItem) *float64 { return &l.ReservationEffectiveCost })},
	{"reservation_unused_amortized_upfront_fee_for_billing_period", false, num(func(l *LineItem) *float64 { return &l.ReservationUnusedAmortised })},
	{"reservation_unused_recurring_fee", false, num(func(l *LineItem) *float64 { return &l.ReservationUnusedRecurring })},
	{"savings_plan_savings_plan_effective_cost", false, num(func(l *LineItem) *float64 { return &l.SavingsPlanEffectiveCost })},
	{"savings_plan_total_commitment_to_date", false, num(func(l *LineItem) *float64 { return &l.SavingsPlanCommitmentToDate })},
	{"savings_plan_used_commitment", false, num(func(l *LineItem) *float64 { return &l.SavingsPlanUsedCommitment })},
}

// ErrMissingColumns is wrapped by the error returned when the header lacks a
// required column, usually because the file is not a CUR export.
var ErrMissingColumns = errors.New("missing required CUR columns")

// NormaliseHeader maps a legacy CUR header ("lineItem/UsageAccountId") to its
// CUR 2.0 name ("line_item_usage_account_id"). CUR 2.0 names pass unchanged.
func NormaliseHeader(h string) string {
	h = strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF"))
	var b strings.Builder
	for _, part := range strings.Split(h, "/") {
		for _, r := range part {
			if unicode.IsUpper(r) {
				if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
					b.WriteByte('_')
				}
				r = unicode.ToLower(r)
			}
			b.WriteRune(r)
		}
		b.WriteByte('_')
	}
	return strings.TrimSuffix(b.String(), "_")
}

// Read parses CUR CSV from r and calls fn for each line item. It streams, so
// memory use does not grow with the export size. Iteration stops at the first
// error from fn or from parsing; parse errors carry the CSV line number.
func Read(r io.Reader, fn func(LineItem) error) error {
	cr := csv.NewReader(bufio.NewReader(r))
	cr.ReuseRecord = true
	header, err := cr.Read()
	if err != nil {
		return fmt.Errorf("read header: %w", err)
	}

	index := make(map[string]int, len(header))
	for i, h := range header {
		index[NormaliseHeader(h)] = i
	}
	pos := make([]int, len(columns))
	var missing []string
	for i, c := range columns {
		p, ok := index[c.name]
		if !ok {
			p = -1
			if c.required {
				missing = append(missing, c.name)
			}
		}
		pos[i] = p
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s", ErrMissingColumns, strings.Join(missing, ", "))
	}

	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var li LineItem
		for i, c := range columns {
			if pos[i] < 0 {
				continue
			}
			if err := c.set(&li, strings.TrimSpace(rec[pos[i]])); err != nil {
				line, _ := cr.FieldPos(pos[i])
				return fmt.Errorf("line %d, column %s: %w", line, c.name, err)
			}
		}
		if err := fn(li); err != nil {
			return err
		}
	}
}

// ReadFile is Read for a path; files ending in .gz are decompressed.
func ReadFile(path string, fn func(LineItem) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return ReadNamed(path, f, fn)
}

// ReadNamed is Read for a stream called name (a path or a file name in the
// browser). Names ending in .gz are decompressed; errors carry the name.
func ReadNamed(name string, r io.Reader, fn func(LineItem) error) error {
	if strings.HasSuffix(name, ".gz") {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		defer gz.Close()
		r = gz
	}
	if err := Read(r, fn); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
