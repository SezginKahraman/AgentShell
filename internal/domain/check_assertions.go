package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	MaxCheckAssertions       = 20
	MaxCheckAssertionPath    = 256
	MaxCheckAssertionValue   = 4096
	CheckAssertionExists     = "exists"
	CheckAssertionNotEmpty   = "not_empty"
	CheckAssertionEquals     = "equals"
	CheckAssertionContains   = "contains"
	errAssertionBodyNotJSON  = "response body is not JSON"
	errAssertionPathNotFound = "path not found"
)

// CheckAssertion bir HTTP yanıt gövdesindeki JSON alanına konan beklentidir.
// Path nokta ve köşeli parantez söz dizimini kullanır: hotels[0].final_rate.
type CheckAssertion struct {
	Path  string `json:"path"`
	Op    string `json:"op"`
	Value string `json:"value,omitempty"`
}

// CheckAssertionResult tek bir beklentinin sonucudur; Detail yalnız başarısızlıkta dolar.
type CheckAssertionResult struct {
	Assertion CheckAssertion
	Passed    bool
	Detail    string
}

func (r CheckAssertionResult) label() string {
	label := r.Assertion.Path + " " + r.Assertion.Op
	if checkAssertionNeedsValue(r.Assertion.Op) {
		label += " " + r.Assertion.Value
	}
	return label
}

// Line sonucu run log'una yazılacak tek satıra çevirir.
func (r CheckAssertionResult) Line() string {
	if r.Passed {
		return "✓ " + r.label()
	}
	return "✗ " + r.label() + ": " + r.Detail
}

// Summary başarısız bir beklentiyi StopReason için tek cümleye çevirir.
func (r CheckAssertionResult) Summary() string {
	return r.label() + ": " + r.Detail
}

func checkAssertionNeedsValue(op string) bool {
	return op == CheckAssertionEquals || op == CheckAssertionContains
}

// NormalizeCheckAssertions boşlukları kırpar; op küçük harfe çevrilir.
func NormalizeCheckAssertions(list []CheckAssertion) []CheckAssertion {
	if len(list) == 0 {
		return nil
	}
	out := make([]CheckAssertion, len(list))
	for i, item := range list {
		out[i] = CheckAssertion{Path: strings.TrimSpace(item.Path), Op: strings.ToLower(strings.TrimSpace(item.Op)), Value: item.Value}
	}
	return out
}

// ValidateCheckAssertions sayıyı, uzunlukları, op adlarını ve path sözdizimini doğrular.
func ValidateCheckAssertions(list []CheckAssertion) error {
	if len(list) > MaxCheckAssertions {
		return fmt.Errorf("at most %d assertions are allowed", MaxCheckAssertions)
	}
	for i, item := range list {
		prefix := fmt.Sprintf("assertions[%d]", i)
		if item.Path == "" || len(item.Path) > MaxCheckAssertionPath {
			return fmt.Errorf("%s: path is required and must be at most %d characters", prefix, MaxCheckAssertionPath)
		}
		if _, err := parseAssertionPath(item.Path); err != nil {
			return fmt.Errorf("%s: %w", prefix, err)
		}
		switch item.Op {
		case CheckAssertionExists, CheckAssertionNotEmpty:
		case CheckAssertionEquals:
		case CheckAssertionContains:
			if item.Value == "" {
				return fmt.Errorf("%s: contains requires a value", prefix)
			}
		default:
			return fmt.Errorf("%s: op must be exists, not_empty, equals, or contains", prefix)
		}
		if len(item.Value) > MaxCheckAssertionValue {
			return fmt.Errorf("%s: value must be at most %d characters", prefix, MaxCheckAssertionValue)
		}
	}
	return nil
}

// EvaluateCheckAssertions gövdeyi bir kez JSON olarak çözer ve her beklentiyi sırayla değerlendirir.
func EvaluateCheckAssertions(body string, list []CheckAssertion) []CheckAssertionResult {
	results := make([]CheckAssertionResult, 0, len(list))
	if len(list) == 0 {
		return results
	}
	root, parseErr := parseJSONBody(body)
	for _, item := range list {
		result := CheckAssertionResult{Assertion: item}
		if parseErr != nil {
			result.Detail = errAssertionBodyNotJSON
			results = append(results, result)
			continue
		}
		result.Passed, result.Detail = evaluateAssertion(root, item)
		results = append(results, result)
	}
	return results
}

