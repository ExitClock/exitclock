package readiness

import (
	"math"
	"strings"
	"testing"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/cur"
)

func TestAssessLevels(t *testing.T) {
	for _, tc := range []struct {
		answers string
		want    string
	}{
		{"infra=0,apps=0,deploy=0,rebuild=0,restore=0", "L0"},
		{"infra=1,apps=0,deploy=1,rebuild=0,restore=1", "L1"},
		{"infra=0,apps=1,deploy=0,rebuild=0,restore=0", "L1"},
		{"infra=2,apps=2,deploy=1,rebuild=1,restore=1", "L2"},
		{"infra=2,apps=3,deploy=1,rebuild=2,restore=1", "L3"},
		{"infra=2,apps=3,deploy=2,rebuild=0,restore=1", "L3"}, // GitOps, but rebuild not possible
		{"infra=2,apps=3,deploy=2,rebuild=1,restore=1", "L4"},
		{"infra=1,apps=3,deploy=2,rebuild=2,restore=1", "L1"}, // Kubernetes without IaC stops at L1
	} {
		a, err := ParseAnswers(tc.answers)
		if err != nil {
			t.Fatal(err)
		}
		if got := Assess(a).Level.Name; got != tc.want {
			t.Errorf("%s: level %s, want %s", tc.answers, got, tc.want)
		}
	}
}

func TestAssessFindings(t *testing.T) {
	a, _ := ParseAnswers("infra=2,apps=2,deploy=1,rebuild=1,restore=0")
	f := strings.Join(Assess(a).Findings, "\n")
	for _, want := range []string{"not been tested", "restore", "task definitions"} {
		if !strings.Contains(f, want) {
			t.Errorf("findings miss %q:\n%s", want, f)
		}
	}
	a, _ = ParseAnswers("infra=2,apps=3,deploy=2,rebuild=2,restore=1")
	if f := Assess(a).Findings; len(f) != 0 {
		t.Errorf("L4 with tested rebuild and restore should have no findings, got %v", f)
	}
}

func TestParseAnswersErrors(t *testing.T) {
	for in, want := range map[string]string{
		"infra=2": "missing answer for apps",
		"infra=9,apps=0,deploy=0,rebuild=0,restore=0":          "infra: 9 is not an option",
		"infra=0,apps=0,deploy=0,rebuild=0,restore=0,colour=1": "unknown question colour",
		"infra":   "want question=value",
		"infra=x": "not a number",
	} {
		_, err := ParseAnswers(in)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseAnswers(%q) = %v, want error containing %q", in, err, want)
		}
	}
}

func TestQuestionsAreConsistent(t *testing.T) {
	if len(Questions) != 5 {
		t.Errorf("%d questions, want 5", len(Questions))
	}
	for i, l := range Levels {
		if l.N != i {
			t.Errorf("Levels[%d].N = %d", i, l.N)
		}
	}
	if len(levelRules) != len(Levels) {
		t.Errorf("%d level rules for %d levels", len(levelRules), len(Levels))
	}
}

func TestLockinScoreSample(t *testing.T) {
	cat := catalog.Default()
	a := analysis.New(cat)
	if err := cur.ReadFile("../../testdata/cur2/sample.csv", a.Add); err != nil {
		t.Fatal(err)
	}
	score, band := LockinScore(a.Result(), cat)
	// high: DynamoDB 30 + Lambda 13.10 + SQS 4.20 = 47.30
	// medium: RDS 150 -> 75 (RI fee is commitment); comparable 895.32
	want := 100 * (47.30 + 75) / 895.32
	if math.Abs(score-want) > 0.01 || band != LockinLow {
		t.Errorf("score %.2f %s, want %.2f low", score, band, want)
	}
}

func TestLockinBands(t *testing.T) {
	cat := catalog.Default()
	for _, tc := range []struct {
		byKind map[string]float64
		want   string
	}{
		{map[string]float64{"compute": 100}, LockinLow},
		{map[string]float64{"compute": 80, "functions": 20}, LockinMedium},
		{map[string]float64{"compute": 50, "key_value_db": 50}, LockinHigh},
		{map[string]float64{}, LockinLow},
	} {
		var total float64
		for _, v := range tc.byKind {
			total += v
		}
		_, band := LockinScore(analysis.Result{ByKind: tc.byKind, Comparable: total}, cat)
		if band != tc.want {
			t.Errorf("%v: band %s, want %s", tc.byKind, band, tc.want)
		}
	}
}
