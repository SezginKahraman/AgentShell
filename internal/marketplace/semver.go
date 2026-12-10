package marketplace

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

// Version bir semver sürümüdür (yapı bilgisi yok sayılır).
type Version struct {
	Major, Minor, Patch int
	Pre                 string
}

// ParseVersion "1.2.3" ya da "1.2.3-rc.1" biçimindeki sürümü ayrıştırır.
func ParseVersion(s string) (Version, error) {
	m := semverPattern.FindStringSubmatch(strings.TrimPrefix(strings.TrimSpace(s), "v"))
	if m == nil {
		return Version{}, fmt.Errorf("geçersiz sürüm %q (semver: 1.2.3)", s)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch, _ := strconv.Atoi(m[3])
	return Version{major, minor, patch, m[4]}, nil
}

// Compare a<b için -1, eşitse 0, a>b için 1 döner; ön sürüm (rc) aynı numaralı kararlı sürümden küçüktür.
func (a Version) Compare(b Version) int {
	for _, pair := range [][2]int{{a.Major, b.Major}, {a.Minor, b.Minor}, {a.Patch, b.Patch}} {
		if pair[0] != pair[1] {
			if pair[0] < pair[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.Pre == b.Pre:
		return 0
	case a.Pre == "":
		return 1
	case b.Pre == "":
		return -1
	case a.Pre < b.Pre:
		return -1
	}
	return 1
}

func (a Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", a.Major, a.Minor, a.Patch)
	if a.Pre != "" {
		s += "-" + a.Pre
	}
	return s
}

type comparator struct {
	op      string
	version Version
}

// Range bir sürüm aralığıdır: boşluk ya da virgülle ayrılmış karşılaştırıcıların kesişimi (>=1.0.0 <2.0.0, ^1.2.0, ~1.2.0, =1.0.0).
type Range struct{ parts []comparator }

var comparatorPattern = regexp.MustCompile(`^(>=|<=|>|<|=|\^|~)?\s*(\S+)$`)

// ParseRange bir sürüm aralığı ifadesini ayrıştırır; boş ifade her sürümü kabul eder.
func ParseRange(s string) (Range, error) {
	var r Range
	for _, token := range strings.FieldsFunc(s, func(c rune) bool { return c == ' ' || c == ',' }) {
		m := comparatorPattern.FindStringSubmatch(token)
		if m == nil {
			return Range{}, fmt.Errorf("geçersiz aralık %q", token)
		}
		op := m[1]
		if op == "" {
			op = "="
		}
		version, err := ParseVersion(m[2])
		if err != nil {
			return Range{}, fmt.Errorf("geçersiz aralık %q: %v", token, err)
		}
		r.parts = append(r.parts, comparator{op, version})
	}
	// Ayrı yazılmış işleç ("- >= 1.0.0") desteklenmez; "<işleç><sürüm>" bitişik ya da tek tokendır.
	return r, nil
}

// Satisfies sürümün aralığa uyup uymadığını söyler.
func (r Range) Satisfies(v Version) bool {
	for _, part := range r.parts {
		c := v.Compare(part.version)
		switch part.op {
		case ">=":
			if c < 0 {
				return false
			}
		case ">":
			if c <= 0 {
				return false
			}
		case "<=":
			if c > 0 {
				return false
			}
		case "<":
			if c >= 0 {
				return false
			}
		case "=":
			if c != 0 {
				return false
			}
		case "^":
			upper := Version{Major: part.version.Major + 1}
			if part.version.Major == 0 {
				upper = Version{Minor: part.version.Minor + 1}
			}
			if c < 0 || v.Compare(upper) >= 0 {
				return false
			}
		case "~":
			if c < 0 || v.Compare(Version{Major: part.version.Major, Minor: part.version.Minor + 1}) >= 0 {
				return false
			}
		}
	}
	return true
}
