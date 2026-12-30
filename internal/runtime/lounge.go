package runtime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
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
	sharedRepoWindow     = 2 * time.Hour
	itemUpdateMerge      = 15 * time.Minute
)

var (
	// ErrLoungeInvalid mesajın biçimi geçersizdir.
	ErrLoungeInvalid = errors.New("geçersiz mesaj")
	// ErrLoungeBusy bir dakikadaki ajan mesajı sınırı dolmuştur.
	ErrLoungeBusy = errors.New("Meydan'a son bir dakikada çok fazla mesaj yazıldı, biraz bekle")
)

// loungeEventKinds Meydan'a kendiliğinden düşen önemli adımlardır.
var loungeEventKinds = map[string]bool{"mr": true, "tag": true, "deploy": true, "jira_transition": true, domain.EventKindItemUpdate: true}

// LoungeMember etkin bir ajanı ve ne üzerinde çalıştığını gösterir.
type LoungeMember struct {
	SessionID  string    `json:"session_id"`
	Nickname   string    `json:"nickname"`
	Title      string    `json:"title,omitempty"`
	WorkItem   string    `json:"work_item,omitempty"`
	Repo       string    `json:"repo,omitempty"`
	Branch     string    `json:"branch,omitempty"`
	State      string    `json:"state"`
	StateSince time.Time `json:"state_since"`
	// SharesRepo son iki saatte aynı klasöre yazan diğer etkin ajanlardır: birbirlerinin değişikliğini ezebilirler.
	SharesRepo  []string  `json:"shares_repo,omitempty"`
	LastEventAt time.Time `json:"last_event_at"`
	// Background sohbetin bir pencerede değil, AgentShell'de arka planda çalıştığını söyler.
	Background bool `json:"background,omitempty"`
	// App sohbetin açık olduğu, kapalıysa açılacağı uygulamadır; panelde ya da arka planda çalışanda boştur.
	App string `json:"app,omitempty"`
	// Activity çalışan sohbetin o an koşturduğu araçtır; araç koşmuyorsa (düşünüyor, yazıyor) boştur.
	Activity *ToolUse `json:"activity,omitempty"`
	// Approval yalnız izin bekleyen sohbette doludur.
	Approval *ApprovalAsk `json:"approval,omitempty"`
}

