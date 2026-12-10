package marketplace

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
)

//go:embed schema.json
var schemaJSON []byte

// SchemaJSON gömülü JSON Schema'yı döner (GET /api/marketplace/schema bunu sunar).
func SchemaJSON() []byte { return append([]byte(nil), schemaJSON...) }

// Şema yorumlayıcısı: schema.json'daki kuralları Türkçe, alan yollu iletilerle uygular; yayınlanan şema ile uygulanan kural böylece aynıdır.
// Desteklenen anahtar sözcükler: $ref (#/$defs/...), type, const, enum, pattern, minLength, maxLength, minimum, maximum, minItems, maxItems, properties, required,
// additionalProperties (false ya da şema), items ve x-discriminator (type alanına göre varyant seçer). Açıklama anahtarları (x-message, x-ad, description) iletiyi biçimler.

var (
	schemaOnce sync.Once
	schemaRoot map[string]any
	schemaErr  error
	patterns   sync.Map
)

func loadSchema() (map[string]any, error) {
	schemaOnce.Do(func() { schemaErr = json.Unmarshal(schemaJSON, &schemaRoot) })
	return schemaRoot, schemaErr
}

func pattern(source string) *regexp.Regexp {
	if cached, ok := patterns.Load(source); ok {
		return cached.(*regexp.Regexp)
	}
	compiled := regexp.MustCompile(source)
	patterns.Store(source, compiled)
	return compiled
}

type checker struct {
	root     map[string]any
	problems []Problem
}

