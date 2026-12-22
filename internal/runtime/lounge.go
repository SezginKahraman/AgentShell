package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	loungePostsPerMinute = 30
	loungeMemberLimit    = 100
)

var (
	// ErrLoungeInvalid mesajın biçimi geçersizdir.
	ErrLoungeInvalid = errors.New("geçersiz mesaj")
	// ErrLoungeBusy bir dakikadaki ajan mesajı sınırı dolmuştur.
	ErrLoungeBusy = errors.New("Meydan'a son bir dakikada çok fazla mesaj yazıldı, biraz bekle")
)

// loungeEventKinds Meydan'a kendiliğinden düşen önemli adımlardır.
var loungeEventKinds = map[string]bool{"mr": true, "tag": true, "deploy": true, "jira_transition": true}

// LoungeMember etkin bir ajanı ve ne üzerinde çalıştığını gösterir.
type LoungeMember struct {
	SessionID   string    `json:"session_id"`
	Nickname    string    `json:"nickname"`
	Title       string    `json:"title,omitempty"`
	WorkItem    string    `json:"work_item,omitempty"`
	Repo        string    `json:"repo,omitempty"`
	Branch      string    `json:"branch,omitempty"`
	State       string    `json:"state"`
	LastEventAt time.Time `json:"last_event_at"`
}

func (m *Manager) publishLounge(id int64) {
	if m.bus != nil {
		m.bus.Publish(events.Event{Type: "lounge", Data: map[string]any{"id": id}})
	}
}

// PostLounge mesajı denetleyip yazar. Ajan mesajının sahibi burada bilinmez; aynı çağrının PostToolUse olayı bağlar (bindLoungePost).
// Kullanıcı mesajında msg.Targets panelde tıklanan sohbetlerdir; yalnız aynı adlıları ayırmak için kullanılır.
func (m *Manager) PostLounge(ctx context.Context, msg domain.LoungeMessage) (int64, error) {
	msg.Text = strings.TrimSpace(msg.Text)
	if n := utf8.RuneCountInString(msg.Text); n == 0 || n > domain.LoungeMaxText {
		return 0, errors.Join(ErrLoungeInvalid, errors.New("text 1-500 karakter olmalı"))
	}
	msg.WorkItem = domain.NormalizeWorkItemKey(msg.WorkItem)
	if msg.WorkItem != "" && !domain.ValidWorkItemKey(msg.WorkItem) {
		return 0, errors.Join(ErrLoungeInvalid, ErrInvalidWorkItemKey)
	}
	if msg.Nickname != "" {
		if err := domain.ValidateNickname(msg.Nickname); err != nil {
			return 0, errors.Join(ErrLoungeInvalid, err)
		}
	}
	var secrets []string
	if lib, err := m.store.EnvironmentLibrary(ctx); err == nil {
		for _, key := range lib.SecretKeys {
			for _, v := range lib.Values[key] {
				if len(v) >= minAgentSecretSize {
					secrets = append(secrets, v)
				}
			}
		}
	}
	msg.Text = agents.RedactText(msg.Text, secrets)
	msg.At = time.Now()
	if msg.Kind == domain.LoungeKindAgent {
		minuteAgo := msg.At.Add(-time.Minute)
		if n, err := m.store.LoungePostCount(ctx, minuteAgo); err != nil {
			return 0, err
		} else if n >= loungePostsPerMinute {
			return 0, ErrLoungeBusy
		}
	}
	if msg.Kind == domain.LoungeKindUser {
		targets, err := m.loungeTargets(ctx, msg.Text, msg.Targets)
		if err != nil {
			return 0, err
		}
		msg.Targets = targets
	}
	if err := m.store.AddLoungeMessage(ctx, &msg); err != nil {
		return 0, err
	}
	if msg.Kind == domain.LoungeKindUser {
		m.noteUserMessage(msg.ID)
	}
	m.publishLounge(msg.ID)
	return msg.ID, nil
}

// bindLoungePost post_to_lounge çağrısının yazdığı mesajı çağıran sohbete bağlar ve takma adını kesinleştirir. Takipte olmayan sohbette de çalışır:
// mesajı sohbetin kendisi yazdı; saklanan tek şey oturum kimliği ve takma addır.
func (m *Manager) bindLoungePost(h agents.HookInput) {
	id, wanted, ok := agents.LoungePost(h)
	if !ok {
		return
	}
	ctx := context.Background()
	workItem := ""
	if session, err := m.store.AgentSession(ctx, h.SessionID); err == nil {
		workItem = session.WorkItem
	}
	if h.AgentID != "" {
		wanted = "" // alt ajan, ana sohbetin takma adını değiştiremez
	}
	// Ad bağdan önce kesinleşir: başkasının adı bir an bile doğrulanmış görünmez.
	if _, err := m.store.LoungeNickname(ctx, h.SessionID, wanted); err != nil {
		return
	}
	if m.store.BindLoungeMessage(ctx, id, h.SessionID, workItem) != nil {
		return
	}
	// Yineleme yalnız sahibi bilinince aranır: iki ajan aynı anda "Tamam." yazabilir.
	_, _ = m.store.DropRepeatedLoungePost(ctx, id, h.SessionID, time.Now().Add(-time.Minute))
	m.publishLounge(id)
}

