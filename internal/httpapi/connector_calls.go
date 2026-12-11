package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/agentshell/agentshell/internal/connectors"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
)

// Bağlayıcı çağrı olayları, argüman maskeleme ve yazma onayı (M2.3). Her çağrı (connector_call, doğrudan araçlar ve manifest denetimleri) bağlayıcı yöneticisinin tek çağrı yolundan geçer:
// yazma onayı Manager.SetHook'ta (çağrıdan önce bekler), kayıt ve olay Manager.SetObserver'da (çağrıdan sonra) çalışır.

const (
	summaryStringLimit = 200
	summaryDepthLimit  = 6
	summaryByteLimit   = 2 << 10
	// hiddenValue hassas bir anahtarın değerinin yerine yazılır (neden de görünür).
	hiddenValue = "••• (hassas alan)"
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

// keyTokens bir alan adını küçük harfli belirteçlere böler.
func keyTokens(key string) []string {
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

func sensitiveKey(key string) bool {
	tokens := keyTokens(key)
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

// secretForms bir örneğin gizli değerlerinin (en az 4 bayt) maskelenecek biçimleridir: ham, base64 (std ve url, dolgulu ve dolgusuz) ve hex (küçük ve büyük harf). URL/JSON/HTML kodlu
// biçimleri runtime.MaskSecrets zaten üretir. 4 bayttan kısa gizli değerler maskelenmez (süreç çıktısı maskesiyle aynı taban).
func secretForms(secrets []string) []string {
	var out []string
	for _, secret := range secrets {
		if len(secret) < 4 {
			continue
		}
		raw := []byte(secret)
		out = append(out, secret,
			base64.StdEncoding.EncodeToString(raw), base64.URLEncoding.EncodeToString(raw), base64.RawStdEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw),
			hex.EncodeToString(raw), strings.ToUpper(hex.EncodeToString(raw)))
	}
	return out
}

// summaryCounters özet üretirken gizlenen alan ve kısaltılan metin sayısını sayar.
type summaryCounters struct{ hidden, truncated int }

// scrubSummary argümanların GÖSTERİLEN/SAKLANAN özetini üretir (bağlayıcıya giden gerçek argümanlar değişmez): örneğin gizli değerini (kodlu biçimleri dahil; harita anahtarları dahil) içeren her
// değer ve hassas anahtar adlı her değer "••• (hassas alan)"/"•••" olur; her metin 200 karaktere, iç içelik 6'ya, bütün özet 2 KiB JSON'a kısaltılır. Özet ayrıca gerçek argüman boyutunu
// (arg_bytes), gizlenen alan sayısını (hidden_fields) ve kısaltılan metin sayısını (truncated_strings) taşır: kayıp görünür.
func scrubSummary(args map[string]any, secrets []string, argBytes int) string {
	if len(args) == 0 {
		return ""
	}
	forms := secretForms(secrets)
	counters := &summaryCounters{}
	scrubbed := scrubValue(args, 0, forms, counters)
	doc := map[string]any{"args": scrubbed, "arg_bytes": argBytes, "hidden_fields": counters.hidden, "truncated_strings": counters.truncated}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return `{"truncated":true}`
	}
	if len(encoded) <= summaryByteLimit {
		return string(encoded)
	}
	inner, _ := json.Marshal(scrubbed)
	if len(inner) > 1500 {
		inner = inner[:1500]
	}
	preview := strings.ToValidUTF8(string(inner), "")
	doc = map[string]any{"truncated": true, "preview": preview, "arg_bytes": argBytes, "hidden_fields": counters.hidden, "truncated_strings": counters.truncated}
	wrapped, _ := json.Marshal(doc)
	return string(wrapped)
}

func scrubValue(value any, depth int, forms []string, counters *summaryCounters) any {
	if depth >= summaryDepthLimit {
		switch value.(type) {
		case map[string]any, []any:
			counters.truncated++
			return "[derinlik sınırı]"
		}
	}
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			shown := runtimepkg.MaskSecrets(key, forms) // örnek gizlisi bir anahtar olarak verilmiş olabilir
			if shown != key {
				counters.hidden++
			}
			if sensitiveKey(key) {
				counters.hidden++
				out[shown] = hiddenValue
				continue
			}
			out[shown] = scrubValue(item, depth+1, forms, counters)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = scrubValue(item, depth+1, forms, counters)
		}
		return out
	case string:
		text := runtimepkg.MaskSecrets(v, forms)
		if text != v {
			counters.hidden++
		}
		if runes := []rune(text); len(runes) > summaryStringLimit {
			text = string(runes[:summaryStringLimit]) + "…(kesildi)"
			counters.truncated++
		}
		return text
	case json.Number, float64, int, int64, bool, nil:
		// Sayı gizli değere eşitse (ör. sayısal PIN) o da maskelenir.
		text := numberText(v)
		for _, secret := range forms {
			if len(secret) >= 4 && text == secret {
				counters.hidden++
				return "•••"
			}
		}
		return v
	}
	return value
}

