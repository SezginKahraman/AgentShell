package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

const (
	// permissionTextMax panelde gösterilen komutun ya da girdinin sınırıdır.
	permissionTextMax = 20000
	// permissionSettle konuşma dosyasının yeni isteği yazması için tanınan süredir; ancak ondan sonra dosyaya bakıp istek düşmüş denir.
	permissionSettle  = 10 * time.Second
	browserAskTimeout = 2 * time.Minute
)

var (
	// ErrPermissionGone isteğin kapandığını söyler: başka yerden cevaplandı, süresi doldu ya da AgentShell yeniden başladı.
	ErrPermissionGone = errors.New("bu izin isteği kapanmış")
	// ErrBrowserRefused kullanıcının tarayıcıyı tanıtmadığını söyler.
	ErrBrowserRefused = errors.New("bu tarayıcı izin veremez: Mac'teki soruya Evet denmedi")
	// ErrBrowserAsking tanıtma sorusunun hâlâ ekranda olduğunu söyler.
	ErrBrowserAsking = errors.New("Mac'te başka bir tanıtma sorusu açık. Onu sen başlatmadıysan Hayır de, sonra yeniden dene")
)

// PermissionAsk bir sohbetin izin penceresinde bekleyen araç çağrısıdır.
type PermissionAsk struct {
	ID   string `json:"id"`
	Tool string `json:"tool"`
	Note string `json:"note,omitempty"`
	Text string `json:"text"`
	// Extra komutun yanındaki öbür ayarlardır (süre, arka plan, korumalı alan).
	Extra string `json:"extra,omitempty"`
	// Hidden doluysa Text eksiktir ve sebebini söyler; tamamını kullanıcı isterse PermissionText verir.
	Hidden string `json:"hidden,omitempty"`
	// Stopped çağrıyı önce otomatik izin kontrolünün durdurduğunu söyler; kullanıcı bunu bilerek karar versin.
	Stopped bool `json:"stopped,omitempty"`
	// Dir komutun çalışacağı klasördür: göreli yol nereyi gösteriyor belli olsun.
	Dir string `json:"dir,omitempty"`
	// Helper isteyenin sohbetin alt ajanı olduğunu söyler.
	Helper bool `json:"helper,omitempty"`

	sessionID, agentID, transcript string
	// full isteğin maskesiz ve kesilmemiş metnidir; yalnız tanınan tarayıcıya, sorulunca gider.
	full   string
	input  any
	at     time.Time
	answer chan bool
}

// permissions panelden cevaplanabilen izin istekleridir; yalnız bellekte durur, çünkü bekleyen kanca bağlantısı da süreçle birlikte gider.
type permissions struct {
	mu     sync.Mutex
	asks   []*PermissionAsk
	denied []*deniedCall
	asking atomic.Bool
}

// waiting sohbetin bekleyen isteği olup olmadığını söyler; dosya okumaz.
func (p *permissions) waiting(sessionID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.ContainsFunc(p.asks, func(ask *PermissionAsk) bool { return ask.sessionID == sessionID })
}

// take koşula uyan istekleri listeden çıkarır ve döner.
func (p *permissions) take(match func(*PermissionAsk) bool) []*PermissionAsk {
	p.mu.Lock()
	defer p.mu.Unlock()
	var taken, left []*PermissionAsk
	for _, ask := range p.asks {
		if match(ask) {
			taken = append(taken, ask)
		} else {
			left = append(left, ask)
		}
	}
	p.asks = left
	return taken
}

