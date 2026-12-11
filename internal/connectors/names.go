// Package connectors MCP bağlayıcılarını (stdio süreçleri ve http istemcileri) daemon tarafında çalıştırır: bağlanma, araç önbelleği, yeniden başlatma politikası ve araç çağrısı.
// Köprü (agentshell mcp) bağlayıcı çalıştırmaz; bu paket tek sahiptir ve bağlayıcı örnek başına tek süreç ya da istemcidir, bütün ajanlar paylaşır.
package connectors

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// MaxNameLen ajanlara gösterilen araç adının en çok uzunluğudur (^[a-zA-Z0-9_-]{1,64}$).
const MaxNameLen = 64

var invalidNameChars = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// ValidName gösterilen araç adının kuralına uyup uymadığını söyler.
func ValidName(name string) bool {
	return len(name) >= 1 && len(name) <= MaxNameLen && !invalidNameChars.MatchString(name)
}

// hash4 bir metnin sha256 özetinin ilk 4 onaltılık hanesidir (kısaltılan ve çakışan adları ayırmak için).
func hash4(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:4]
}

// AssignAlias bağlayıcının takma adını seçer: yetenek kimliği; başka bir bağlayıcı aynısını kullanıyorsa "_" ve örnek kısa kimliğinin ilk 4 karakteri eklenir. O da doluysa
// kısa kimliğin daha çok karakteri, en son sayı eklenir.
func AssignAlias(capabilityID, shortID string, taken func(string) bool) string {
	alias := capabilityID
	if !taken(alias) {
		return alias
	}
	for n := 4; n <= len(shortID); n++ {
		candidate := capabilityID + "_" + shortID[:n]
		if !taken(candidate) {
			return candidate
		}
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s_%s_%d", capabilityID, shortID, i)
		if !taken(candidate) {
			return candidate
		}
	}
}

// ExposedName bir aracın ajanlara gösterilen adıdır: <takma ad>__<araç>. Geçersiz karakterler "_" olur. Toplam 64'ü aşarsa araç kısmı kısaltılıp "_" ve tam adın 4 haneli özeti
// eklenir. used doluysa ve ad başka bir araca aitse özet eklenerek ayrıştırılır (haritadan gerçek adı geri bulmak için çağıran adı gerçek araçla eşler).
func ExposedName(alias, tool string, used func(string) bool) string {
	safe := invalidNameChars.ReplaceAllString(tool, "_")
	full := alias + "__" + safe
	if len(full) <= MaxNameLen && (used == nil || !used(full)) {
		return full
	}
	suffix := "_" + hash4(alias+"__"+tool)
	keep := MaxNameLen - len(alias+"__") - len(suffix)
	if keep < 0 {
		keep = 0
	}
	if keep > len(safe) {
		keep = len(safe)
	}
	name := alias + "__" + safe[:keep] + suffix
	if len(name) > MaxNameLen { // takma ad tek başına çok uzunsa son çare
		name = name[:MaxNameLen-len(suffix)] + suffix
	}
	return name
}

// allowed bir araç adının izin listesine (glob) uyup uymadığını söyler; liste boşsa hepsi serbesttir.
func allowed(globs []string, tool string) bool {
	if len(globs) == 0 {
		return true
	}
	for _, glob := range globs {
		if ok, err := path.Match(glob, tool); err == nil && ok {
			return true
		}
	}
	return false
}

// matchesAny bir adın liste girdilerinden biriyle (tam ad ya da glob) eşleşip eşleşmediğini söyler.
func matchesAny(list []string, tool string) bool {
	for _, item := range list {
		if item == tool {
			return true
		}
		if ok, err := path.Match(item, tool); err == nil && ok {
			return true
		}
	}
	return false
}

// ResolveStored saklanan şablon metnindeki gizli başvuruları değerleriyle doldurur. Saklanan biçim: "$$" gerçek bir "$" işaretidir, "${AD}" parametre başvurusudur (değer yoksa hata).
// Değerler hiçbir kayda yazılmaz; her bağlantıda örneğin .env dosyasından okunur.
func ResolveStored(text string, values map[string]string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c != '$' {
			b.WriteByte(c)
			continue
		}
		if i+1 < len(text) && text[i+1] == '$' {
			b.WriteByte('$')
			i++
			continue
		}
		if i+1 < len(text) && text[i+1] == '{' {
			if end := strings.IndexByte(text[i:], '}'); end > 0 {
				name := text[i+2 : i+end]
				value, ok := values[name]
				if !ok {
					return "", fmt.Errorf("parametre değeri yok: %s", name)
				}
				b.WriteString(value)
				i += end
				continue
			}
		}
		return "", fmt.Errorf("saklanan şablon bozuk")
	}
	return b.String(), nil
}

// ResolveStoredAny bir JSON değerindeki (harita, dizi) bütün metinleri ResolveStored ile çözer.
func ResolveStoredAny(value any, values map[string]string) (any, error) {
	switch v := value.(type) {
	case string:
		return ResolveStored(v, values)
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			resolved, err := ResolveStoredAny(item, values)
			if err != nil {
				return nil, err
			}
			out[key] = resolved
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			resolved, err := ResolveStoredAny(item, values)
			if err != nil {
				return nil, err
			}
			out[i] = resolved
		}
		return out, nil
	}
	return value, nil
}