// numberText bir sayıyı üstel gösterim olmadan metne çevirir (12345678.0 -> "12345678"): sayısal gizlilerle eşleştirmek için.
func numberText(value any) string {
	if f, ok := value.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(value)
}

// maskFull gerçek argümanların TAM görünümünü üretir (yalnız panelin tek-onay ucu için): yalnız örnek gizlileri (anahtarlar ve değerler, kodlu biçimler dahil) maskelenir; anahtar adı kuralı,
// kısaltma ve derinlik sınırı YOKTUR.
func maskFull(value any, forms []string) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[runtimepkg.MaskSecrets(key, forms)] = maskFull(item, forms)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = maskFull(item, forms)
		}
		return out
	case string:
		return runtimepkg.MaskSecrets(v, forms)
	case json.Number, float64, int, int64:
		// Gizli bir sayısal değer (ör. PIN) tam görünümde de maskelenir (özetle aynı kural).
		text := numberText(v)
		for _, secret := range forms {
			if len(secret) >= 4 && text == secret {
				return "•••"
			}
		}
		return v
	}
	return value
}

// instanceSecrets maskelenecek gizli değerlerdir: kurulum hizmetinin ÖNBELLEKLİ kaynağı (her çağrıda .env okunmaz). Başka örneklerin gizlileri de dahildir (fazla maskelemek zararsızdır).
func (s *Server) instanceSecrets() []string {
	if s.installs == nil {
		return nil
	}
	return s.installs.SecretValues()
}

// callerOf çağrının kimden geldiğini söyler: denetimler "check", API çağrıları sunucu tarafında türetilen etiket ("panel", "ajan:<istemci>").
func callerOf(ctx context.Context, info connectors.CallInfo) string {
	if info.Source == "check" {
		return "check"
	}
	if caller := connectors.CallerFrom(ctx); caller != "" {
		return caller
	}
	return "ajan"
}

// writeApprovalEnabled bir bağlayıcının yazma onayı ayarıdır: kayıtlı ayar varsa o, yoksa bildirimde `writes` varsa açık.
func (s *Server) writeApprovalEnabled(ctx context.Context, alias string) bool {
	rec, ok := s.connectorRecord(ctx, alias)
	if !ok {
		return true // bilinmeyen kayıt: güvenli taraf
	}
	if enabled, set, err := s.store.ConnectorWriteApproval(ctx, rec.ID); err == nil && set {
		return enabled
	}
	return len(rec.Writes) > 0
}

func (s *Server) connectorRecord(ctx context.Context, alias string) (domain.Connector, bool) {
	records, err := s.store.Connectors(ctx)
	if err != nil {
		return domain.Connector{}, false
	}
	for _, rec := range records {
		if rec.Alias == alias {
			return rec, true
		}
	}
	return domain.Connector{}, false
}

