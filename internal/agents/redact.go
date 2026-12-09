package agents

import (
	"regexp"
	"strings"
)

// maxSummaryRunes özetin en çok kaç karakter olabileceğidir (sonundaki "…" dahil).
const maxSummaryRunes = 300

var (
	authHeaderPattern = regexp.MustCompile(`(?i)authorization:\s*[^"'\n]*`)
	bearerPattern     = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`)
	passwordPattern   = regexp.MustCompile(`(?i)--password(?:=|\s+)(?:"[^"]*"|'[^']*'|\S+)`)
	urlUserinfo       = regexp.MustCompile(`(://)[^/\s@"']*@`)
	jsonSecretPattern = regexp.MustCompile(`(?i)("[^"]*(?:token|key|secret|password)[^"]*"\s*:\s*)"[^"]*"`)
	mysqlClient       = regexp.MustCompile(`\b(?:mysql|mysqldump|mariadb|mysqladmin)\b`)
	mysqlPassPattern  = regexp.MustCompile(`(^|\s)-p\S+`)
	secretEnvPattern  = regexp.MustCompile(`(?i)\b([A-Za-z0-9_]*(?:TOKEN|KEY|SECRET|PASSWORD)[A-Za-z0-9_]*)=("[^"]*"|'[^']*'|\S+)`)
	longBase64Pattern = regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}={0,2}`)
)

// RedactSummary özet satırından gizli değerleri temizler: kütüphanedeki secret değerleri, Authorization
// başlığı, Bearer belirteci, -p<parola>, --password, adında TOKEN/KEY/SECRET/PASSWORD geçen
// değişken atamaları, URL içindeki kullanıcı:parola bilgisi, JSON'daki gizli alanlar ve 40+ karakterlik
// base64 benzeri diziler "***" olur. Sonuç 300 karakterle sınırlanır.
// "-p<parola>" yalnız komutta bir mysql istemcisi (mysql, mysqldump, mariadb, mysqladmin) geçiyorsa
// ve onun ardındaki kısımda maskelenir; "go test -parallel" ya da "docker run -p8080:80" bozulmaz.
func RedactSummary(text string, secretValues []string) string {
	for _, secret := range secretValues {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	text = urlUserinfo.ReplaceAllString(text, "${1}***@")
	text = jsonSecretPattern.ReplaceAllString(text, `${1}"***"`)
	text = authHeaderPattern.ReplaceAllString(text, "Authorization: ***")
	text = bearerPattern.ReplaceAllString(text, "Bearer ***")
	text = passwordPattern.ReplaceAllString(text, "--password ***")
	if loc := mysqlClient.FindStringIndex(text); loc != nil {
		text = text[:loc[0]] + mysqlPassPattern.ReplaceAllString(text[loc[0]:], "${1}-p***")
	}
	text = secretEnvPattern.ReplaceAllString(text, "${1}=***")
	text = longBase64Pattern.ReplaceAllStringFunc(text, func(run string) string {
		// Yol ve düz kelime dizilerini korumak için harf ve rakam karışımı aranır.
		if strings.ContainsAny(run, "0123456789") && strings.ToLower(run) != run && strings.ToUpper(run) != run {
			return "***"
		}
		return run
	})
	if runes := []rune(text); len(runes) > maxSummaryRunes {
		text = string(runes[:maxSummaryRunes-1]) + "…"
	}
	return text
}
