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
	if m[4] != "" {
		for _, id := range strings.Split(m[4], ".") {
			if id == "" || (len(id) > 1 && id[0] == '0' && isNumeric(id)) {
				return Version{}, fmt.Errorf("geçersiz sürüm %q (ön sürüm kimlikleri boş olamaz, sayısal kimlik 0 ile başlayamaz)", s)
			}
		}
	}
	return Version{major, minor, patch, m[4]}, nil
}

func isNumeric(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// comparePre semver 2.0 ön sürüm önceliğini uygular: kimlikler tek tek karşılaştırılır; sayısal kimlikler sayı olarak, sayısal olmayanlar metin olarak; sayısal kimlik
// sayısal olmayandan küçüktür; önekleri eşit olan kümede kısa olan küçüktür.
func comparePre(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, y := as[i], bs[i]
		if x == y {
			continue
		}
		xn, yn := isNumeric(x), isNumeric(y)
		switch {
		case xn && yn:
			if len(x) != len(y) { // baştaki sıfır yok: uzun olan büyük
				if len(x) < len(y) {
					return -1
				}
				return 1
			}
			if x < y {
				return -1
			}
			return 1
		case xn:
			return -1
		case yn:
			return 1
		case x < y:
			return -1
		default:
			return 1
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	}
	return 0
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
	}
	return comparePre(a.Pre, b.Pre)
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
			switch {
			case part.version.Major == 0 && part.version.Minor == 0:
				upper = Version{Patch: part.version.Patch + 1}
			case part.version.Major == 0:
				upper = Version{Minor: part.version.Minor + 1}
			}
			if c < 0 || !belowUpper(v, upper) {
				return false
			}
		case "~":
			if c < 0 || !belowUpper(v, Version{Major: part.version.Major, Minor: part.version.Minor + 1}) {
				return false
			}
		}
	}
	return true
}

// belowUpper ^ ve ~ aralıklarının üst sınırını denetler: sürüm sınırdan küçük olmalı ve sınırın kendi ön sürümü (2.0.0-rc.1) de aralığın dışında kalmalıdır
// (ön sürüm kararlı sürümden küçük sayılsa da sonraki ana sürümün bir parçasıdır).
func belowUpper(v, upper Version) bool {
	if v.Major == upper.Major && v.Minor == upper.Minor && v.Patch == upper.Patch {
		return false
	}
	return v.Compare(upper) < 0
}
