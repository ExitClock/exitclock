package estimate

import (
	"regexp"
	"strconv"
	"strings"
)

// Spec is the size of an AWS instance type.
type Spec struct {
	VCPU, RAMGB float64
	Burstable   bool // t family: shared, credit-based CPU
	Arm         bool // Graviton
}

// instanceRe splits "m6i.xlarge" or "db.r6g.large" into class, generation,
// attributes and size.
var instanceRe = regexp.MustCompile(`^(?:db\.|cache\.)?([a-z])(\d+)([a-z-]*)\.(\w+)$`)

// ramPerVCPU is GiB per vCPU for the general-purpose classes. Other classes
// (storage, GPU, high-memory) are not estimated.
var ramPerVCPU = map[string]float64{"c": 2, "m": 4, "r": 8}

// tSizes are the t3/t4g sizes; t2 differs for the small sizes.
var tSizes = map[string]Spec{
	"nano": {2, 0.5, true, false}, "micro": {2, 1, true, false}, "small": {2, 2, true, false},
	"medium": {2, 4, true, false}, "large": {2, 8, true, false}, "xlarge": {4, 16, true, false},
	"2xlarge": {8, 32, true, false},
}
var t2Sizes = map[string]Spec{
	"nano": {1, 0.5, true, false}, "micro": {1, 1, true, false}, "small": {1, 2, true, false},
}

// vcpuForSize returns the vCPU count of the c/m/r size names.
func vcpuForSize(size string) (float64, bool) {
	switch size {
	case "medium":
		return 1, true
	case "large":
		return 2, true
	case "xlarge":
		return 4, true
	}
	if n, err := strconv.Atoi(strings.TrimSuffix(size, "xlarge")); err == nil && strings.HasSuffix(size, "xlarge") && n > 0 {
		return float64(4 * n), true
	}
	return 0, false
}

// ParseInstanceType derives vCPU and memory from the AWS naming convention
// for the c, m, r and t classes. Other classes return ok=false and are carried
// at their AWS cost.
func ParseInstanceType(t string) (Spec, bool) {
	m := instanceRe.FindStringSubmatch(t)
	if m == nil {
		return Spec{}, false
	}
	class, gen, attrs, size := m[1], m[2], m[3], m[4]
	arm := strings.Contains(attrs, "g")
	if class == "t" {
		s, ok := tSizes[size]
		if gen == "2" {
			if s2, ok2 := t2Sizes[size]; ok2 {
				s, ok = s2, true
			}
		}
		s.Arm = arm
		return s, ok
	}
	ratio, ok := ramPerVCPU[class]
	if !ok || size == "metal" {
		return Spec{}, false
	}
	vcpu, ok := vcpuForSize(size)
	if !ok {
		return Spec{}, false
	}
	return Spec{VCPU: vcpu, RAMGB: vcpu * ratio, Arm: arm}, true
}