// AwaitPermission isteği panele koyar ve kullanıcının cevabını bekler. answered false ise cevap panelden gelmedi: karar sohbetin kendi penceresinindir.
func (m *Manager) AwaitPermission(ctx context.Context, h agents.HookInput) (allow, answered bool) {
	// Soru ve plan pencereleri evet/hayır değildir; AgentShell'in çalıştırdığı sohbetin izni kancadan değil süreçten gelir (chatAsks).
	if h.ToolName == "AskUserQuestion" || h.ToolName == "ExitPlanMode" {
		return false, false
	}
	if session, err := m.store.AgentSession(ctx, h.SessionID); err != nil || m.runsInPanel(session) {
		return false, false
	}
	ask := newPermissionAsk(NewID("perm"), h.ToolName, h.ToolInput, h.Cwd, m.librarySecrets(ctx))
	ask.sessionID, ask.agentID, ask.transcript, ask.at, ask.answer = h.SessionID, h.AgentID, h.TranscriptPath, time.Now(), make(chan bool, 1)
	ask.Stopped, ask.Helper = m.permissions.stopped(h), h.AgentID != ""
	m.permissions.mu.Lock()
	m.permissions.asks = append(m.permissions.asks, ask)
	m.permissions.mu.Unlock()
	m.publishLounge(0)
	select {
	case allow, answered = <-ask.answer:
		return allow, answered
	case <-ctx.Done():
	case <-m.ctx.Done():
	}
	m.dropPermissions(func(other *PermissionAsk) bool { return other == ask })
	return false, false
}

// newPermissionAsk isteği kullanıcının okuyacağı hâle getirir: sırlar örtülür, çok uzun metin kesilir, görünmeyen karakterler kodlarıyla yazılır.
func newPermissionAsk(id, tool string, input json.RawMessage, dir string, secrets []string) *PermissionAsk {
	ask := &PermissionAsk{ID: id, Tool: tool, input: toolInput(input)}
	if tool == "Bash" {
		ask.Dir = visible(dir)
	}
	note, text, extra := permissionText(ask.Tool, ask.input)
	ask.Note, ask.Text, ask.Extra = visible(agents.RedactText(note, secrets)), agents.RedactText(text, secrets), visible(agents.RedactText(extra, secrets))
	ask.full = text
	if ask.Text != text {
		// Maske, sırrın yanındaki komutu da örtebilir.
		ask.Hidden = "Gizli görünen kısım *** ile örtüldü."
	}
	ask.Text = visible(ask.Text)
	if runes := []rune(ask.Text); len(runes) > permissionTextMax {
		ask.Text, ask.Hidden = string(runes[:permissionTextMax]), "Metin çok uzun, sonu burada yok."
	}
	return ask
}

// chatAskPrefix AgentShell'in çalıştırdığı sohbetin isteğini kancadan gelenden ayırır; ardından sohbet ve istek kimliği gelir.
const chatAskPrefix = "chat_"

// chatAsks AgentShell'in çalıştırdığı sohbetin bekleyen izinleridir. Kaydı süreçtedir: cevaplanan ya da geri çekilen istek kendiliğinden düşer.
// Çalışacağı klasör yazılmaz: istek onu bildirmez, sohbetin son bilinen klasörü de bir alt ajanınki olabilir.
func (m *Manager) chatAsks(sessionID string, secrets func() []string) (out []PermissionAsk) {
	sources := m.chatSources.Load()
	if sources == nil || sources.Asks == nil {
		return nil
	}
	for _, item := range sources.Asks(sessionID) {
		ask := newPermissionAsk(chatAskPrefix+sessionID+"_"+item.ID, item.Tool, item.Input, "", secrets())
		ask.Helper, ask.at = item.Helper, item.At
		out = append(out, *ask)
	}
	return out
}

// chatAsk kimliği verilen isteğin sohbetini ve süreçteki kaydını bulur; kancadan gelen istekte found false olur.
func (m *Manager) chatAsk(id string) (sessionID string, ask domain.ChatAsk, found bool) {
	rest, ours := strings.CutPrefix(id, chatAskPrefix)
	sessionID, requestID, _ := strings.Cut(rest, "_")
	sources := m.chatSources.Load()
	if !ours || sources == nil || sources.Asks == nil {
		return "", ask, false
	}
	asks := sources.Asks(sessionID)
	i := slices.IndexFunc(asks, func(item domain.ChatAsk) bool { return item.ID == requestID })
	if i < 0 {
		return "", ask, false
	}
	return sessionID, asks[i], true
}

// toolInput girdiyi çözer; sayılar yazıldığı gibi kalır, büyük kimlikler yuvarlanmaz.
func toolInput(raw json.RawMessage) (input any) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	_ = dec.Decode(&input)
	return input
}