// ToolUse bir araç çağrısının adı ve maskelenmiş kısa anlatımıdır.
type ToolUse struct {
	Tool   string `json:"tool,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// ApprovalAsk sohbetin hangi araç için izin beklediği ve iznin nerede verileceğidir.
type ApprovalAsk struct {
	ToolUse
	// Place web (panelden açılan sohbet), vscode, desktop ya da boştur (terminal).
	Place string `json:"place,omitempty"`
	// Requests panelden cevaplanabilen isteklerdir; boşsa izin yalnız Place'te verilir.
	Requests []PermissionAsk `json:"requests,omitempty"`
}

const toolDetailMax = 200

func toolUse(tool, detail string, secrets []string) ToolUse {
	return ToolUse{Tool: tool, Detail: cutNotice(agents.RedactText(detail, secrets), toolDetailMax)}
}

func approvalAsk(session domain.AgentSession, app string, secrets []string) *ApprovalAsk {
	tool, detail := agents.PendingTool(session.TranscriptPath)
	ask := &ApprovalAsk{ToolUse: toolUse(tool, detail, secrets)}
	if session.WebRun {
		ask.Place = "web"
	} else if app != domain.AppTerminal {
		ask.Place = app
	}
	return ask
}

func (m *Manager) publishLounge(id int64) {
	if m.bus != nil {
		m.bus.Publish(events.Event{Type: "lounge", Data: map[string]any{"id": id}})
	}
}

// librarySecrets ortam kütüphanesindeki gizli değerlerdir (maskeleme için).
func (m *Manager) librarySecrets(ctx context.Context) []string {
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
	return secrets
}

// maskUserText kullanıcının yazdığını maskeler, sonuna eklenen dosyaları denetler. Dosya yolu maskelenmez (uzun bir klasör adı anahtara benzeyebilir);
// biçimini SplitFileLines denetler.
func (m *Manager) maskUserText(text string, secrets []string) (string, error) {
	written, files := domain.SplitFileLines(text, m.FilesDir())
	if len(files) > domain.MaxFileLines {
		return "", errors.Join(ErrLoungeInvalid, fmt.Errorf("bir mesaja en çok %d dosya eklenir", domain.MaxFileLines))
	}
	return strings.TrimSpace(strings.Join(append([]string{agents.RedactText(written, secrets)}, files...), "\n")), nil
}

// PostLounge mesajı denetleyip yazar. Ajan mesajının sahibi burada bilinmez; aynı çağrının PostToolUse olayı bağlar (bindLoungePost).
// Kullanıcı mesajında msg.Targets panelde tıklanan sohbetlerdir; yalnız aynı adlıları ayırmak için kullanılır.
func (m *Manager) PostLounge(ctx context.Context, msg domain.LoungeMessage) (int64, error) {
	posted, err := m.PostLoungePage(ctx, msg, nil)
	return posted.ID, err
}

// PostLoungePage mesajı, varsa eklediği ya da güncellediği sayfayla birlikte yazar.
func (m *Manager) PostLoungePage(ctx context.Context, msg domain.LoungeMessage, page *domain.LoungePageInput) (domain.LoungeMessage, error) {
	msg.Text = strings.TrimSpace(msg.Text)
	if msg.Text == "" {
		return msg, errors.Join(ErrLoungeInvalid, errors.New("text boş olamaz"))
	}
	if msg.Kind != domain.LoungeKindUser && utf8.RuneCountInString(msg.Text) > domain.LoungeMaxText {
		return msg, errors.Join(ErrLoungeInvalid, fmt.Errorf("text en çok %d karakter olabilir", domain.LoungeMaxText))
	}
	msg.WorkItem = domain.NormalizeWorkItemKey(msg.WorkItem)
	if msg.WorkItem != "" && !domain.ValidWorkItemKey(msg.WorkItem) {
		return msg, errors.Join(ErrLoungeInvalid, ErrInvalidWorkItemKey)
	}
	if msg.Nickname != "" {
		if err := domain.ValidateNickname(msg.Nickname); err != nil {
			return msg, errors.Join(ErrLoungeInvalid, err)
		}
	}
	if page != nil {
		if err := page.Clean(); err != nil {
			return msg, errors.Join(ErrLoungeInvalid, err)
		}
	}
	secrets := m.librarySecrets(ctx)
	if msg.Question != nil {
		options, err := domain.CleanQuestionOptions(msg.Question.Options)
		if err != nil {
			return msg, errors.Join(ErrLoungeInvalid, err)
		}
		for i := range options {
			options[i] = agents.RedactText(options[i], secrets)
		}
		say, err := domain.CleanSayInChat(msg.Question.SayInChat)
		if err != nil {
			return msg, errors.Join(ErrLoungeInvalid, err)
		}
		msg.Question = &domain.LoungeQuestion{Options: options, Status: domain.QuestionOpen, SayInChat: agents.RedactText(say, secrets)}
	}
	if msg.Kind == domain.LoungeKindUser { // dosyayı yalnız panel ekler
		text, err := m.maskUserText(msg.Text, secrets)
		if err != nil {
			return msg, err
		}
		msg.Text = text
	} else {
		msg.Text = agents.RedactText(msg.Text, secrets)
	}
	msg.At = time.Now()
	if msg.Kind == domain.LoungeKindAgent {
		minuteAgo := msg.At.Add(-time.Minute)
		if n, err := m.store.LoungePostCount(ctx, minuteAgo); err != nil {
			return msg, err
		} else if n >= loungePostsPerMinute {
			return msg, ErrLoungeBusy
		}
	}
	if msg.Kind == domain.LoungeKindUser {
		targets, err := m.loungeTargets(ctx, msg.Text, msg.Targets)
		if err != nil {
			return msg, err
		}
		if msg.ReplyTo > 0 {
			// Yanıt her zaman yazarına da gider; metinde başkasına seslenilmesi onu dışarıda bırakmaz.
			if parent, parentErr := m.store.LoungeMessage(ctx, msg.ReplyTo); parentErr == nil && parent.SessionID != "" && !slices.Contains(targets, parent.SessionID) {
				if _, watcher := domain.WatcherOf(parent.SessionID); !watcher { // nöbetçinin uyandırılacak sohbeti yoktur
					targets = append(targets, parent.SessionID)
				}
			}
		}
		msg.Targets = targets
	}
	if page != nil {
		page.Title, page.Content = agents.RedactText(page.Title, secrets), agents.RedactText(page.Content, secrets)
		id, version, err := m.store.SaveLoungePage(ctx, *page, msg.WorkItem, msg.Nickname, msg.At)
		if err != nil {
			return msg, err
		}
		msg.Page = &domain.LoungePageRef{ID: id, Version: version}
	}
	if err := m.store.AddLoungeMessage(ctx, &msg); err != nil {
		return msg, err
	}
	if msg.Kind == domain.LoungeKindUser {
		m.noteUserMessage(msg.ID)
		m.wakeTargets(msg)
	}
	m.publishLounge(msg.ID)
	return msg, nil
}

// bindLoungePost post_to_lounge çağrısının yazdığı mesajı çağıran sohbete bağlar ve takma adını kesinleştirir. Takipte olmayan sohbette de çalışır:
// mesajı sohbetin kendisi yazdı; saklanan tek şey oturum kimliği ve takma addır.
func (m *Manager) bindLoungePost(h agents.HookInput) {
	id, wanted, ok := agents.LoungePost(h)
	if !ok {
		return
	}
	if h.AgentID != "" {
		wanted = "" // alt ajan, ana sohbetin takma adını değiştiremez
	}
	m.bindLounge(context.Background(), id, h.SessionID, wanted, true)
}

// ClaimLoungePost komut satırından yazılan mesajı, komutun çalıştığı sohbete bağlar. Kimliği komut bildirir (Claude Code'un ortam değişkeni); yalnız takipteki
// bir sohbet kabul edilir. Kanca aynı mesajı sonra da görse değişen bir şey olmaz: ilk bağ kalır.
// guessItem false ise maddesi verilmemiş mesaja sohbetin maddesi yazılmaz.
func (m *Manager) ClaimLoungePost(ctx context.Context, id int64, sessionID string, guessItem bool) {
	if m.agent.isTracked(sessionID) {
		m.bindLounge(ctx, id, sessionID, "", guessItem)
	} else if w, ok := m.activeWatcher(sessionID); ok {
		m.bindLounge(ctx, id, sessionID, strings.ReplaceAll(w.Title, " ", "_")+"_nöbetçisi", false)
	}
}

func (m *Manager) bindLounge(ctx context.Context, id int64, sessionID, wanted string, guessItem bool) {
	workItem := ""
	if session, err := m.store.AgentSession(ctx, sessionID); err == nil && guessItem {
		workItem = session.WorkItem
	}
	// Ad bağdan önce kesinleşir: başkasının adı bir an bile doğrulanmış görünmez.
	if _, err := m.store.LoungeNickname(ctx, sessionID, wanted); err != nil {
		return
	}
	if m.store.BindLoungeMessage(ctx, id, sessionID, workItem) != nil {
		return
	}
	// Yineleme yalnız sahibi bilinince aranır: iki ajan aynı anda "Tamam." yazabilir.
	if dropped, _ := m.store.DropRepeatedLoungePost(ctx, id, sessionID, time.Now().Add(-time.Minute)); !dropped {
		m.notifyAnswer(ctx, id)
		m.settleQuestion(ctx, id)
	}
	m.publishLounge(id)
}

// notifyAnswer ajanın kullanıcı mesajına verdiği cevabı bildirir.
func (m *Manager) notifyAnswer(ctx context.Context, id int64) {
	msg, err := m.store.LoungeMessage(ctx, id)
	if err == nil && msg.AnswersUser {
		m.notifyUser(msg.Nickname+" cevap verdi", msg.Text, fmt.Sprintf("/lounge?message=%d", id))
	}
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
	if version, _ := cls.Refs["version"].(string); cls.Kind == "deploy" && version != "" {
		msg.Text += " · " + version
	}
	if cls.Kind == domain.EventKindItemUpdate {
		if msg.Text = m.itemUpdateLine(ctx, cls); msg.Text == "" {
			return
		}
		_ = m.store.ReplaceLoungeEvent(ctx, session.ID, cls.Kind, msg.WorkItem, at.Add(-itemUpdateMerge))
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
	case "jira_transition", domain.EventKindItemUpdate:
		return true // her başarılı geçiş ayrı bir iştir; özet madde anahtarını taşımayabilir
	}
	exists, err := m.store.LoungeEventExists(ctx, sessionID, cls.Kind, summary, dayAgo)
	return err == nil && !exists
}

// LoungeMembers takipteki, bitmemiş ve uykuda olmayan sohbetleri takma adlarıyla döner; en son hareket eden önce.
func (m *Manager) LoungeMembers(ctx context.Context) ([]LoungeMember, error) {
	return m.loungeMembers(ctx, false)
}

// loungeMembers waiting doğruysa yalnız izin bekleyenleri verir; öbürlerinin ayrıntısı okunmaz.
func (m *Manager) loungeMembers(ctx context.Context, waiting bool) ([]LoungeMember, error) {
	sessions, err := m.store.AgentSessions(ctx, store.AgentSessionFilter{Limit: loungeMemberLimit})
	if err != nil {
		return nil, err
	}
	appOf, now, out := m.ChatApps(ctx), time.Now(), []LoungeMember{}
	secrets := sync.OnceValue(func() []string { return m.librarySecrets(ctx) })
	writers := map[string][]int{}
	for _, session := range sessions {
		state, since := domain.EffectiveAgentState(session, now), session.StateSince
		// Arka plandaki alt ajanın izin penceresi ana sohbet boştayken de kullanıcıyı bekler.
		asks := append(m.permissionAsks(session.ID), m.chatAsks(session.ID, secrets)...)
		if len(asks) > 0 {
			state, since = domain.AgentNeedsApproval, asks[0].at
		}
		if state == domain.AgentDormant || state == domain.AgentEnded || (waiting && state != domain.AgentNeedsApproval) {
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
			Repo: repoName(session.RepoRoot), Branch: session.Branch, State: state, StateSince: since, LastEventAt: session.LastEventAt, App: appOf(session)})
		if sources := m.chatSources.Load(); sources != nil && sources.Running != nil {
			out[len(out)-1].Background = sources.Running(session.ID)
		}
		if state == domain.AgentWorking {
			if tool, detail := agents.RunningTool(session.TranscriptPath); tool != "" {
				use := toolUse(tool, detail, secrets())
				out[len(out)-1].Activity = &use
			}
		}
		if state == domain.AgentNeedsApproval {
			out[len(out)-1].Approval = approvalAsk(session, out[len(out)-1].App, secrets())
			out[len(out)-1].Approval.Requests = asks
		}
		full, loadErr := m.store.AgentSession(ctx, session.ID)
		if loadErr != nil {
			continue
		}
		for _, repo := range full.Repos {
			if repo.WroteAt != nil && now.Sub(*repo.WroteAt) < sharedRepoWindow {
				writers[repo.RepoRoot] = append(writers[repo.RepoRoot], len(out)-1)
			}
		}
	}
	for _, indexes := range writers {
		for _, i := range indexes {
			for _, k := range indexes {
				if k != i && !slices.Contains(out[i].SharesRepo, out[k].Nickname) {
					out[i].SharesRepo = append(out[i].SharesRepo, out[k].Nickname)
				}
			}
			slices.Sort(out[i].SharesRepo)
		}
	}
	return out, nil
}

func repoName(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Base(root)
}
