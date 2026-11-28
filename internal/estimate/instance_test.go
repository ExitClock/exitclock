package estimate

import "testing"

func TestParseInstanceType(t *testing.T) {
	for in, want := range map[string]Spec{
		"m6i.xlarge":       {VCPU: 4, RAMGB: 16},
		"c6i.2xlarge":      {VCPU: 8, RAMGB: 16},
		"r5.large":         {VCPU: 2, RAMGB: 16},
		"m7g.medium":       {VCPU: 1, RAMGB: 4, Arm: true},
		"c7gn.16xlarge":    {VCPU: 64, RAMGB: 128, Arm: true},
		"db.r6g.large":     {VCPU: 2, RAMGB: 16, Arm: true},
		"cache.m6g.xlarge": {VCPU: 4, RAMGB: 16, Arm: true},
		"t3.micro":         {VCPU: 2, RAMGB: 1, Burstable: true},
		"t2.micro":         {VCPU: 1, RAMGB: 1, Burstable: true},
		"t2.medium":        {VCPU: 2, RAMGB: 4, Burstable: true},
		"t4g.small":        {VCPU: 2, RAMGB: 2, Burstable: true, Arm: true},
	} {
		got, ok := ParseInstanceType(in)
		if !ok || got != want {
			t.Errorf("%s = %+v (ok=%v), want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"i3.large", "p4d.24xlarge", "m5.metal", "x1e.xlarge", "g5.xlarge", "", "m5", "t3.huge"} {
		if s, ok := ParseInstanceType(in); ok {
			t.Errorf("%s parsed as %+v; want not estimated", in, s)
		}
	}
}
