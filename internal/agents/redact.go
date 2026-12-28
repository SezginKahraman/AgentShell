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
	jsonSecretPattern = regexp.MustCompile(`(?i)("[^"]*(?:token|key|secret|password|pass|pwd|cred|auth|cookie)[^"]*"\s*:\s*)"[^"]*"`)
	userPassPattern   = regexp.MustCompile(`(\s)(-u|--user)(\s+|=)[^\s:]*:\S*`)
	spacedPassClient  = regexp.MustCompile(`\b(?:sshpass|mongo|mongosh)\b`)
	spacedPassFlag    = regexp.MustCompile(`(^|\s)-p\s+\S+`)
	mysqlClient       = regexp.MustCompile(`\b(?:mysql|mysqldump|mariadb|mysqladmin)\b`)
	mysqlPassPattern  = regexp.MustCompile(`(^|\s)-p\S+`)
	secretEnvPattern  = regexp.MustCompile(`(?i)\b([A-Za-z0-9_]*(?:TOKEN|KEY|SECRET|PASSWORD|PASS|PWD|CRED|AUTH|COOKIE)[A-Za-z0-9_]*)=("[^"]*"|'[^']*'|\S+)`)
	// plainNamePattern yol, dal ya da dosya adı gibi okunan dizidir: ayraçlı parçaların her biri harflerle başlar, rakam varsa sondadır (hotel-HOT-42698/config/v2).
	plainNamePattern = regexp.MustCompile(`^[/_-]*(?:[A-Za-z]+[0-9]{0,6}|[0-9]{1,8})(?:[/_-]+(?:[A-Za-z]+[0-9]{0,6}|[0-9]{1,8}))+[/_-]*$`)
	// issueKeyPattern "key" adlı bir alanda duran Jira anahtarıdır; adı parola ya da belirteç diyen alanda (passwordNamePattern) istisna yoktur.
	// variableValuePattern bütünüyle bir değişkene ya da komuta başvurudur; varsayılan değer ya da ek metin taşıyan maskelenir.
	issueKeyPattern      = regexp.MustCompile(`^"?[A-Z][A-Z0-9]{1,9}-[0-9]{1,7}"?$`)
	variableValuePattern = regexp.MustCompile(`^"?\$(?:\{[A-Za-z_][A-Za-z0-9_]*\}"?|[A-Za-z_][A-Za-z0-9_]*"?|\([A-Za-z0-9_.-]+)$`)
	passwordNamePattern  = regexp.MustCompile(`(?i)pass|pwd|secret|token|cred|auth|cookie`)
	longBase64Pattern    = regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}={0,2}`)
	// webAddressPattern adresin sorgudan önceki kısmıdır; sorgu ve # sonrası düz metin gibi taranır.
	webAddressPattern = regexp.MustCompile(`https?://[^\s"'<>?#]+`)
	// addressSecretPattern adresin tek bir parçasındaki anahtardır: webhook adreslerinin sırrı 24 karakterdir.
	addressSecretPattern = regexp.MustCompile(`[A-Za-z0-9+_-]{40,}={0,2}|[A-Za-z0-9]{20,}`)
)

// RedactText metinden gizli değerleri temizler, uzunluğa dokunmaz: kütüphanedeki secret değerleri, Authorization
// başlığı, Bearer belirteci, -p<parola>, --password, adında TOKEN/KEY/SECRET/PASSWORD geçen
// değişken atamaları, URL içindeki kullanıcı:parola bilgisi, JSON'daki gizli alanlar ve 40+ karakterlik
// base64 benzeri diziler "***" olur. http(s) adresinin yolunda her parçaya ayrı bakılır, sıradan bağlantı bozulmaz.
// "-u kullanıcı:parola" (curl) ve sshpass/mongo/mongosh için "-p <parola>" da maskelenir.
// "-p<parola>" yalnız komutta bir mysql istemcisi (mysql, mysqldump, mariadb, mysqladmin) geçiyorsa
// ve onun ardındaki kısımda maskelenir; "go test -parallel" ya da "docker run -p8080:80" bozulmaz.
func RedactText(text string, secretValues []string) string {
	for _, secret := range secretValues {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	text = urlUserinfo.ReplaceAllString(text, "${1}***@")
	text = jsonSecretPattern.ReplaceAllStringFunc(text, func(match string) string {
		name := jsonSecretPattern.FindStringSubmatch(match)[1]
		if isIssueKey(name, match[len(name):]) {
			return match
		}
		return name + `"***"`
	})
	text = authHeaderPattern.ReplaceAllString(text, "Authorization: ***")
	text = bearerPattern.ReplaceAllString(text, "Bearer ***")
	text = passwordPattern.ReplaceAllString(text, "--password ***")
	text = userPassPattern.ReplaceAllStringFunc(text, func(match string) string {
		if strings.Contains(match, "://") {
			return match // adres kullanıcı bilgisi urlUserinfo ile zaten maskelendi
		}
		return userPassPattern.ReplaceAllString(match, "${1}${2}${3}***")
	})
	if loc := spacedPassClient.FindStringIndex(text); loc != nil {
		text = text[:loc[0]] + spacedPassFlag.ReplaceAllString(text[loc[0]:], "${1}-p ***")
	}
	if loc := mysqlClient.FindStringIndex(text); loc != nil {
		text = text[:loc[0]] + mysqlPassPattern.ReplaceAllString(text[loc[0]:], "${1}-p***")
	}
	text = secretEnvPattern.ReplaceAllStringFunc(text, func(match string) string {
		name, value, _ := strings.Cut(match, "=")
		if isIssueKey(name, value) || variableValuePattern.MatchString(value) {
			return match
		}
		return name + "=***"
	})
	// Bütün olarak bakılınca sıradan bir MR adresi de anahtara benzer: adresin yolu "/" ile bölünüp parça parça taranır.
	var out strings.Builder
	end := 0
	for _, loc := range webAddressPattern.FindAllStringIndex(text, -1) {
		out.WriteString(longBase64Pattern.ReplaceAllStringFunc(text[end:loc[0]], maskMixedRun))
		out.WriteString(addressSecretPattern.ReplaceAllStringFunc(text[loc[0]:loc[1]], maskMixedRun))
		end = loc[1]
	}
	out.WriteString(longBase64Pattern.ReplaceAllStringFunc(text[end:], maskMixedRun))
	return out.String()
}

// isIssueKey gizli adlı alandaki değerin yalnız bir Jira anahtarı olduğunu söyler.
func isIssueKey(name, value string) bool {
	return issueKeyPattern.MatchString(value) && !passwordNamePattern.MatchString(name)
}

// maskMixedRun büyük harf, küçük harf ve rakamı birlikte taşıyan diziyi maskeler; yollar, adlar ve düz kelimeler kalır.
func maskMixedRun(run string) string {
	if strings.ContainsAny(run, "0123456789") && strings.ToLower(run) != run && strings.ToUpper(run) != run && !plainNamePattern.MatchString(run) {
		return "***"
	}
	return run
}

// RedactSummary özet satırını RedactText ile temizler ve 300 karakterle sınırlar.
func RedactSummary(text string, secretValues []string) string {
	text = RedactText(text, secretValues)
	if runes := []rune(text); len(runes) > maxSummaryRunes {
		text = string(runes[:maxSummaryRunes-1]) + "…"
	}
	return text
}
