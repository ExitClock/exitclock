// Package catalog maps cloud line items to service kinds and kinds to the
// offerings of EU providers. All data lives in the embedded YAML files, so a
// change in a provider's portfolio is a data change, not a code change.
package catalog

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/exitclock/exitclock/internal/cur"
)

// Lock-in levels of a kind on the source cloud.
const (
	LockinNone   = "none"
	LockinMedium = "medium"
	LockinHigh   = "high"
)

// Fit says how a provider covers a kind.
const (
	FitManaged    = "managed"     // the provider runs an equivalent service
	FitSelfHosted = "self_hosted" // run open-source software on the provider's VMs
	FitNone       = "none"        // no practical equivalent; the application must change
	FitUnknown    = "unknown"     // not verified yet
)

// Effort to move one kind to one provider.
const (
	EffortNone    = "ok"      // like-for-like move
	EffortAdapt   = "adapt"   // equivalent exists, but configuration or code changes
	EffortBlocker = "blocker" // no equivalent; redesign or a third-party service
	EffortUnknown = "unknown"
)

// Kinds that the classifier assigns without a rule.
const (
	KindOverhead   = "overhead"
	KindCommitment = "commitment"
	KindUnmapped   = "unmapped"
)

// Kind is a category of service that can be compared across providers.
type Kind struct {
	ID     string `yaml:"-"`
	Name   string `yaml:"name"`
	Lockin string `yaml:"lockin"`
	// Dropped kinds (support plans, unused commitments, tax and credits) are
	// not part of the like-for-like comparison.
	Dropped bool `yaml:"dropped"`
}

// Rule assigns a kind to line items by product code and usage type.
type Rule struct {
	Product string `yaml:"product"`
	Usage   string `yaml:"usage"`
	Kind    string `yaml:"kind"`
}

func (r Rule) matches(li cur.LineItem) bool {
	return (r.Product == "" || r.Product == li.ProductCode) &&
		(r.Usage == "" || strings.Contains(li.UsageType, r.Usage))
}

// Offering is one provider's answer to a kind.
type Offering struct {
	Fit     string `yaml:"fit"`
	Product string `yaml:"product"`
	URL     string `yaml:"url"`
	Note    string `yaml:"note"`
}

// Provider is an EU cloud provider and its offerings per kind.
type Provider struct {
	ID        string              `yaml:"-"`
	Name      string              `yaml:"name"`
	URL       string              `yaml:"url"`
	Checked   string              `yaml:"checked"` // date the offerings were last verified
	Offerings map[string]Offering `yaml:"offerings"`
}

// Catalog is the loaded, validated data.
type Catalog struct {
	Kinds     map[string]Kind
	Rules     []Rule
	Providers []Provider // sorted by ID
}

//go:embed aws.yaml
var awsYAML []byte

//go:embed providers.yaml
var providersYAML []byte

// Default returns the embedded catalog. It panics on invalid embedded data,
// which the package tests rule out.
func Default() *Catalog {
	c, err := Parse(awsYAML, providersYAML)
	if err != nil {
		panic(err)
	}
	return c
}

// Parse loads and validates catalog data.
func Parse(source, providers []byte) (*Catalog, error) {
	var src struct {
		Kinds map[string]Kind `yaml:"kinds"`
		Rules []Rule          `yaml:"rules"`
	}
	if err := strictUnmarshal(source, &src); err != nil {
		return nil, fmt.Errorf("source catalog: %w", err)
	}
	var prov struct {
		Providers map[string]Provider `yaml:"providers"`
	}
	if err := strictUnmarshal(providers, &prov); err != nil {
		return nil, fmt.Errorf("provider catalog: %w", err)
	}

	c := &Catalog{Kinds: src.Kinds, Rules: src.Rules}
	var errs []string
	for id, k := range c.Kinds {
		k.ID = id
		c.Kinds[id] = k
		if !oneOf(k.Lockin, LockinNone, LockinMedium, LockinHigh) {
			errs = append(errs, fmt.Sprintf("kind %s: bad lockin %q", id, k.Lockin))
		}
	}
	for _, id := range []string{KindOverhead, KindCommitment, KindUnmapped} {
		if _, ok := c.Kinds[id]; !ok {
			errs = append(errs, "missing built-in kind "+id)
		}
	}
	for i, r := range c.Rules {
		if _, ok := c.Kinds[r.Kind]; !ok {
			errs = append(errs, fmt.Sprintf("rule %d: unknown kind %q", i, r.Kind))
		}
	}
	for id, p := range prov.Providers {
		p.ID = id
		for kind, o := range p.Offerings {
			if _, ok := c.Kinds[kind]; !ok {
				errs = append(errs, fmt.Sprintf("provider %s: unknown kind %q", id, kind))
			}
			if !oneOf(o.Fit, FitManaged, FitSelfHosted, FitNone, FitUnknown) {
				errs = append(errs, fmt.Sprintf("provider %s, kind %s: bad fit %q", id, kind, o.Fit))
			}
			if o.Fit == FitManaged && o.URL == "" {
				errs = append(errs, fmt.Sprintf("provider %s, kind %s: managed offering needs a source url", id, kind))
			}
		}
		c.Providers = append(c.Providers, p)
	}
	sort.Slice(c.Providers, func(i, j int) bool { return c.Providers[i].ID < c.Providers[j].ID })
	if len(errs) > 0 {
		sort.Strings(errs)
		return nil, fmt.Errorf("invalid catalog:\n  %s", strings.Join(errs, "\n  "))
	}
	return c, nil
}

// Classify returns the kind of a line item. Tax, credits and refunds are
// overhead and RI/Savings Plan fees are commitment, regardless of product;
// anything no rule matches is unmapped.
func (c *Catalog) Classify(li cur.LineItem) Kind {
	switch li.Type {
	case cur.TypeTax, cur.TypeCredit, cur.TypeRefund:
		return c.Kinds[KindOverhead]
	case cur.TypeRIFee, cur.TypeSavingsPlanRecurringFee:
		return c.Kinds[KindCommitment] // amortised value is the unused part only
	}
	for _, r := range c.Rules {
		if r.matches(li) {
			return c.Kinds[r.Kind]
		}
	}
	return c.Kinds[KindUnmapped]
}

// Offering returns how provider p covers kind; kinds a provider does not list
// have no equivalent there.
func (p Provider) Offering(kind string) Offering {
	if o, ok := p.Offerings[kind]; ok {
		return o
	}
	return Offering{Fit: FitNone}
}

// Effort rates moving kind k to provider p. Lock-in on the source side and the
// provider's fit combine: a managed equivalent of a proprietary API still
// needs application changes.
func (p Provider) Effort(k Kind) string {
	if k.Dropped {
		return EffortNone
	}
	if k.ID == KindUnmapped {
		return EffortUnknown
	}
	switch p.Offering(k.ID).Fit {
	case FitManaged:
		if k.Lockin == LockinHigh {
			return EffortAdapt
		}
		return EffortNone
	case FitSelfHosted:
		return EffortAdapt
	case FitUnknown:
		return EffortUnknown
	}
	return EffortBlocker
}

func strictUnmarshal(data []byte, v any) error {
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	return dec.Decode(v)
}

func oneOf(s string, options ...string) bool {
	for _, o := range options {
		if s == o {
			return true
		}
	}
	return false
}
