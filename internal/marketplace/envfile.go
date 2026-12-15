package marketplace

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// MaskedValue gizli değerlerin yerine yazılan işarettir.
const MaskedValue = "•••"

// quoteEnv bir değeri compose .env biçiminde yazar: tek tırnaklı değer harfiyen okunur (yorum, $ ve ters bölü yorumlanmaz); değer tek tırnak ya da satır sonu içeriyorsa çift tırnakla yazılır
// ve ters bölü, çift tırnak, $ ile satır sonları (\n, \r) kaçışlanır. NUL kabul edilmez.
func quoteEnv(value string) (string, error) {
	if strings.Contains(value, "\x00") {
		return "", fmt.Errorf("değer NUL içeremez")
	}
	if !strings.ContainsAny(value, "'\n\r") {
		return "'" + value + "'", nil
	}
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`, "\r", `\r`)
	return `"` + replacer.Replace(value) + `"`, nil
}

// FormatEnvFile compose'un otomatik okuduğu .env içeriğini üretir (anahtarlar sıralı). Gizli değerler komut satırına değil bu dosyaya gider; dosya 0600 yazılır.
func FormatEnvFile(vars map[string]string) (string, error) {
	keys := make([]string, 0, len(vars))
	for key := range vars {
		if !envNamePattern.MatchString(key) {
			return "", fmt.Errorf("geçersiz değişken adı %q", key)
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# AgentShell pazar yeri örneği: elle düzenleme, kaldırınca silinir.\n")
	for _, key := range keys {
		quoted, err := quoteEnv(vars[key])
		if err != nil {
			return "", fmt.Errorf("%s: %w", key, err)
		}
		fmt.Fprintf(&b, "%s=%s\n", key, quoted)
	}
	return b.String(), nil
}

// ParseEnvFile FormatEnvFile'ın yazdığı biçimi okur (yorum ve boş satırlar atlanır).
func ParseEnvFile(text string) (map[string]string, error) {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok || !envNamePattern.MatchString(key) {
			return nil, fmt.Errorf("geçersiz satır: %q", line)
		}
		switch {
		case strings.HasPrefix(raw, "'") && strings.HasSuffix(raw, "'") && len(raw) >= 2:
			out[key] = raw[1 : len(raw)-1]
		case strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`) && len(raw) >= 2:
			out[key] = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`, `\n`, "\n", `\r`, "\r").Replace(raw[1 : len(raw)-1])
		default:
			return nil, fmt.Errorf("geçersiz değer: %q", line)
		}
	}
	return out, nil
}
