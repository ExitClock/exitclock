package catalog

import (
	"strings"
	"testing"

	"github.com/exitclock/exitclock/internal/cur"
)

func TestDefaultLoads(t *testing.T) {
	c := Default()
	if len(c.Providers) != 3 {
		t.Fatalf("got %d providers, want 3", len(c.Providers))
	}
	for _, p := range c.Providers {
		if p.Name == "" || p.Checked == "" {
			t.Errorf("provider %s lacks name or checked date", p.ID)
		}
	}
}

func TestClassifySample(t *testing.T) {
	c := Default()
	got := map[string]string{} // usage type or line type -> kind
	err := cur.ReadFile("../../testdata/cur2/sample.csv", func(li cur.LineItem) error {
		key := li.UsageType
		if key == "" {
			key = li.Type
		}
		got[key] = c.Classify(li).ID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"EUC1-BoxUsage:m6i.xlarge":        "compute",
		"EUC1-InstanceUsage:db.r6g.large": "managed_sql",
		"EUC1-EBS:VolumeUsage.gp3":        "block_storage",
		"EUC1-TimedStorage-ByteHrs":       "key_value_db", // last row with this usage type is DynamoDB
		"EUC1-DataTransfer-Out-Bytes":     "egress",
		"EU-DataTransfer-Out-Bytes":       "egress", // CloudFront egress
		"EUC1-NatGateway-Hours":           "nat_gateway",
		"EUC1-Lambda-GB-Second":           "functions",
		"EUC1-Requests-Tier1":             "queue",
		"EUC1-AmazonEKS-Hours:perCluster": "managed_kubernetes",
		"EUC1-LoadBalancerUsage":          "load_balancer",
		"ComputeSP:1yrNoUpfront":          "commitment",
		cur.TypeTax:                       KindOverhead,
		cur.TypeCredit:                    KindOverhead,
	} {
		if got[key] != want {
			t.Errorf("%s classified as %q, want %q", key, got[key], want)
		}
	}
	for key, kind := range got {
		if kind == KindUnmapped {
			t.Errorf("%s is unmapped; the sample should be fully covered", key)
		}
	}
}

func TestClassifyUnknownProduct(t *testing.T) {
	k := Default().Classify(cur.LineItem{Type: cur.TypeUsage, ProductCode: "AmazonSomethingNew"})
	if k.ID != KindUnmapped {
		t.Errorf("got %q, want unmapped", k.ID)
	}
}

func TestEffort(t *testing.T) {
	c := Default()
	byID := map[string]Provider{}
	for _, p := range c.Providers {
		byID[p.ID] = p
	}
	for _, tc := range []struct{ provider, kind, want string }{
		{"hetzner", "compute", EffortNone},
		{"hetzner", "managed_kubernetes", EffortAdapt}, // self-hosted
		{"hetzner", "functions", EffortBlocker},        // not listed
		{"hetzner", "cdn", EffortBlocker},
		{"scaleway", "functions", EffortAdapt}, // managed, but proprietary source API
		{"scaleway", "managed_kubernetes", EffortNone},
		{"ovh", "dns", EffortUnknown},
		{"ovh", "key_value_db", EffortBlocker},
		{"ovh", "support", EffortNone}, // dropped
		{"ovh", KindUnmapped, EffortUnknown},
	} {
		if got := byID[tc.provider].Effort(c.Kinds[tc.kind]); got != tc.want {
			t.Errorf("%s/%s effort = %q, want %q", tc.provider, tc.kind, got, tc.want)
		}
	}
}

func TestParseRejectsBadData(t *testing.T) {
	const kinds = "kinds:\n  overhead: {name: O, lockin: none}\n  unmapped: {name: U, lockin: medium}\n  compute: {name: C, lockin: none}\n"
	for name, tc := range map[string]struct{ src, prov, want string }{
		"unknown rule kind":   {kinds + "rules:\n  - {product: X, kind: nope}\n", "providers: {}\n", `unknown kind "nope"`},
		"bad lockin":          {"kinds:\n  overhead: {name: O, lockin: none}\n  unmapped: {name: U, lockin: some}\n", "providers: {}\n", "bad lockin"},
		"missing built-in":    {"kinds:\n  compute: {name: C, lockin: none}\n", "providers: {}\n", "missing built-in kind overhead"},
		"unknown field":       {kinds + "colour: blue\n", "providers: {}\n", "colour"},
		"bad fit":             {kinds, "providers:\n  x:\n    offerings:\n      compute: {fit: maybe}\n", "bad fit"},
		"managed without url": {kinds, "providers:\n  x:\n    offerings:\n      compute: {fit: managed}\n", "needs a source url"},
		"provider bad kind":   {kinds, "providers:\n  x:\n    offerings:\n      gpu: {fit: none}\n", `unknown kind "gpu"`},
	} {
		_, err := Parse([]byte(tc.src), []byte(tc.prov))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want error containing %q", name, err, tc.want)
		}
	}
}

func TestClassifyCommitmentFees(t *testing.T) {
	c := Default()
	for _, typ := range []string{cur.TypeRIFee, cur.TypeSavingsPlanRecurringFee} {
		if k := c.Classify(cur.LineItem{Type: typ, ProductCode: "AmazonRDS"}); k.ID != KindCommitment || !k.Dropped {
			t.Errorf("%s classified as %s", typ, k.ID)
		}
	}
}