// visible yazının yönünü değiştiren ya da görünmeyen karakterleri kodlarıyla gösterir: ekranda okunan, çalışacak olanla aynı olsun.
func visible(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			fmt.Fprintf(&b, "\\u%04x", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// permissionText aracın girdisini kullanıcının okuyacağı hâle getirir: komutsa komutun kendisi ve yanındaki ayarlar, değilse girdinin tamamı.
func permissionText(tool string, input any) (note, text, extra string) {
	fields, _ := input.(map[string]any)
	rest := maps.Clone(fields)
	// description yalnız Bash'te açıklamadır; başka araçta yazılacak içeriktir ve metinde kalır.
	command, _ := fields["command"].(string)
	if tool == "Bash" {
		note, _ = fields["description"].(string)
		delete(rest, "description")
	}
	if command != "" && (tool == "Bash" || len(rest) == 1) {
		delete(rest, "command")
		settings := make([]string, 0, len(rest))
		for _, name := range slices.Sorted(maps.Keys(rest)) {
			settings = append(settings, name+": "+encodeInput(rest[name], ""))
		}
		return note, command, strings.Join(settings, ", ")
	}
	return note, encodeInput(rest, "  "), ""
}

func encodeInput(value any, indent string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	_ = enc.Encode(value)
	return strings.TrimSpace(b.String())
}

// dropPermissions cevabı başka yerden gelmiş istekleri düşürür; bekleyen kancalar kararsız döner.
func (m *Manager) dropPermissions(match func(*PermissionAsk) bool) {
	taken := m.permissions.take(match)
	for _, ask := range taken {
		close(ask.answer)
	}
	if len(taken) > 0 {
		m.publishLounge(0)
	}
}

// NotePermissionEvent sohbetin olayından hangi isteğin kapandığını çıkarır: aracı çalışan ya da turu biten istek artık beklemiyordur. Ana sohbetin turu biterken
// arka plandaki alt ajanın penceresi açık kalır, onun isteği durur.
func (m *Manager) NotePermissionEvent(h agents.HookInput) {
	switch h.HookEventName {
	case "PostToolUse", "PostToolUseFailure":
		if m.HasDenied(h.SessionID) {
			m.permissions.dropDenied(deniedFrom(h).same)
		}
		if !m.permissions.waiting(h.SessionID) {
			return
		}
		input, found := toolInput(h.ToolInput), false
		m.dropPermissions(func(ask *PermissionAsk) bool {
			if found || ask.sessionID != h.SessionID || ask.agentID != h.AgentID || ask.Tool != h.ToolName || !reflect.DeepEqual(ask.input, input) {
				return false
			}
			found = true
			return true
		})
	case "Stop", "SubagentStop", "UserPromptSubmit", "SessionStart", "SessionEnd":
		// Konuşma tur ortasında sıkıştırılınca da SessionStart gelir; hiçbir şey bitmemiştir. Kimliği olmayan SubagentStop ana sohbetin sayılmaz.
		if h.Source == "compact" || h.HookEventName == "SubagentStop" && h.AgentID == "" {
			return
		}
		whole := h.HookEventName == "SessionStart" || h.HookEventName == "SessionEnd"
		ends := func(sessionID, agentID string) bool {
			return sessionID == h.SessionID && (whole || agentID == h.AgentID)
		}
		m.dropPermissions(func(ask *PermissionAsk) bool { return ends(ask.sessionID, ask.agentID) })
		// Tur bitince eski ret unutulur: kullanıcı sohbete izin yazdıysa kontrol onu görür ve ayrıca sorulmaz.
		m.permissions.dropDenied(func(call *deniedCall) bool { return ends(call.sessionID, call.agentID) })
	}
}

// permissionAsks sohbetin hâlâ bekleyen istekleridir. Kendi penceresinde reddedilen istek olay üretmez; konuşma dosyasında sonucu yazılınca düşer.
func (m *Manager) permissionAsks(sessionID string) []PermissionAsk {
	m.permissions.mu.Lock()
	var mine []*PermissionAsk
	for _, ask := range m.permissions.asks {
		if ask.sessionID == sessionID {
			mine = append(mine, ask)
		}
	}
	m.permissions.mu.Unlock()
	var out []PermissionAsk
	open := map[string][]string{}
	for _, ask := range mine {
		if time.Since(ask.at) > permissionSettle {
			names, read := open[ask.agentID]
			if !read {
				var err error
				if names, err = agents.UnfinishedTools(ask.transcript, ask.agentID); err != nil {
					names = []string{ask.Tool} // dosya okunamıyor: istek durur
				} else {
					open[ask.agentID] = names
				}
			}
			if !slices.Contains(names, ask.Tool) {
				m.dropPermissions(func(other *PermissionAsk) bool { return other == ask })
				continue
			}
		}
		out = append(out, *ask)
	}
	return out
}

// PermissionText bekleyen isteğin maskesiz tam metnidir.
func (m *Manager) PermissionText(id string) (string, error) {
	if _, ask, found := m.chatAsk(id); found {
		_, text, _ := permissionText(ask.Tool, toolInput(ask.Input))
		return visible(text), nil
	}
	m.permissions.mu.Lock()
	i := slices.IndexFunc(m.permissions.asks, func(ask *PermissionAsk) bool { return ask.ID == id })
	if i < 0 {
		m.permissions.mu.Unlock()
		return "", ErrPermissionGone
	}
	text := m.permissions.asks[i].full
	m.permissions.mu.Unlock()
	return visible(text), nil
}

// DecidePermission kullanıcının paneldeki cevabını bekleyen kancaya ya da AgentShell'in çalıştırdığı sohbete iletir.
func (m *Manager) DecidePermission(ctx context.Context, id string, allow bool) error {
	if sessionID, ask, found := m.chatAsk(id); found {
		err := m.chatSources.Load().Answer(ctx, sessionID, ask.ID, allow)
		m.publishLounge(0)
		if _, _, waiting := m.chatAsk(id); err != nil && !waiting {
			return ErrPermissionGone // aynı anda sohbetin sayfasından cevaplandı ya da tur durduruldu
		}
		return err
	}
	taken := m.permissions.take(func(ask *PermissionAsk) bool { return ask.ID == id })
	if len(taken) == 0 {
		return ErrPermissionGone
	}
	ask := taken[0]
	ask.answer <- allow
	if !m.permissions.waiting(ask.sessionID) {
		m.SetChatState(ctx, ask.sessionID, domain.AgentWorking)
	}
	m.publishLounge(0)
	return nil
}

// BrowserCode anahtarın kullanıcıya gösterilen kısa kodudur; panel aynı kodu gösterir (web/src/api/browserKey.ts), kullanıcı ikisini karşılaştırır.
func BrowserCode(key string) string {
	sum := sha256.Sum256([]byte(key))
	return strings.ToUpper(hex.EncodeToString(sum[:3]))
}

const browserAskText = "Bu tarayıcı ajanlara izin verebilsin mi?\n\nKod: %s\n\nAgentShell panelinde az önce izin düğmesine bastıysan ve orada aynı kod yazıyorsa Evet de. Değilse bir program senin yerine izin vermeye çalışıyor olabilir, Hayır de."

const browserAskScript = `on run argv
tell current application to activate
return button returned of (display dialog (item 1 of argv) with title "AgentShell" buttons {"Hayır", "Evet"} default button "Hayır" with icon caution giving up after 90)
end run`

// TrustBrowser tarayıcının anahtarını, kullanıcı Mac'te açılan pencerede Evet derse kaydeder. Soru HTTP'den değil ekrandan cevaplanır: panele istek
// atabilen bir program kendini tanıtamaz.
func (m *Manager) TrustBrowser(ctx context.Context, key string) error {
	if !m.permissions.asking.CompareAndSwap(false, true) {
		return ErrBrowserAsking
	}
	defer m.permissions.asking.Store(false)
	confirm := m.cfg.Confirm
	if confirm == nil {
		confirm = askOnMac
	}
	ctx, cancel := context.WithTimeout(ctx, browserAskTimeout)
	defer cancel()
	if !confirm(ctx, fmt.Sprintf(browserAskText, BrowserCode(key))) {
		return ErrBrowserRefused
	}
	return m.store.TrustBrowser(ctx, key)
}

func askOnMac(ctx context.Context, text string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", browserAskScript, "--", text).Output()
	return err == nil && strings.TrimSpace(string(out)) == "Evet"
}
