package mcpserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const maxResponseBytes = 8 << 20

// bridgeHeader köprünün her isteğe eklediği, süreç başına rastgele örnek kimliğinin başlık adıdır: daemon ajanın yalnız kendi köprüsünün bekleyen onaylarını göstermesi için kullanır.
const bridgeHeader = "X-AgentShell-Bridge"

type daemonClient struct {
	bridgeID string
	config   normalizedConfig
	sourceMu sync.RWMutex
	source   string
}

func newDaemonClient(config normalizedConfig) *daemonClient {
	idBytes := make([]byte, 12)
	_, _ = rand.Read(idBytes)
	client := &daemonClient{config: config, bridgeID: hex.EncodeToString(idBytes)}
	client.setSource(config.clientName)
	return client
}

func (c *daemonClient) setSource(source string) {
	source = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(source, "\r", " "), "\n", " "))
	if len(source) > 200 {
		source = source[:200]
	}
	c.sourceMu.Lock()
	c.source = source
	c.sourceMu.Unlock()
}

func (c *daemonClient) sourceName() string {
	c.sourceMu.RLock()
	defer c.sourceMu.RUnlock()
	return c.source
}

type runtimeLease struct {
	ID                string
	HeartbeatInterval time.Duration
}

func (c *daemonClient) registerMCP(ctx context.Context, name string) (runtimeLease, error) {
	result, err := c.do(ctx, http.MethodPost, "/api/runtime/clients", nil, map[string]any{
		"name": name,
		"pid":  c.config.clientPID,
	})
	if err != nil {
		return runtimeLease{}, err
	}
	client, _ := result["client"].(map[string]any)
	id, _ := client["id"].(string)
	if id == "" {
		return runtimeLease{}, errors.New("AgentShell runtime did not return an MCP client lease id")
	}
	interval := 3 * time.Second
	if raw, ok := result["heartbeat_interval_ms"].(json.Number); ok {
		if milliseconds, parseErr := raw.Int64(); parseErr == nil && milliseconds >= 250 {
			interval = time.Duration(milliseconds) * time.Millisecond
		}
	}
	return runtimeLease{ID: id, HeartbeatInterval: interval}, nil
}

func (c *daemonClient) heartbeatMCP(ctx context.Context, id string) error {
	_, err := c.do(ctx, http.MethodPost, "/api/runtime/clients/"+url.PathEscape(id)+"/heartbeat", nil, nil)
	return err
}

func (c *daemonClient) unregisterMCP(ctx context.Context, id string) error {
	_, err := c.do(ctx, http.MethodDelete, "/api/runtime/clients/"+url.PathEscape(id), nil, nil)
	return err
}

func (c *daemonClient) mergeAndPut(ctx context.Context, path string, patch map[string]any, fields []string) (map[string]any, error) {
	existing, err := c.do(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("load current catalog entity before update: %w", err)
	}
	merged := make(map[string]any, len(fields))
	for _, field := range fields {
		if value, ok := existing[field]; ok {
			merged[field] = value
		}
	}
	// These references are optional on create/GET but part of full replacement
	// shapes. Preserve explicit empty values when GET omits them.
	for _, optionalReference := range []string{"project_id", "collection_id", "parent_id", "archive_at"} {
		if containsField(fields, optionalReference) {
			if _, ok := merged[optionalReference]; !ok {
				merged[optionalReference] = ""
			}
		}
	}
	for _, optionalList := range []string{"parameters", "visible_in"} {
		if containsField(fields, optionalList) {
			if _, ok := merged[optionalList]; !ok {
				merged[optionalList] = []any{}
			}
		}
	}
	for field, value := range patch {
		merged[field] = value
	}
	if members, ok := merged["members"].([]any); ok {
		clean := make([]any, 0, len(members))
		for _, raw := range members {
			member, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			item := map[string]any{"command_id": member["command_id"], "position": member["position"]}
			for _, field := range []string{"depends_on", "wait_for", "wait_timeout_ms"} {
				if value, exists := member[field]; exists {
					item[field] = value
				}
			}
			clean = append(clean, item)
		}
		merged["members"] = clean
	}
	return c.do(ctx, http.MethodPut, path, nil, merged)
}

func containsField(fields []string, target string) bool {
	for _, field := range fields {
		if field == target {
			return true
		}
	}
	return false
}

func (c *daemonClient) waitForRun(ctx context.Context, initial map[string]any, policy string, timeoutMS *int) (map[string]any, error) {
	if policy == "" || policy == "spawn" {
		return initial, nil
	}
	runID := runIDFrom(initial)
	if runID == "" {
		return nil, fmt.Errorf("daemon response did not include a run id required by wait_for=%s", policy)
	}
	wait := 30 * time.Second
	if timeoutMS != nil {
		wait = time.Duration(*timeoutMS) * time.Millisecond
	}
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		current, err := c.do(waitCtx, http.MethodGet, runPath(runID), nil, nil)
		if err != nil {
			return nil, err
		}
		status, _ := current["status"].(string)
		readiness, _ := current["readiness"].(string)
		if policy == "ready" && readiness == "ready" {
			return current, nil
		}
		if terminalRunStatus(status) {
			if policy == "exit" {
				return current, nil
			}
			return nil, fmt.Errorf("run %s reached terminal status %s before becoming ready", runID, status)
		}
		select {
		case <-waitCtx.Done():
			return nil, fmt.Errorf("wait_for=%s timed out after %s; run %s did not reach the requested state", policy, wait, runID)
		case <-ticker.C:
		}
	}
}

