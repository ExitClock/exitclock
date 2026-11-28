// Package readiness rates how ready a team is to leave its cloud: the exit
// level L0–L4 from five questions, and a lock-in score from the bill.
//
// Both are models, not measurements. The report says so.
package readiness

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/exitclock/exitclock/internal/analysis"
	"github.com/exitclock/exitclock/internal/catalog"
)

// Option is one answer to a question; Value is what the level rules test.
type Option struct {
	Value int
	Label string
}

// Question is one of the five readiness questions.
type Question struct {
	ID      string
	Text    string
	Options []Option
}

// Question IDs.
const (
	QInfra   = "infra"
	QApps    = "apps"
	QDeploy  = "deploy"
	QRebuild = "rebuild"
	QRestore = "restore"
)

// Questions is the single source for every front end (CLI, report, browser).
var Questions = []Question{
	{QInfra, "How is your infrastructure created?", []Option{
		{0, "By hand in the cloud console"},
		{1, "With scripts or the cloud CLI"},
		{2, "With infrastructure as code (Terraform, OpenTofu, Pulumi)"},
	}},
	{QApps, "How do your applications run?", []Option{
		{0, "On servers configured by hand"},
		{1, "On servers built from images or configuration management (Ansible)"},
		{2, "In containers, without Kubernetes (ECS, Docker Compose)"},
		{3, "On Kubernetes"},
	}},
	{QDeploy, "How do changes reach production?", []Option{
		{0, "Someone deploys by hand"},
		{1, "A CI pipeline pushes them"},
		{2, "GitOps: the cluster pulls from git (Flux, Argo CD)"},
	}},
	{QRebuild, "Could you rebuild production from git in a new account?", []Option{
		{0, "No"},
		{1, "Yes, with manual steps"},
		{2, "Yes, and we have tested it"},
	}},
	{QRestore, "When did you last restore production data from a backup?", []Option{
		{0, "Never, or more than a year ago"},
		{1, "Within the last year"},
	}},
}

// Level is an exit-readiness level.
type Level struct {
	N           int
	Name        string
	Description string
}

// Levels, indexed by N.
var Levels = []Level{
	{0, "L0", "Manual: infrastructure is built by hand"},
	{1, "L1", "Scripted: scripts or images, but no full infrastructure as code"},
	{2, "L2", "Infrastructure as code"},
	{3, "L3", "Infrastructure as code with containers on Kubernetes"},
	{4, "L4", "Kubernetes with GitOps: production can be recreated from git"},
}

// Answers maps question ID to the chosen option value.
type Answers map[string]int

// ParseAnswers reads "infra=2,apps=3,...". Every question must be answered
// with one of its option values.
func ParseAnswers(s string) (Answers, error) {
	a := Answers{}
	for _, part := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			return nil, fmt.Errorf("answer %q: want question=value", part)
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("answer %q: value is not a number", part)
		}
		a[k] = n
	}
	return a, a.Validate()
}

// String formats answers in question order, as ParseAnswers reads them.
func (a Answers) String() string {
	parts := make([]string, 0, len(Questions))
	for _, q := range Questions {
		if v, ok := a[q.ID]; ok {
			parts = append(parts, fmt.Sprintf("%s=%d", q.ID, v))
		}
	}
	return strings.Join(parts, ",")
}

// Validate checks that every question has a valid answer and nothing else.
func (a Answers) Validate() error {
	var errs []string
	known := map[string]bool{}
	for _, q := range Questions {
		known[q.ID] = true
		v, ok := a[q.ID]
		if !ok {
			errs = append(errs, "missing answer for "+q.ID)
			continue
		}
		if q.option(v) == nil {
			errs = append(errs, fmt.Sprintf("%s: %d is not an option", q.ID, v))
		}
	}
	for id := range a {
		if !known[id] {
			errs = append(errs, "unknown question "+id)
		}
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		return fmt.Errorf("answers: %s", strings.Join(errs, "; "))
	}
	return nil
}

func (q Question) option(v int) *Option {
	for i := range q.Options {
		if q.Options[i].Value == v {
			return &q.Options[i]
		}
	}
	return nil
}

// levelRules: level N requires every rule up to and including N.
var levelRules = []func(Answers) bool{
	1: func(a Answers) bool { return a[QInfra] >= 1 || a[QApps] >= 1 },
	2: func(a Answers) bool { return a[QInfra] == 2 },
	3: func(a Answers) bool { return a[QApps] == 3 },
	4: func(a Answers) bool { return a[QDeploy] == 2 && a[QRebuild] >= 1 },
}

// Assessment is the outcome of the questionnaire.
type Assessment struct {
	Level    Level
	Findings []string // risks that hold regardless of level
}

// Assess returns the highest level whose rules, and all lower ones, hold.
// Call Validate first; unanswered questions count as 0.
func Assess(a Answers) Assessment {
	n := 0
	for n+1 < len(levelRules) && levelRules[n+1](a) {
		n++
	}
	var f []string
	if a[QRebuild] < 2 {
		f = append(f, "Rebuilding production from git has not been tested; a migration will find the gaps the hard way.")
	}
	if a[QRestore] == 0 {
		f = append(f, "No recent restore from backup; data migration is the riskiest step without one.")
	}
	if a[QApps] == 2 {
		f = append(f, "Containers without Kubernetes: task definitions have to be rewritten for the new platform.")
	}
	return Assessment{Level: Levels[n], Findings: f}
}

// Lock-in bands.
const (
	LockinLow    = "low"
	LockinMedium = "medium"
	LockinHigh   = "high"
)

// Lock-in thresholds on the 0–100 score. A model, not a measurement.
const (
	mediumFrom = 15
	highFrom   = 40
)

// LockinScore is the share of comparable monthly spend on services with
// source-side lock-in: high counts fully, medium half. 0 = all commodity.
func LockinScore(r analysis.Result, cat *catalog.Catalog) (score float64, band string) {
	if r.Comparable <= 0 {
		return 0, LockinLow
	}
	weight := map[string]float64{catalog.LockinHigh: 1, catalog.LockinMedium: 0.5}
	var locked float64
	for id, cost := range r.ByKind {
		k := cat.Kinds[id]
		if !k.Dropped {
			locked += cost * weight[k.Lockin]
		}
	}
	score = 100 * locked / r.Comparable
	switch {
	case score >= highFrom:
		band = LockinHigh
	case score >= mediumFrom:
		band = LockinMedium
	default:
		band = LockinLow
	}
	return score, band
}