// connectorHook yazma onayıdır: yazan bir araç için (ayar açıksa) bekleyen onay açar ve kullanıcı karar verene dek bekler. Manifest denetimleri ve yazmayan araçlar onay istemez. Gerçek argümanlar
// 64 KiB'ı aşarsa onay açılmadan hemen reddedilir. Onay gerçek argümanların özetine (args_digest) bağlıdır; panel tam görünümü (yalnız örnek gizlileri maskeli) tek-onay ucundan okur.
func (s *Server) connectorHook(ctx context.Context, call connectors.CallInfo) error {
	if call.Source == "check" || !call.Write || !s.writeApprovalEnabled(ctx, call.Alias) {
		return nil
	}
	canonical, err := json.Marshal(call.Full)
	if err != nil {
		return err
	}
	if len(canonical) > connectors.MaxApprovalArgBytes {
		return &connectors.ArgsTooLargeError{Bytes: len(canonical)}
	}
	sum := sha256.Sum256(canonical)
	secrets := s.instanceSecrets()
	return s.approvals.Request(ctx, connectors.ApprovalRequest{
		Alias: call.Alias, Tool: call.Exposed, Caller: callerOf(ctx, call), Bridge: connectors.BridgeFrom(ctx),
		Summary: scrubSummary(call.Full, secrets, len(canonical)), Digest: hex.EncodeToString(sum[:]), Full: maskFull(call.Full, secretForms(secrets)),
	})
}

// connectorObserver her çağrının sonunda kaydı yazar (sonuç içeriği değil, boyutu), eski satırları budar ve `connector_call` olayını yayınlar. Kayıt yazılamazsa loglanır (çağrı sonucu değişmez).
func (s *Server) connectorObserver(ctx context.Context, info connectors.CallInfo, out connectors.CallOutcome) {
	row := domain.ConnectorCall{
		Alias: info.Alias, ConnectorID: info.ConnectorID, InstanceID: info.InstanceID, Tool: info.Exposed, RealTool: info.Tool, Caller: callerOf(ctx, info), DurationMS: out.Duration.Milliseconds(),
		Status: out.Status, IsError: out.IsError, ResultBytes: out.ResultBytes, Args: scrubSummary(info.Arguments, s.instanceSecrets(), info.ArgBytes),
	}
	if err := s.store.AddConnectorCall(context.Background(), &row); err != nil {
		log.Printf("agentshell: bağlayıcı çağrı kaydı yazılamadı (alias=%s tool=%s status=%s): %v", info.Alias, info.Exposed, out.Status, err)
		return
	}
	s.bus.Publish(events.Event{Type: "connector_call", Data: map[string]any{"id": row.ID, "alias": row.Alias, "tool": row.Tool, "status": row.Status}})
}

// connectorErrorResult kullanıcıya/ajana gösterilecek ret, onay ve sınır hatalarını isError sonucuna çevirir (HTTP hatası değil).
func connectorErrorResult(err error) (map[string]any, bool) {
	if connectors.IsUserFacing(err) {
		return map[string]any{"content": []map[string]any{{"type": "text", "text": err.Error()}}, "isError": true}, true
	}
	return nil, false
}

// connectorCallsAPI GET /api/connectors/{alias}/calls?limit=&before= (ajan ve panel): en yeniden eskiye, imleç kimlikle.
func (s *Server) connectorCallsAPI(w http.ResponseWriter, r *http.Request, alias string) {
	query := r.URL.Query()
	limit := 50
	if value, err := strconv.Atoi(query.Get("limit")); err == nil && value > 0 {
		limit = value
	}
	if limit > 200 {
		limit = 200
	}
	var before int64
	if value, err := strconv.ParseInt(query.Get("before"), 10, 64); err == nil && value > 0 {
		before = value
	}
	rec, ok := s.connectorRecord(r.Context(), alias)
	if !ok {
		writeError(w, http.StatusNotFound, "bağlayıcı bulunamadı")
		return
	}
	calls, err := s.store.ConnectorCalls(r.Context(), rec.ID, limit+1, before)
	if err != nil {
		fail(w, err)
		return
	}
	next := int64(0)
	if len(calls) > limit {
		calls = calls[:limit]
		next = calls[len(calls)-1].ID
	}
	if calls == nil {
		calls = []domain.ConnectorCall{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"calls": calls, "next_before": next})
}