func runIDFrom(result map[string]any) string {
	if id, _ := result["id"].(string); id != "" {
		return id
	}
	if run, ok := result["run"].(map[string]any); ok {
		id, _ := run["id"].(string)
		return id
	}
	return ""
}

func terminalRunStatus(status string) bool {
	switch status {
	case "completed", "failed", "stopped", "killed", "unknown":
		return true
	default:
		return false
	}
}

// HTTPError is returned when the daemon responds outside the 2xx range.
type HTTPError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *HTTPError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("AgentShell daemon %s %s failed with HTTP %d", e.Method, e.Path, e.StatusCode)
	}
	return fmt.Sprintf("AgentShell daemon %s %s failed with HTTP %d: %s", e.Method, e.Path, e.StatusCode, e.Body)
}

func (c *daemonClient) do(ctx context.Context, method, path string, query url.Values, payload any) (map[string]any, error) {
	return c.doTimeout(ctx, c.config.requestTimeout, method, path, query, payload)
}

// worktreeCallTimeout worktree başlatma ve Run yeniden başlatma için köprünün daemon'u bekleme süresidir: 60 sn'ye
// kadar süren precheck + eski sürecin durması ve git payı.
const worktreeCallTimeout = 90 * time.Second

// stackCallTimeout yığın başlatmanın bekleme süresidir: ön kontroller ve üyelerin hazır olması istek içinde beklenir.
const stackCallTimeout = 5 * time.Minute

// doSlow precheck bekleyebilen istekler içindir; daha uzun ayarlanmış genel süre korunur.
func (c *daemonClient) doSlow(ctx context.Context, method, path string, payload any) (map[string]any, error) {
	return c.doTimeout(ctx, max(c.config.requestTimeout, worktreeCallTimeout), method, path, nil, payload)
}

// doTimeout do ile aynıdır ama istek zaman aşımını çağıran verir (60 sn'ye kadar süren bağlayıcı çağrıları için).
func (c *daemonClient) doTimeout(ctx context.Context, timeout time.Duration, method, path string, query url.Values, payload any) (map[string]any, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	u := *c.config.baseURL
	u.Path = strings.TrimRight(c.config.baseURL.Path, "/") + "/" + strings.TrimLeft(path, "/")
	u.RawQuery = query.Encode()

	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode daemon request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("create daemon request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "AgentShell-MCP/"+c.config.version)
	req.Header.Set(bridgeHeader, c.bridgeID)
	source := c.sourceName()
	if source == "MCP Bridge" {
		if requestSource := toolClientSource(ctx); requestSource != "" {
			source = requestSource
		}
	}
	if source != "" {
		req.Header.Set("X-AgentShell-MCP-Client", source)
	}

	resp, err := c.config.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("AgentShell daemon request timed out after %s", timeout)
		}
		return nil, fmt.Errorf("contact AgentShell daemon: %w", err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxResponseBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read daemon response: %w", err)
	}
	if len(raw) > maxResponseBytes {
		return nil, fmt.Errorf("AgentShell daemon response exceeds %d bytes", maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusConflict {
			if conflict, decodeErr := decodeObject(raw); decodeErr == nil {
				// Zaten çalışıyor yanıtında "run" alanı hep vardır; worktree reddi precheck çıktısında aynı ifadeyi taşıyabilir.
				_, hasRun := conflict["run"]
				if message, _ := conflict["error"].(string); hasRun && strings.Contains(strings.ToLower(message), "already running") {
					conflict["result"] = "already_running"
					return conflict, nil
				}
				if _, ok := conflict["needed_stacks"]; ok {
					conflict["result"] = "prerequisites_required"
					return conflict, nil
				}
				if _, ok := conflict["failed_checks"]; ok {
					conflict["result"] = "checks_failed"
					return conflict, nil
				}
			}
		}
		return nil, &HTTPError{
			Method:     method,
			Path:       path,
			StatusCode: resp.StatusCode,
			Body:       compactBody(raw),
		}
	}
	return decodeObject(raw)
}

func decodeObject(raw []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}
	var value any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode daemon JSON response: %w", err)
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return nil, fmt.Errorf("decode daemon JSON response: multiple JSON values")
	}
	switch v := value.(type) {
	case map[string]any:
		return v, nil
	case []any:
		return map[string]any{"items": v}, nil
	default:
		return map[string]any{"value": v}, nil
	}
}

func compactBody(raw []byte) string {
	// Worktree reddi precheck çıktısının son 2000 karakterini taşır ve asıl hata sondadır; JSON kaçışı her karakteri 6 bayta
	// çıkarabilir.
	const maxErrorBytes = 16 << 10
	raw = bytes.TrimSpace(raw)
	if len(raw) > maxErrorBytes {
		raw = append(raw[:maxErrorBytes], []byte("...")...)
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) == nil {
		return compact.String()
	}
	return string(raw)
}
