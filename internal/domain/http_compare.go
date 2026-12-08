package domain

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	MaxHTTPCompareDiffEntries = 500
	maxHTTPCompareValueText   = 2048
	HTTPDiffAdded             = "added"
	HTTPDiffRemoved           = "removed"
	HTTPDiffChanged           = "changed"
)

// HTTPDiffEntry iki JSON gövdesi arasındaki tek bir yol farkıdır. Left/Right değerin
// kompakt JSON metnidir (string'ler tırnaklı); olmayan taraf boş kalır.
type HTTPDiffEntry struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}

type HTTPDiff struct {
	Entries   []HTTPDiffEntry `json:"entries"`
	Truncated bool            `json:"truncated,omitempty"`
}

// HTTPCompareSide bir ortamda gönderilen isteğin sonucudur. Gizli (secret) değerler
// URL, başlık, gövde ve hata metninden temizlenmiş olarak gelir.
type HTTPCompareSide struct {
	Environment string            `json:"environment"`
	Host        string            `json:"host,omitempty"`
	URL         string            `json:"url,omitempty"`
	Status      int               `json:"status,omitempty"`
	DurationMS  int               `json:"duration_ms,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	Truncated   bool              `json:"truncated,omitempty"`
	Error       string            `json:"error,omitempty"`
	ScriptLog   string            `json:"script_log,omitempty"`
	// SentAt yalnız geçmiş karşılaştırmasında dolar: saklanan girişin zamanı.
	SentAt *time.Time `json:"sent_at,omitempty"`
}

// HTTPCompareResult kayıtlı bir isteğin iki ortamdaki yanıtını ve alan farkını taşır.
// Diff yalnız iki gövde de JSON ise doludur; aksi hâlde DiffNote nedenini söyler.
type HTTPCompareResult struct {
	RequestID string          `json:"request_id"`
	Method    string          `json:"method"`
	Left      HTTPCompareSide `json:"left"`
	Right     HTTPCompareSide `json:"right"`
	Diff      *HTTPDiff       `json:"diff,omitempty"`
	DiffNote  string          `json:"diff_note,omitempty"`
}

// DiffJSONBodies iki gövdeyi JSON olarak çözüp yol bazlı farkı çıkarır. Nesneler anahtar adıyla
// (sıralı), diziler indeksle karşılaştırılır; yol söz dizimi beklentilerdekiyle aynıdır
// (hotels[0].final_rate). Gövdelerden biri JSON değilse hata döner ve alan farkı üretilmez.
func DiffJSONBodies(left, right string) (HTTPDiff, error) {
	leftRoot, err := parseJSONBody(left)
	if err != nil {
		return HTTPDiff{}, errors.New("left body is not JSON")
	}
	rightRoot, err := parseJSONBody(right)
	if err != nil {
		return HTTPDiff{}, errors.New("right body is not JSON")
	}
	diff := HTTPDiff{Entries: []HTTPDiffEntry{}}
	diffJSONValues(&diff, "", leftRoot, rightRoot)
	return diff, nil
}

func (d *HTTPDiff) add(entry HTTPDiffEntry) {
	if len(d.Entries) >= MaxHTTPCompareDiffEntries {
		d.Truncated = true
		return
	}
	d.Entries = append(d.Entries, entry)
}

func diffPathKey(parent, key string) string {
	if parent == "" {
		return key
	}
	return parent + "." + key
}

func diffPathIndex(parent string, index int) string {
	return parent + "[" + strconv.Itoa(index) + "]"
}

func diffValueText(value any) string {
	text := compactJSON(value)
	if len(text) > maxHTTPCompareValueText {
		text = text[:maxHTTPCompareValueText] + "…"
	}
	return text
}

func diffJSONValues(diff *HTTPDiff, path string, left, right any) {
	if diff.Truncated {
		return
	}
	switch l := left.(type) {
	case map[string]any:
		if r, ok := right.(map[string]any); ok {
			keys := make([]string, 0, len(l)+len(r))
			for key := range l {
				keys = append(keys, key)
			}
			for key := range r {
				if _, shared := l[key]; !shared {
					keys = append(keys, key)
				}
			}
			sort.Strings(keys)
			for _, key := range keys {
				child := diffPathKey(path, key)
				lv, inLeft := l[key]
				rv, inRight := r[key]
				switch {
				case inLeft && !inRight:
					diff.add(HTTPDiffEntry{Path: child, Kind: HTTPDiffRemoved, Left: diffValueText(lv)})
				case !inLeft && inRight:
					diff.add(HTTPDiffEntry{Path: child, Kind: HTTPDiffAdded, Right: diffValueText(rv)})
				default:
					diffJSONValues(diff, child, lv, rv)
				}
			}
			return
		}
	case []any:
		if r, ok := right.([]any); ok {
			for i := 0; i < len(l) || i < len(r); i++ {
				child := diffPathIndex(path, i)
				switch {
				case i >= len(r):
					diff.add(HTTPDiffEntry{Path: child, Kind: HTTPDiffRemoved, Left: diffValueText(l[i])})
				case i >= len(l):
					diff.add(HTTPDiffEntry{Path: child, Kind: HTTPDiffAdded, Right: diffValueText(r[i])})
				default:
					diffJSONValues(diff, child, l[i], r[i])
				}
			}
			return
		}
	}
	// Yaprak değerler ya da tür uyuşmazlığı: kompakt metin eşitse fark yok.
	leftText, rightText := compactJSON(left), compactJSON(right)
	if leftText == rightText {
		return
	}
	if path == "" {
		path = "$"
	}
	diff.add(HTTPDiffEntry{Path: path, Kind: HTTPDiffChanged, Left: diffValueText(left), Right: diffValueText(right)})
}

// ValidateHTTPCompareEnvironments tam olarak iki farklı ve kütüphanede var olan ortam adı ister.
func ValidateHTTPCompareEnvironments(names, library []string) ([]string, error) {
	if len(names) != 2 {
		return nil, fmt.Errorf("%w: exactly two environments are required", ErrHTTPRequest)
	}
	out := make([]string, 0, 2)
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			return nil, fmt.Errorf("%w: environment name is required", ErrHTTPRequest)
		}
		normalized, err := NormalizeStackEnvironment(name, library)
		if err != nil {
			return nil, err
		}
		out = append(out, normalized)
	}
	if out[0] == out[1] {
		return nil, fmt.Errorf("%w: environments must be two different profiles", ErrHTTPRequest)
	}
	return out, nil
}

// HTTPMethodReadOnly GET, HEAD ve OPTIONS'ı salt okunur sayar; karşılaştırma yalnız bunlara onaysız izin verir.
func HTTPMethodReadOnly(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "", "GET", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}