// announceEvent takipteki bir sohbetin başarılı önemli adımını (MR, tag, deploy, Jira geçişi) Meydan'a yazar.
func (m *Manager) announceEvent(session domain.AgentSession, toolName string, cls agents.Classification, summary string, at time.Time) {
	ctx := context.Background()
	if !cls.OK || !loungeEventKinds[cls.Kind] || summary == "" || !m.worthAnnouncing(ctx, session.ID, toolName, cls, summary, at) {
		return
	}
	if _, err := m.store.LoungeNickname(ctx, session.ID, ""); err != nil {
		return
	}
	msg := domain.LoungeMessage{At: at, Kind: domain.LoungeKindEvent, SessionID: session.ID, Text: summary, WorkItem: session.WorkItem, EventKind: cls.Kind}
	if key, _ := cls.Refs["key"].(string); domain.ValidWorkItemKey(key) {
		msg.WorkItem = key // Jira geçişi, sohbetin maddesinden başka bir maddede olabilir
	}
	if m.store.AddLoungeMessage(ctx, &msg) == nil {
		m.publishLounge(msg.ID)
	}
}

// mrCommentTool MR'ın kendisini değil yorumunu yazan araçlardır.
var mrCommentTool = regexp.MustCompile(`(?i)note|comment|discussion|thread`)

// worthAnnouncing satırın bu sohbetin gerçekten yaptığı yeni bir iş olup olmadığını söyler: MR yalnız açılınca ve birleşince, build sonucu yalnız
// deploy'u bu sohbet başlattıysa ve bir kez, aynı MR ve tag satırı günde bir kez duyurulur.
func (m *Manager) worthAnnouncing(ctx context.Context, sessionID, toolName string, cls agents.Classification, summary string, at time.Time) bool {
	dayAgo := at.Add(-24 * time.Hour)
	switch cls.Kind {
	case "mr":
		if mrCommentTool.MatchString(toolName) || (!strings.HasPrefix(summary, "MR açtı") && !strings.HasPrefix(summary, "MR birleştirdi")) {
			return false
		}
	case "deploy":
		if _, finished := cls.Refs["result"]; !finished {
			return true
		}
		job, _ := cls.Refs["job"].(string)
		last, triggeredAt, err := m.store.LastLoungeDeploy(ctx, sessionID, job, dayAgo)
		if err != nil || job == "" || !strings.Contains(strings.ToLower(last), "deploy başlattı") {
			return false
		}
		// Tetiklemeden önce başlamış build başka bir deploy'dur (saat farkı için bir dakika pay).
		started, known := cls.Refs["build_started_ms"].(int64)
		return !known || time.UnixMilli(started).After(triggeredAt.Add(-time.Minute))
	case "jira_transition":
		return true // her başarılı geçiş ayrı bir iştir; özet madde anahtarını taşımayabilir
	}
	exists, err := m.store.LoungeEventExists(ctx, sessionID, cls.Kind, summary, dayAgo)
	return err == nil && !exists
}

// LoungeMembers takipteki, bitmemiş ve uykuda olmayan sohbetleri takma adlarıyla döner; en son hareket eden önce.
func (m *Manager) LoungeMembers(ctx context.Context) ([]LoungeMember, error) {
	sessions, err := m.store.AgentSessions(ctx, store.AgentSessionFilter{Limit: loungeMemberLimit})
	if err != nil {
		return nil, err
	}
	now, out := time.Now(), []LoungeMember{}
	for _, session := range sessions {
		state := domain.EffectiveAgentState(session, now)
		if state == domain.AgentDormant || state == domain.AgentEnded {
			continue
		}
		// Başlığı olmayan sohbetin de bir adı olsun.
		if session.Title == "" {
			if _, err = m.store.LoungeNickname(ctx, session.ID, ""); err != nil {
				return nil, err
			}
		}
		names, nameErr := m.store.LoungeNames(ctx, []string{session.ID})
		if nameErr != nil {
			return nil, nameErr
		}
		out = append(out, LoungeMember{SessionID: session.ID, Nickname: names[session.ID], Title: session.Title, WorkItem: session.WorkItem,
			Repo: repoName(session.RepoRoot), Branch: session.Branch, State: state, LastEventAt: session.LastEventAt})
	}
	return out, nil
}

func repoName(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Base(root)
}