func (c *checker) fail(path, format string, args ...any) {
	c.problems = append(c.problems, Problem{Path: path, Message: fmt.Sprintf(format, args...)})
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// kindOf bir değerin JSON türünü ve Türkçe adını döner.
func kindOf(v any) (string, string) {
	switch value := v.(type) {
	case nil:
		return "null", "boş"
	case bool:
		return "boolean", "doğru/yanlış"
	case string:
		return "string", "metin"
	case int, int64, uint64:
		return "integer", "tam sayı"
	case float64:
		if value == math.Trunc(value) {
			return "integer", "tam sayı"
		}
		return "number", "sayı"
	case []any:
		return "array", "liste"
	case map[string]any:
		return "object", "nesne"
	}
	return "unknown", fmt.Sprintf("%T", v)
}

var typeNames = map[string]string{"string": "metin", "integer": "tam sayı", "number": "sayı", "boolean": "doğru/yanlış", "array": "liste", "object": "nesne"}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func (c *checker) resolve(node map[string]any) map[string]any {
	for {
		ref, ok := node["$ref"].(string)
		if !ok {
			return node
		}
		name := strings.TrimPrefix(ref, "#/$defs/")
		defs, _ := c.root["$defs"].(map[string]any)
		target, _ := defs[name].(map[string]any)
		if target == nil {
			return node
		}
		node = target
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (c *checker) check(node map[string]any, v any, path string) {
	node = c.resolve(node)
	if disc, ok := node["x-discriminator"].(map[string]any); ok {
		if !c.discriminate(disc, v, path) {
			return
		}
		return
	}
	if want, ok := node["type"].(string); ok {
		got, name := kindOf(v)
		match := got == want || (want == "number" && got == "integer")
		if !match {
			c.fail(path, "%s olmalı (şu an: %s)", typeNames[want], name)
			return
		}
	}
	if constant, ok := node["const"]; ok && v != constant {
		label, _ := node["x-ad"].(string)
		if label == "" {
			label = "değer"
		}
		c.fail(path, "%s %q olmalı (şu an: %v)", label, constant, v)
		return
	}
	if values, ok := node["enum"].([]any); ok {
		found := false
		names := make([]string, 0, len(values))
		for _, option := range values {
			names = append(names, fmt.Sprint(option))
			if option == v {
				found = true
			}
		}
		if !found {
			label, _ := node["x-ad"].(string)
			if label == "" {
				label = "değer"
			}
			c.fail(path, "bilinmeyen %s %q (%s)", label, fmt.Sprint(v), strings.Join(names, ", "))
			return
		}
	}
	switch value := v.(type) {
	case string:
		c.checkString(node, value, path)
	case []any:
		c.checkArray(node, value, path)
	case map[string]any:
		c.checkObject(node, value, path)
	default:
		if n, ok := asFloat(v); ok {
			if min, ok := asFloat(node["minimum"]); ok && n < min {
				c.fail(path, "en az %v olmalı (şu an: %v)", min, n)
			}
			if max, ok := asFloat(node["maximum"]); ok && n > max {
				c.fail(path, "en çok %v olmalı (şu an: %v)", max, n)
			}
		}
	}
}

// discriminate x-discriminator'lu bir düğümde varyantı type alanından seçer ve değeri onunla denetler.
func (c *checker) discriminate(disc map[string]any, v any, path string) bool {
	object, ok := v.(map[string]any)
	if !ok {
		_, name := kindOf(v)
		c.fail(path, "nesne olmalı (şu an: %s)", name)
		return false
	}
	property, _ := disc["property"].(string)
	variants, _ := disc["variants"].(map[string]any)
	raw, present := object[property]
	if !present {
		c.fail(join(path, property), "zorunlu alan eksik (%s)", strings.Join(sortedKeys(variants), ", "))
		return false
	}
	name, isString := raw.(string)
	variant, known := variants[name].(map[string]any)
	if !isString || !known {
		c.fail(join(path, property), "bilinmeyen tür %q (%s); bu AgentShell sürümü yalnız bu yetenek türlerini tanır", fmt.Sprint(raw), strings.Join(sortedKeys(variants), ", "))
		return false
	}
	c.check(variant, v, path)
	return true
}

func (c *checker) checkString(node map[string]any, value, path string) {
	length := len([]rune(value))
	if min, ok := asFloat(node["minLength"]); ok && float64(length) < min {
		c.fail(path, "boş olamaz")
		return
	}
	if max, ok := asFloat(node["maxLength"]); ok && float64(length) > max {
		c.fail(path, "en çok %v karakter olabilir (şu an: %d)", max, length)
		return
	}
	if source, ok := node["pattern"].(string); ok && !pattern(source).MatchString(value) {
		if message, ok := node["x-message"].(string); ok {
			c.fail(path, "geçersiz değer %q: %s", value, message)
		} else {
			c.fail(path, "geçersiz değer %q", value)
		}
	}
}

func (c *checker) checkArray(node map[string]any, value []any, path string) {
	if min, ok := asFloat(node["minItems"]); ok && float64(len(value)) < min {
		c.fail(path, "en az %v öğe gerekli", min)
	}
	if max, ok := asFloat(node["maxItems"]); ok && float64(len(value)) > max {
		c.fail(path, "en çok %v öğe olabilir (şu an: %d)", max, len(value))
	}
	if items, ok := node["items"].(map[string]any); ok {
		for i, item := range value {
			c.check(items, item, fmt.Sprintf("%s[%d]", path, i))
		}
	}
}

func (c *checker) checkObject(node map[string]any, value map[string]any, path string) {
	properties, _ := node["properties"].(map[string]any)
	if required, ok := node["required"].([]any); ok {
		for _, name := range required {
			key := fmt.Sprint(name)
			if _, present := value[key]; !present {
				c.fail(join(path, key), "zorunlu alan eksik")
			}
		}
	}
	for _, key := range sortedKeys(value) {
		sub, known := properties[key].(map[string]any)
		switch {
		case known:
			c.check(sub, value[key], join(path, key))
		case node["additionalProperties"] == false:
			c.fail(join(path, key), "bilinmeyen alan (izinli: %s)", strings.Join(sortedKeys(properties), ", "))
		default:
			if extra, ok := node["additionalProperties"].(map[string]any); ok {
				c.check(extra, value[key], join(path, key))
			}
		}
	}
}

// validateSchema genel bir değeri gömülü şemaya göre denetler ve sorunları alan yoluyla döner.
func validateSchema(doc any) []Problem {
	root, err := loadSchema()
	if err != nil {
		return []Problem{{Message: "gömülü şema okunamadı: " + err.Error()}}
	}
	c := &checker{root: root}
	c.check(root, doc, "")
	return c.problems
}
