// Package cur reads AWS Cost and Usage Report exports.
//
// The reader targets the CUR 2.0 fixed schema (snake_case column names). Legacy
// CUR headers such as "lineItem/ProductCode" are normalised to their CUR 2.0
// names, so both formats go through the same code path.
package cur

import "time"

// Line item types that need special handling when computing amortised cost.
// Names follow the line_item_line_item_type values in the AWS CUR data dictionary.
const (
	TypeUsage                   = "Usage"
	TypeDiscountedUsage         = "DiscountedUsage"
	TypeRIFee                   = "RIFee"
	TypeFee                     = "Fee"
	TypeSavingsPlanCoveredUsage = "SavingsPlanCoveredUsage"
	TypeSavingsPlanRecurringFee = "SavingsPlanRecurringFee"
	TypeSavingsPlanNegation     = "SavingsPlanNegation"
	TypeSavingsPlanUpfrontFee   = "SavingsPlanUpfrontFee"
	TypeTax                     = "Tax"
	TypeCredit                  = "Credit"
	TypeRefund                  = "Refund"
)

// LineItem is the subset of a CUR row that Exitclock uses. Monetary values are
// in Currency; columns absent from the export are left at their zero value.
type LineItem struct {
	AccountID      string
	Type           string
	ProductCode    string
	ProductFamily  string
	UsageType      string
	Operation      string
	ResourceID     string
	Region         string
	InstanceType   string
	PricingUnit    string
	Currency       string
	UsageStart     time.Time
	UsageAmount    float64
	UnblendedCost  float64
	ReservationARN string

	SavingsPlanEffectiveCost    float64
	SavingsPlanCommitmentToDate float64
	SavingsPlanUsedCommitment   float64

	ReservationEffectiveCost   float64
	ReservationUnusedAmortised float64
	ReservationUnusedRecurring float64
}

// EffectiveCost returns the amortised cost of the line item: Savings Plan and
// Reserved Instance commitments are spread over the usage they cover, and the
// fee/negation rows that would otherwise double count are zeroed. This is the
// number that compares fairly with an EU provider's monthly price.
//
// The rules mirror the amortised-cost query from the AWS CUR documentation.
func (li LineItem) EffectiveCost() float64 {
	switch li.Type {
	case TypeSavingsPlanCoveredUsage:
		return li.SavingsPlanEffectiveCost
	case TypeSavingsPlanRecurringFee:
		return li.SavingsPlanCommitmentToDate - li.SavingsPlanUsedCommitment
	case TypeSavingsPlanNegation, TypeSavingsPlanUpfrontFee:
		return 0
	case TypeDiscountedUsage:
		return li.ReservationEffectiveCost
	case TypeRIFee:
		return li.ReservationUnusedAmortised + li.ReservationUnusedRecurring
	case TypeFee:
		if li.ReservationARN != "" {
			return 0 // RI upfront payment, already amortised into DiscountedUsage
		}
	}
	return li.UnblendedCost
}
