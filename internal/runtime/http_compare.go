package runtime

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/agentshell/agentshell/internal/domain"
)

// CompareHTTPRequest kayıtlı bir isteği iki ortam profilinde eşzamanlı gönderir ve yanıtları karşılaştırır.
// Her taraf {{KEY}} değerlerini kendi adlı profilinden çözer (stack > koleksiyon > local sırası atlanır).
// Aktif gövde şablonu (request.Body) kullanılır; pre_script çalışır ama req.Env yazmaları kalıcılaştırılmaz,
// post_script çalışmaz. İsteğin last_result'ı hiçbir zaman yazılmaz. GET/HEAD/OPTIONS dışındaki
// yöntemler her iki ortama da (prod dahil) gideceği için confirmUnsafe olmadan reddedilir.
func (m *Manager) CompareHTTPRequest(ctx context.Context, request domain.HTTPRequest, environments []string, confirmUnsafe bool) (domain.HTTPCompareResult, error) {
	lib, err := m.store.EnvironmentLibrary(ctx)
	if err != nil {
		return domain.HTTPCompareResult{}, err
	}
	names, err := domain.ValidateHTTPCompareEnvironments(environments, lib.Names)
	if err != nil {
		return domain.HTTPCompareResult{}, err
	}
	method, err := domain.NormalizeHTTPMethod(request.Method)
	if err != nil {
		return domain.HTTPCompareResult{}, err
	}
	if !domain.HTTPMethodReadOnly(method) && !confirmUnsafe {
		return domain.HTTPCompareResult{}, fmt.Errorf("%w: %s changes state and would be sent to both %s and %s; set confirm_unsafe=true to continue", domain.ErrHTTPRequest, method, names[0], names[1])
	}
	sides := make([]domain.HTTPCompareSide, len(names))
	var wg sync.WaitGroup
	for index, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sides[index] = m.compareHTTPSide(ctx, request, name, confirmUnsafe)
		}()
	}
	wg.Wait()
	result := domain.HTTPCompareResult{RequestID: request.ID, Method: method, Left: sides[0], Right: sides[1]}
	result.Diff, result.DiffNote = compareBodies(sides[0], sides[1])
	return result, nil
}

// compareBodies iki yanıt gövdesinin yol farkını üretir; üretilemiyorsa nedenini not olarak döner.
func compareBodies(left, right domain.HTTPCompareSide) (*domain.HTTPDiff, string) {
	for _, item := range []struct {
		label string
		side  domain.HTTPCompareSide
	}{{"left", left}, {"right", right}} {
		if item.side.Error != "" {
			return nil, item.label + " request failed"
		}
		if item.side.Truncated {
			return nil, item.label + " body was truncated"
		}
	}
	diff, err := domain.DiffJSONBodies(left.Body, right.Body)
	if err != nil {
		return nil, err.Error()
	}
	return &diff, ""
}

func (m *Manager) compareHTTPSide(ctx context.Context, request domain.HTTPRequest, env string, confirmUnsafe bool) domain.HTTPCompareSide {
	side := domain.HTTPCompareSide{Environment: env}
	lib, _, vars, err := m.resolveHTTPRequestEnvIn(ctx, request, env)
	if err != nil {
		side.Error = err.Error()
		return side
	}
	// Redaksiyon pre betiğinin eklediği değerleri de kapsasın diye değişken kümesi betik sonrası güncellenir.
	redactVars := cloneStringMap(vars)
	var injectedMask [][]byte // package_env örneklerinin gizli değerleri; çözümlendikten sonra dolar
	finish := func(result domain.HTTPResult, host string) domain.HTTPCompareSide {
		domain.RedactHTTPResult(&result, redactVars, lib.SecretKeys)
		m.maskHTTPResult(&result, injectedMask)
		side.URL, side.Status, side.DurationMS, side.Headers = result.URL, result.Status, result.DurationMS, result.Headers
		side.Body, side.Truncated, side.Error, side.ScriptLog = result.Body, result.Truncated, result.Error, result.ScriptLog
		side.Host = string(maskBytes([]byte(domain.RedactSecretValues(host, redactVars, lib.SecretKeys)), injectedMask))
		return side
	}
	interpolationVars, err := m.withPackageEnv(ctx, request.PackageEnv, vars)
	if err != nil {
		return finish(domain.HTTPResult{Error: err.Error()}, "")
	}
	injectedMask = m.packageMaskPatterns(ctx, request.PackageEnv)
	method, target, body, headers, err := interpolateHTTPRequest(request, interpolationVars)
	if err != nil {
		return finish(domain.HTTPResult{Error: err.Error()}, "")
	}
	hookReq := httpHookRequest{Method: method, URL: target.String(), Headers: headers, Body: body, Env: cloneStringMap(vars)}
	scriptLog := ""
	if strings.TrimSpace(request.PreScript) != "" {
		log, hookErr := m.runHTTPHook(ctx, "pre", request.PreScript, &hookReq, nil)
		scriptLog = joinHookLog(scriptLog, log)
		for key, value := range hookReq.Env {
			redactVars[key] = value
		}
		if hookErr != nil {
			return finish(domain.HTTPResult{URL: target.String(), ScriptLog: scriptLog, Error: hookErr.Error()}, target.Host)
		}
		// hookReq.Env yazmaları bilerek kalıcılaştırılmaz: karşılaştırma ortam profillerini değiştirmez.
	}
	method, err = domain.NormalizeHTTPMethod(hookReq.Method)
	if err != nil {
		return finish(domain.HTTPResult{URL: hookReq.URL, ScriptLog: scriptLog, Error: err.Error()}, "")
	}
	// Pre betiği yöntemi değiştirmiş olabilir; onay kapısı betik sonrası yöntem için de geçerlidir.
	if !domain.HTTPMethodReadOnly(method) && !confirmUnsafe {
		return finish(domain.HTTPResult{URL: hookReq.URL, ScriptLog: scriptLog, Error: fmt.Sprintf("%s is not read-only; set confirm_unsafe=true to send it", method)}, "")
	}
	target, err = validateHTTPClientURL(hookReq.URL)
	if err != nil {
		return finish(domain.HTTPResult{URL: hookReq.URL, ScriptLog: scriptLog, Error: err.Error()}, "")
	}
	if hookReq.Headers == nil {
		hookReq.Headers = map[string]string{}
	}
	result := m.doHTTPRequest(ctx, method, target, hookReq.Headers, hookReq.Body, request.TimeoutMS)
	result.URL, result.ScriptLog = target.String(), scriptLog
	return finish(result, target.Host)
}
