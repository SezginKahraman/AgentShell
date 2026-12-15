package domain

import (
	"strings"
	"unicode"
)

// Hassas alan adı kuralı: anahtar önce belirteçlere bölünür (`_`, `-`, `.`, boşluk ve camelCase sınırlarında; APIKey -> api, key; XAPIKey -> x, api, key) ve her belirteç küçük harfe çevrilir.
// Son belirteçten önce sondaki rakamlar (token2, secret_1) ve tek bir çoğul `s` atılır (secrets, apiKeys). Anahtar şu durumlarda hassastır:
//   - SON belirteç token, password, passwd, pwd, pass, secret, authorization, auth, bearer, credential, cookie, jwt ya da apikey ise;
//   - SON İKİ belirteç api key, private key, secret key, access key, signing key, encryption key ya da client secret ise;
//   - son belirteç value, string, text, data, header ya da hash ise ve ondan ÖNCEKİ belirteçler yukarıdaki iki kuraldan birine uyuyorsa (token_value, passwordHash, authorizationHeader; sarmalayıcı sözcükler art arda olabilir: token_value_hash);
//   - ayırıcılar atılıp küçük harfe çevrilmiş bitişik ad token, secret, password, apikey, pass, pwd, jwt ya da bearer ile bitiyorsa (accesstoken, clientsecret, userpass, dbpwd, accessjwt, authbearer).
//
// Tüm ad izin listesindeyse (maxtokens, tokencount, secretname) kural hiç çalışmaz. Böylece issue_key, project_key, max_tokens, secret_name, session_id, cookie_policy okunur kalır;
// accessToken, clientSecret, authToken, privateKey, x-api-key, refresh_token, API_KEY gizlenir.
var (
	sensitiveLast = map[string]bool{
		"token": true, "password": true, "passwd": true, "pwd": true, "pass": true, "secret": true, "authorization": true, "auth": true, "bearer": true,
		"credential": true, "credentials": true, "cookie": true, "jwt": true, "apikey": true,
	}
	sensitivePair = map[string]bool{"api key": true, "private key": true, "secret key": true, "access key": true, "signing key": true, "encryption key": true, "client secret": true}
	// sensitiveWrapper hassas bir sözcüğün değerini ya da biçimini anlatan son belirteçlerdir.
	sensitiveWrapper = map[string]bool{"value": true, "string": true, "text": true, "data": true, "header": true, "hash": true}
	// sensitiveGlued bitişik yazılmış adların hassas sayıldığı son ekleridir.
	sensitiveGlued = []string{"token", "secret", "password", "apikey", "pass", "pwd", "jwt", "bearer"}
	// readableKeys hassas sözcükle bitse de sayaç/ad olan, bu yüzden okunur kalan adlardır (ayırıcısız, küçük harf).
	readableKeys = map[string]bool{
		"maxtokens": true, "maxoutputtokens": true, "inputtokens": true, "outputtokens": true, "totaltokens": true, "prompttokens": true, "completiontokens": true,
		"tokencount": true, "tokenlimit": true, "secretname": true,
		// "pass" ile biten sıradan sözcükler (bitişik "pass" kuralı userpass'i yakalar, bunları değil).
		"compass": true, "bypass": true, "trespass": true, "surpass": true, "overpass": true, "underpass": true, "encompass": true,
	}
)

// KeyTokens bir alan adını küçük harfli belirteçlere böler (hassas ad kuralının ilk adımı).
func KeyTokens(key string) []string {
	var tokens []string
	var current []rune
	flush := func() {
		if len(current) > 0 {
			tokens = append(tokens, string(current))
			current = nil
		}
	}
	runes := []rune(key)
	for i, r := range runes {
		if r == '_' || r == '-' || r == '.' || unicode.IsSpace(r) {
			flush()
			continue
		}
		if unicode.IsUpper(r) && len(current) > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		current = append(current, unicode.ToLower(r))
	}
	flush()
	return splitAcronymBeforeKey(tokens)
}

// splitAcronymBeforeKey büyük harf dizisinin sonundaki `api` ile başındaki harfleri ayırır: XAPIKey -> xapi, key -> x, api, key. Yalnız `key` belirteci izlediğinde bölünür.
func splitAcronymBeforeKey(tokens []string) []string {
	out := make([]string, 0, len(tokens)+1)
	for i, token := range tokens {
		if len(token) > 3 && strings.HasSuffix(token, "api") && i+1 < len(tokens) && tokens[i+1] == "key" {
			out = append(out, token[:len(token)-3], "api")
			continue
		}
		out = append(out, token)
	}
	return out
}

// trimDigits sondaki rakamları atar (token2 -> token).
func trimDigits(token string) string {
	return strings.TrimRight(token, "0123456789")
}

// lastForms bir belirtecin eşleşmeye giren biçimleridir: olduğu gibi, rakamsız ve çoğul eki atılmış.
func lastForms(token string) []string {
	base := trimDigits(token)
	forms := []string{token, base}
	if strings.HasSuffix(base, "s") {
		forms = append(forms, strings.TrimSuffix(base, "s"))
	}
	return forms
}

// sensitiveTokens belirteç listesinin sonundaki sözcük ya da çift hassas mı diye bakar.
func sensitiveTokens(tokens []string) bool {
	for len(tokens) > 0 && trimDigits(tokens[len(tokens)-1]) == "" {
		tokens = tokens[:len(tokens)-1]
	}
	if len(tokens) == 0 {
		return false
	}
	for _, last := range lastForms(tokens[len(tokens)-1]) {
		if sensitiveLast[last] {
			return true
		}
		if len(tokens) >= 2 && sensitivePair[tokens[len(tokens)-2]+" "+last] {
			return true
		}
	}
	return false
}

// SensitiveKey bir alan adının hassas (gizli değer taşıyan) olup olmadığını söyler; kural yukarıda anlatılır.
func SensitiveKey(key string) bool {
	tokens := KeyTokens(key)
	if len(tokens) == 0 {
		return false
	}
	glued := strings.Join(tokens, "")
	if readableKeys[glued] {
		return false
	}
	if sensitiveTokens(tokens) {
		return true
	}
	// token_value, passwordHash, token_value_hash: sondaki sarmalayıcı sözcükler tek tek atılıp kalan yeniden denenir.
	trimmed := tokens
	for len(trimmed) > 0 && trimDigits(trimmed[len(trimmed)-1]) == "" {
		trimmed = trimmed[:len(trimmed)-1]
	}
	for len(trimmed) >= 2 && sensitiveWrapper[trimmed[len(trimmed)-1]] {
		trimmed = trimmed[:len(trimmed)-1]
		if sensitiveTokens(trimmed) {
			return true
		}
	}
	// Bitişik küçük harfli adlar: accesstoken, clientsecret.
	glued = trimDigits(glued)
	for _, form := range []string{glued, strings.TrimSuffix(glued, "s")} {
		for _, suffix := range sensitiveGlued {
			if strings.HasSuffix(form, suffix) {
				return true
			}
		}
	}
	return false
}