// parseJSONBody gövdeyi tek bir JSON değeri olarak çözer. Sayılar float'a çevrilmesin diye
// UseNumber kullanılır: 12.50 gibi değerler metin olarak aynen karşılaştırılır.
func parseJSONBody(body string) (any, error) {
	var root any
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return nil, err
	}
	// Gövdenin sonunda artık veri varsa bu geçerli tek bir JSON değeri değildir.
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data")
	}
	return root, nil
}

func evaluateAssertion(root any, item CheckAssertion) (bool, string) {
	value, found, err := lookupAssertionPath(root, item.Path)
	if err != nil {
		return false, err.Error()
	}
	if !found {
		return false, errAssertionPathNotFound
	}
	switch item.Op {
	case CheckAssertionExists:
		return true, ""
	case CheckAssertionNotEmpty:
		if assertionValueEmpty(value) {
			return false, "got " + describeAssertionValue(value)
		}
		return true, ""
	case CheckAssertionEquals:
		if assertionValueText(value) == item.Value {
			return true, ""
		}
		return false, "got " + describeAssertionValue(value)
	case CheckAssertionContains:
		if strings.Contains(assertionValueText(value), item.Value) {
			return true, ""
		}
		return false, "got " + describeAssertionValue(value)
	default:
		return false, "unknown op " + item.Op
	}
}

type assertionStep struct {
	key   string
	index int
	isIdx bool
}

// parseAssertionPath "a.b[0].c" ve "[0].id" biçimlerini adımlara ayırır; joker karakter yok.
func parseAssertionPath(path string) ([]assertionStep, error) {
	invalid := fmt.Errorf("invalid path %q", path)
	var steps []assertionStep
	readKey := func(from int) int {
		end := from
		for end < len(path) && !strings.ContainsRune(".[]", rune(path[end])) {
			end++
		}
		return end
	}
	for i := 0; i < len(path); {
		switch path[i] {
		case '.':
			// Nokta yalnız bir anahtardan önce gelir ve yolun başında olamaz.
			end := readKey(i + 1)
			if i == 0 || end == i+1 {
				return nil, invalid
			}
			steps = append(steps, assertionStep{key: path[i+1 : end]})
			i = end
		case '[':
			closing := strings.IndexByte(path[i:], ']')
			if closing < 0 {
				return nil, invalid
			}
			digits := path[i+1 : i+closing]
			index, convErr := strconv.Atoi(digits)
			if convErr != nil || index < 0 || digits != strconv.Itoa(index) {
				return nil, fmt.Errorf("invalid path %q: array index must be a non-negative number", path)
			}
			steps = append(steps, assertionStep{index: index, isIdx: true})
			i += closing + 1
		case ']':
			return nil, invalid
		default:
			// Çıplak anahtar yalnız yolun başında olabilir: "a[0]b" geçersizdir.
			if i != 0 {
				return nil, invalid
			}
			end := readKey(i)
			steps = append(steps, assertionStep{key: path[i:end]})
			i = end
		}
	}
	if len(steps) == 0 {
		return nil, invalid
	}
	return steps, nil
}

// lookupAssertionPath yolu çözer. found=false yol yok demektir; null değer "bulundu" sayılır.
func lookupAssertionPath(root any, path string) (any, bool, error) {
	steps, err := parseAssertionPath(path)
	if err != nil {
		return nil, false, err
	}
	current := root
	for _, step := range steps {
		if step.isIdx {
			list, ok := current.([]any)
			if !ok || step.index >= len(list) {
				return nil, false, nil
			}
			current = list[step.index]
			continue
		}
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false, nil
		}
		next, present := object[step.key]
		if !present {
			return nil, false, nil
		}
		current = next
	}
	return current, true, nil
}

func assertionValueEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

// assertionValueText karşılaştırma için kanonik metni verir: string ham, diğerleri JSON gösterimi.
func assertionValueText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return compactJSON(value)
	}
}

func compactJSON(value any) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return fmt.Sprint(value)
	}
	return strings.TrimSuffix(buffer.String(), "\n")
}

// describeAssertionValue başarısızlık satırı için kısa bir gösterim üretir.
func describeAssertionValue(value any) string {
	text := compactJSON(value)
	if typed, ok := value.(string); ok {
		text = strconv.Quote(typed)
	}
	const limit = 120
	if len(text) > limit {
		text = text[:limit] + "…"
	}
	return text
}
