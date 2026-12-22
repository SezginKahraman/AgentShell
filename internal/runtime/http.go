package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// resolveHTTPRequestEnv isteğin koleksiyonuna göre ortam profilini ve {{KEY}} değişkenlerini çözer.
// Send ve bağlı check'ler aynı kuralı kullanır.
func (m *Manager) resolveHTTPRequestEnv(ctx context.Context, request domain.HTTPRequest) (domain.EnvironmentLibrary, string, map[string]string, error) {
	return m.resolveHTTPRequestEnvIn(ctx, request, "")
}

// resolveHTTPRequestEnvIn resolveHTTPRequestEnv'in profil seçebilen hâlidir: envOverride doluysa
// stack > koleksiyon > local sırası atlanır ve değişkenler adı verilen profilden çözülür
// (ortam karşılaştırması); profil kütüphanede yoksa hata döner.
func (m *Manager) resolveHTTPRequestEnvIn(ctx context.Context, request domain.HTTPRequest, envOverride string) (domain.EnvironmentLibrary, string, map[string]string, error) {
	collection, err := m.store.HTTPCollection(ctx, request.CollectionID)
	if err != nil {
		return domain.EnvironmentLibrary{}, "", nil, err
	}
	lib, err := m.store.EnvironmentLibrary(ctx)
	if err != nil {
		return lib, "", nil, err
	}
	var stack *domain.Stack
	if collection.StackID != "" {
		loaded, stackErr := m.store.Stack(ctx, collection.StackID)
		if stackErr != nil {
			if errors.Is(stackErr, store.ErrNotFound) {
				return lib, "", nil, fmt.Errorf("%w: unknown stack_id %q", domain.ErrHTTPRequest, collection.StackID)
			}
			return lib, "", nil, stackErr
		}
		stack = &loaded
	}
	if envOverride != "" {
		envName, normErr := domain.NormalizeStackEnvironment(envOverride, lib.Names)
		if normErr != nil {
			return lib, "", nil, normErr
		}
		return lib, envName, domain.ResolveHTTPRequestVarsIn(lib, envName, stack), nil
	}
	envName, vars := domain.ResolveHTTPRequestVars(lib, collection.Environment, stack)
	if collection.Environment != "" || stack != nil {
		if _, err = domain.NormalizeStackEnvironment(envName, lib.Names); err != nil {
			return lib, envName, vars, err
		}
	}
	return lib, envName, vars, nil
}

func (m *Manager) SendHTTPRequest(ctx context.Context, request domain.HTTPRequest) (domain.HTTPRequest, error) {
	lib, envName, vars, err := m.resolveHTTPRequestEnv(ctx, request)
	if err != nil {
		return request, err
	}
	// package_env: örneklerin bağlantı çıktıları yalnız bu gönderimin yer tutucu çözümlemesinde (geçici) kullanılır. Hook betiklerine ve ortam profiline GİRMEZ (vars aynı kalır).
	interpolationVars, err := m.withPackageEnv(ctx, request.PackageEnv, vars)
	if err != nil {
		return request, err
	}
	// Maske yalnız bu gönderime enjekte edilen örneklerin gizli değerleriyle çalışır (package_env'siz gönderim maskelenmez).
	ctx = withHTTPMask(ctx, m.packageMaskPatterns(ctx, request.PackageEnv))
	method, target, body, headers, err := interpolateHTTPRequest(request, interpolationVars)
	if err != nil {
		return request, err
	}
	hookReq := httpHookRequest{Method: method, URL: target.String(), Headers: headers, Body: body, Env: cloneStringMap(vars)}
	scriptLog := ""
	if strings.TrimSpace(request.PreScript) != "" {
		before := cloneStringMap(hookReq.Env)
		log, hookErr := m.runHTTPHook(ctx, "pre", request.PreScript, &hookReq, nil)
		scriptLog = joinHookLog(scriptLog, log)
		if hookErr != nil {
			result := domain.HTTPResult{URL: target.String(), Method: method, Environment: envName, ScriptLog: scriptLog, Error: hookErr.Error(), SentAt: time.Now().UTC()}
			return m.persistHTTPResult(ctx, request, result, vars, lib.SecretKeys)
		}
		if err = m.persistHTTPHookEnv(ctx, &lib, envName, before, hookReq.Env); err != nil {
			result := domain.HTTPResult{URL: target.String(), Method: method, Environment: envName, ScriptLog: scriptLog, Error: err.Error(), SentAt: time.Now().UTC()}
			return m.persistHTTPResult(ctx, request, result, vars, lib.SecretKeys)
		}
		vars = cloneStringMap(hookReq.Env)
	}
	method, err = domain.NormalizeHTTPMethod(hookReq.Method)
	if err != nil {
		result := domain.HTTPResult{URL: hookReq.URL, Method: hookReq.Method, Environment: envName, ScriptLog: scriptLog, Error: err.Error(), SentAt: time.Now().UTC()}
		return m.persistHTTPResult(ctx, request, result, vars, lib.SecretKeys)
	}
	target, err = validateHTTPClientURL(hookReq.URL)
	if err != nil {
		result := domain.HTTPResult{URL: hookReq.URL, Method: method, Environment: envName, ScriptLog: scriptLog, Error: err.Error(), SentAt: time.Now().UTC()}
		return m.persistHTTPResult(ctx, request, result, vars, lib.SecretKeys)
	}
	body = hookReq.Body
	headers = hookReq.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	result := domain.HTTPResult{URL: target.String(), Method: method, Environment: envName, ScriptLog: scriptLog, SentAt: time.Now().UTC()}
	sent := m.doHTTPRequest(ctx, method, target, headers, body, request.TimeoutMS)
	result.Status, result.Headers, result.Body, result.Truncated, result.DurationMS, result.Error = sent.Status, sent.Headers, sent.Body, sent.Truncated, sent.DurationMS, sent.Error
	if result.Error != "" {
		return m.persistHTTPResult(ctx, request, result, vars, lib.SecretKeys)
	}
	if strings.TrimSpace(request.PostScript) != "" {
		hookReq.Method = method
		hookReq.URL = target.String()
		hookReq.Headers = cloneStringMap(headers)
		hookReq.Body = body
		hookReq.Env = cloneStringMap(vars)
		hookRes := httpHookResponse{Status: result.Status, Headers: cloneStringMap(result.Headers), Body: result.Body}
		before := cloneStringMap(hookReq.Env)
		log, hookErr := m.runHTTPHook(ctx, "post", request.PostScript, &hookReq, &hookRes)
		result.ScriptLog = joinHookLog(result.ScriptLog, log)
		if hookErr != nil {
			result.Error = hookErr.Error()
		} else if err = m.persistHTTPHookEnv(ctx, &lib, envName, before, hookReq.Env); err != nil {
			result.Error = err.Error()
		} else {
			vars = cloneStringMap(hookReq.Env)
			result.Status = hookRes.Status
			result.Headers = hookRes.Headers
			if len(hookRes.Body) > domain.MaxHTTPRequestBody {
				hookRes.Body = hookRes.Body[:domain.MaxHTTPRequestBody]
				result.Truncated = true
			}
			result.Body = hookRes.Body
		}
	}
	return m.persistHTTPResult(ctx, request, result, vars, lib.SecretKeys)
}

