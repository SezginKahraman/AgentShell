package runtime

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/agentshell/agentshell/internal/agents"
)

// deniedCall otomatik izin kontrolünün durdurduğu araç çağrısıdır. asked true ise kullanıcıya sorulmuştur: çalışana ya da tur bitene kadar yeniden sorulmaz.
type deniedCall struct {
	sessionID, agentID, tool, cwd string
	input                         any
	asked                         bool
}

func deniedFrom(h agents.HookInput) *deniedCall {
	input := toolInput(h.ToolInput)
	// Komutun açıklamasını ajan her denemede yeniden yazar, çalışacak olan aynıdır. Başka araçta description girdinin kendisidir.
	if fields, ok := input.(map[string]any); ok && h.ToolName == "Bash" {
		fields = maps.Clone(fields)
		delete(fields, "description")
		input = fields
	}
	return &deniedCall{sessionID: h.SessionID, agentID: h.AgentID, tool: h.ToolName, cwd: h.Cwd, input: input}
}

func (d *deniedCall) same(o *deniedCall) bool {
	return d.sessionID == o.sessionID && d.agentID == o.agentID && d.tool == o.tool && d.cwd == o.cwd && reflect.DeepEqual(d.input, o.input)
}

// find aynı çağrının kaydıdır; mu tutulurken çağrılır.
func (p *permissions) find(call *deniedCall) *deniedCall {
	if i := slices.IndexFunc(p.denied, call.same); i >= 0 {
		return p.denied[i]
	}
	return nil
}

// NoteDenied otomatik kontrolün durdurduğu çağrıyı saklar. true dönerse ajana yeniden denemesi söylenir; o deneme kullanıcıya sorulur (AskDenied).
// Kullanıcının az önce cevapladığı çağrı ve denetimin kendisini ilgilendiren retler burada kalır.
func (m *Manager) NoteDenied(ctx context.Context, h agents.HookInput) bool {
	if h.Reason != agents.AskableDenial {
		return false
	}
	// Panelden açılan sohbetin izin düğmesi imzasızdır; orada kullanıcının yazdığı mesaj zaten onay sayılır. Bir betiğin sürdüğü sohbette soruyu insan görmez.
	if session, err := m.store.AgentSession(ctx, h.SessionID); err != nil || m.runsInPanel(session) || strings.HasPrefix(agents.ReadEntrypoint(h.TranscriptPath), "sdk") {
		return false
	}
	call := deniedFrom(h)
	m.permissions.mu.Lock()
	defer m.permissions.mu.Unlock()
	if known := m.permissions.find(call); known != nil {
		return !known.asked
	}
	m.permissions.denied = append(m.permissions.denied, call)
	return true
}

// HasDenied sohbetin durdurulmuş çağrısı olup olmadığını söyler; her araç çağrısından önce sorulduğu için yalnız belleğe bakar.
func (m *Manager) HasDenied(sessionID string) bool {
	m.permissions.mu.Lock()
	defer m.permissions.mu.Unlock()
	return slices.ContainsFunc(m.permissions.denied, func(call *deniedCall) bool { return call.sessionID == sessionID })
}

// AskDenied çağrının az önce durdurulan çağrı olup olmadığını söyler: öyleyse karar otomatik kontrolün değil, açılacak izin penceresinindir.
func (m *Manager) AskDenied(h agents.HookInput) bool {
	if h.PermissionMode != "auto" {
		return false
	}
	m.permissions.mu.Lock()
	defer m.permissions.mu.Unlock()
	known := m.permissions.find(deniedFrom(h))
	if known == nil || known.asked {
		return false
	}
	known.asked = true
	return true
}

// stopped penceresi açılan çağrının otomatik kontrolden dönüp dönmediğini söyler.
func (p *permissions) stopped(h agents.HookInput) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.find(deniedFrom(h)) != nil
}

func (p *permissions) dropDenied(match func(*deniedCall) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.denied = slices.DeleteFunc(p.denied, match)
}
