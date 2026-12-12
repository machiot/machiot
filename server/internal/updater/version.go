package updater

import (
	"strconv"
	"strings"
)

type Semver struct {
	Major int
	Minor int
	Patch int
	Pre   string
}

func ParseVersion(raw string) (Semver, bool) {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "v"))
	if s == "" || s == "dev" {
		return Semver{}, false
	}
	if base, _, ok := strings.Cut(s, "+"); ok {
		s = base
	}
	core, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Semver{}, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
		return Semver{}, false
	}
	return Semver{Major: maj, Minor: min, Patch: pat, Pre: pre}, true
}

func (a Semver) Compare(b Semver) int {
	if a.Major != b.Major {
		return cmpInt(a.Major, b.Major)
	}
	if a.Minor != b.Minor {
		return cmpInt(a.Minor, b.Minor)
	}
	if a.Patch != b.Patch {
		return cmpInt(a.Patch, b.Patch)
	}
	if a.Pre == b.Pre {
		return 0
	}
	if a.Pre == "" {
		return 1
	}
	if b.Pre == "" {
		return -1
	}
	return comparePre(a.Pre, b.Pre)
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	return 1
}

func comparePre(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, erra := strconv.Atoi(pa[i])
		nb, errb := strconv.Atoi(pb[i])
		switch {
		case erra == nil && errb == nil:
			if na != nb {
				return cmpInt(na, nb)
			}
		case erra == nil:
			return -1
		case errb == nil:
			return 1
		case pa[i] != pb[i]:
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	if len(pa) == len(pb) {
		return 0
	}
	return cmpInt(len(pa), len(pb))
}

func IsNewer(current, candidate string) bool {
	cur, ok := ParseVersion(current)
	if !ok {
		return false
	}
	cand, ok := ParseVersion(candidate)
	if !ok {
		return false
	}
	return cand.Compare(cur) > 0
}