// interpolateHTTPRequest isteğin yöntem, URL, gövde ve başlıklarındaki {{KEY}} yer tutucularını çözer.
// Send, bağlı check'ler ve ortam karşılaştırması aynı kuralı kullanır.
func interpolateHTTPRequest(request domain.HTTPRequest, vars map[string]string) (string, *url.URL, string, map[string]string, error) {
	method, err := domain.NormalizeHTTPMethod(request.Method)
	if err != nil {
		return "", nil, "", nil, err
	}
	resolvedURL, err := domain.Interpolate(request.URL, vars)
	if err != nil {
		return "", nil, "", nil, err
	}
	target, err := validateHTTPClientURL(resolvedURL)
	if err != nil {
		return "", nil, "", nil, err
	}
	body, err := domain.Interpolate(request.Body, vars)
	if err != nil {
		return "", nil, "", nil, err
	}
	headers := map[string]string{}
	for key, value := range request.Headers {
		interpolated, headerErr := domain.Interpolate(value, vars)
		if headerErr != nil {
			return "", nil, "", nil, headerErr
		}
		headers[key] = interpolated
	}
	return method, target, body, headers, nil
}

// doHTTPRequest hazır bir isteği gönderir ve yanıtı HTTPResult'a doldurur (URL, yöntem ve ortam alanları
// çağırana kalır). Gövde MaxHTTPRequestBody ile sınırlanır; aşılırsa Truncated işaretlenir.
func (m *Manager) doHTTPRequest(ctx context.Context, method string, target *url.URL, headers map[string]string, body string, timeoutMS int) domain.HTTPResult {
	var result domain.HTTPResult
	timeout := time.Duration(domain.NormalizeHTTPRequestTimeout(timeoutMS)) * time.Millisecond
	sendCtx, cancel := context.WithTimeout(m.ctx, timeout)
	defer cancel()
	if ctx.Err() != nil {
		sendCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	httpRequest, err := http.NewRequestWithContext(sendCtx, method, target.String(), strings.NewReader(body))
	if err != nil {
		result.Error = err.Error()
		return result
	}
	for key, value := range headers {
		httpRequest.Header.Set(key, value)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{
		Timeout:   timeout,
		Transport: m.agentTransport(transport),
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if _, redirectErr := validateHTTPClientURL(next.URL.String()); redirectErr != nil {
				return redirectErr
			}
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
	start := time.Now()
	response, err := client.Do(httpRequest)
	result.DurationMS = int(time.Since(start).Round(time.Millisecond) / time.Millisecond)
	if result.DurationMS == 0 && time.Since(start) > 0 {
		result.DurationMS = 1
	}
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer response.Body.Close()
	result.Status = response.StatusCode
	result.Headers = map[string]string{}
	for key, values := range response.Header {
		if len(values) > 0 {
			result.Headers[key] = values[0]
		}
	}
	raw, readErr := io.ReadAll(io.LimitReader(response.Body, domain.MaxHTTPRequestBody+1))
	if readErr != nil {
		result.Error = readErr.Error()
		return result
	}
	if len(raw) > domain.MaxHTTPRequestBody {
		raw = raw[:domain.MaxHTTPRequestBody]
		result.Truncated = true
	}
	result.Body = string(raw)
	return result
}

func (m *Manager) persistHTTPResult(ctx context.Context, request domain.HTTPRequest, result domain.HTTPResult, vars map[string]string, secretKeys []string) (domain.HTTPRequest, error) {
	domain.RedactHTTPResult(&result, vars, secretKeys)
	m.maskHTTPResult(&result, httpMaskFrom(ctx)) // enjekte edilen gizli değerler (yanıtta yankılansa da) kayda ve geçmişe girmeden maskelenir
	stored, err := m.store.HTTPRequest(ctx, request.ID)
	if err != nil {
		return request, err
	}
	now := time.Now().UTC()
	stored.LastResult = &result
	stored.UpdatedAt = now
	if err := m.store.SaveHTTPRequest(ctx, &stored); err != nil {
		return stored, err
	}
	m.recordHTTPHistory(ctx, stored.ID, result)
	return stored, nil
}

func validateHTTPClientURL(raw string) (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, fmt.Errorf("%w: url must be an absolute HTTP(S) URL", domain.ErrHTTPRequest)
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("%w: url must use http or https", domain.ErrHTTPRequest)
	}
	if target.User != nil {
		return nil, fmt.Errorf("%w: url must not contain credentials", domain.ErrHTTPRequest)
	}
	if strings.TrimSuffix(strings.ToLower(target.Hostname()), ".") == "" {
		return nil, fmt.Errorf("%w: url must contain a hostname", domain.ErrHTTPRequest)
	}
	return target, nil
}

// withPackageEnv kitaplık değişkenlerine, istekte adı geçen pazar yeri örneklerinin bağlantı çıktılarını ekleyerek yeni bir harita döner (girdiyi değiştirmez). Çıktılar örnek örnek
// çözülür; bir çıktı adı kitaplıktaki bir değişkenle ya da başka bir örneğin çıktısıyla çakışırsa hata verir ve çakışan örneği adlandırır. Değerler yalnız dönen geçici haritadadır.
func (m *Manager) withPackageEnv(ctx context.Context, ids []string, vars map[string]string) (map[string]string, error) {
	if len(ids) == 0 {
		return vars, nil
	}
	merged := make(map[string]string, len(vars)+len(ids)*4)
	for key, value := range vars {
		merged[key] = value
	}
	owners := map[string]string{}
	for _, id := range ids {
		outputs, err := m.ResolvePackageEnv(ctx, []string{id})
		if err != nil {
			return nil, err
		}
		for key, value := range outputs {
			if _, clash := vars[key]; clash {
				return nil, fmt.Errorf("%w: package_env çıktısı %s (örnek %s), ortam kütüphanesindeki aynı adlı değişkenle çakışıyor (birini yeniden adlandır ya da bu örneği package_env'den çıkar)", domain.ErrHTTPRequest, key, id)
			}
			if previous, taken := owners[key]; taken && previous != id {
				return nil, fmt.Errorf("%w: package_env çıktısı %s hem %s hem %s örneğinde var: birini seç", domain.ErrHTTPRequest, key, previous, id)
			}
			merged[key] = value
			owners[key] = id
		}
	}
	return merged, nil
}

// httpMaskKey gönderim bağlamında, o gönderime enjekte edilen örneklerin maske kalıplarını taşır.
type httpMaskKey struct{}

func withHTTPMask(ctx context.Context, patterns [][]byte) context.Context {
	if len(patterns) == 0 {
		return ctx
	}
	return context.WithValue(ctx, httpMaskKey{}, patterns)
}

func httpMaskFrom(ctx context.Context) [][]byte {
	patterns, _ := ctx.Value(httpMaskKey{}).([][]byte)
	return patterns
}

// maskHTTPResult sonucun URL, gövde, başlık, hata ve betik günlüğündeki, bu gönderime package_env ile enjekte edilen örneklerin gizli değerlerini (ve URL, JSON, HTML kaçışlı biçimlerini)
// maskeler. Gövde sınırda kesilmişse sonunda kalan kısmi değer kuyruğu da maskelenir.
func (m *Manager) maskHTTPResult(result *domain.HTTPResult, patterns [][]byte) {
	if len(patterns) == 0 {
		return
	}
	mask := func(text string) string { return string(maskBytes([]byte(text), patterns)) }
	result.URL, result.Error, result.ScriptLog = mask(result.URL), mask(result.Error), mask(result.ScriptLog)
	result.Body = mask(result.Body)
	if result.Truncated {
		result.Body = maskTruncatedTail(result.Body, patterns)
	}
	if result.Headers != nil {
		masked := make(map[string]string, len(result.Headers))
		for key, value := range result.Headers {
			masked[key] = mask(value)
		}
		result.Headers = masked
	}
}