// connectorSettingsAPI PUT /api/connectors/{alias}/settings (yalnız panel): write_approval.
func (s *Server) connectorSettingsAPI(w http.ResponseWriter, r *http.Request, alias string) {
	if !s.dashboardOnly(w, r) {
		return
	}
	var body struct {
		WriteApproval *bool `json:"write_approval"`
	}
	if !decode(w, r, &body) {
		return
	}
	rec, ok := s.connectorRecord(r.Context(), alias)
	if !ok {
		writeError(w, http.StatusNotFound, "bağlayıcı bulunamadı")
		return
	}
	if body.WriteApproval == nil {
		writeError(w, http.StatusBadRequest, "write_approval gerekli")
		return
	}
	if err := s.store.SetConnectorWriteApproval(r.Context(), rec.ID, *body.WriteApproval); err != nil {
		fail(w, err)
		return
	}
	s.bus.Publish(events.Event{Type: "connectors_changed", Data: map[string]any{}})
	writeJSON(w, http.StatusOK, map[string]any{"alias": alias, "write_approval": *body.WriteApproval})
}

// connectorApprovalsAPI /api/connector-approvals: bekleyenleri listeleme (ajan yalnız KENDİ köprüsünün onaylarını görür, köprü kimliği yoksa hiçbirini; panel hepsini), tek onayın tam
// görünümü (yalnız panel) ve onaylama/reddetme (yalnız panel).
func (s *Server) connectorApprovalsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		if status := r.URL.Query().Get("status"); status != "" && status != "pending" {
			writeError(w, http.StatusBadRequest, "yalnız status=pending desteklenir")
			return
		}
		pending := s.approvals.Pending(bridgeIDOf(r), s.dashboardRequest(r))
		writeJSON(w, http.StatusOK, map[string]any{"approvals": pending})
	case len(rest) == 1 && r.Method == http.MethodGet:
		// Tek onayın TAM görünümü: gerçek argümanlar (yalnız örnek gizlileri maskeli, anahtar kuralı ve kısaltma yok). Yalnız panel.
		if !s.dashboardOnly(w, r) {
			return
		}
		approval, full, ok := s.approvals.Get(rest[0])
		if !ok {
			writeError(w, http.StatusNotFound, connectors.ErrNoApproval.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"approval": approval, "full_args": full})
	case len(rest) == 2 && r.Method == http.MethodPost && (rest[1] == "approve" || rest[1] == "deny"):
		if !s.dashboardOnly(w, r) {
			return
		}
		var body struct {
			ArgsDigest string `json:"args_digest"`
		}
		if rest[1] == "approve" {
			if !decode(w, r, &body) {
				return
			}
			if body.ArgsDigest == "" {
				writeError(w, http.StatusBadRequest, "args_digest gerekli: onay, panelde gösterilen argümanlara bağlıdır")
				return
			}
		}
		approval, err := s.approvals.Resolve(rest[0], rest[1] == "approve", body.ArgsDigest)
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, approval)
		case errors.Is(err, connectors.ErrDigestMismatch):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusNotFound, err.Error())
		}
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// bridgeHeader köprünün her isteğe eklediği, süreç başına rastgele örnek kimliğidir (ajanın "kendi" onaylarını ayırmak için).
const bridgeHeader = "X-AgentShell-Bridge"

// bridgeIDOf istekteki köprü kimliğidir (yoksa boş; boş kimlik hiçbir bekleyen onayı görmez).
func bridgeIDOf(r *http.Request) string {
	id := strings.TrimSpace(r.Header.Get(bridgeHeader))
	if len(id) > 64 {
		id = id[:64]
	}
	return id
}
