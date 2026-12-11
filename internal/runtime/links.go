package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/workitems"
)

// ErrInvalidWorkItemKey açık bağ için verilen anahtar Jira anahtarı biçiminde değilse döner.
var ErrInvalidWorkItemKey = errors.New("work item key must look like HOT-123")

var explicitKeyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]+-\d+$`)

// normalizeWorkItemKey ajanın yazdığı anahtarı doğrulamadan önce düzeltir: kenar boşlukları atılır, harfler büyütülür ("hot-123" -> "HOT-123").
func normalizeWorkItemKey(key string) string { return strings.ToUpper(strings.TrimSpace(key)) }

// maxWorkItemKeyLength bir madde anahtarının toplam en çok uzunluğudur (gerçek anahtarlar ~10 karakterdir; dev rakam dizileri anahtar sayılmasın).
const maxWorkItemKeyLength = 32

// ValidWorkItemKey anahtarın Jira biçiminde (HOT-123) ve en çok 32 karakter olup olmadığını söyler; API, MCP aracı ve ajan girdisini doğrulayan her yer aynı kuralı kullanır.
func ValidWorkItemKey(key string) bool {
	return len(key) <= maxWorkItemKeyLength && explicitKeyPattern.MatchString(key)
}

// mentionWindow Jira okumalarının "mention" bağı için sayıldığı süredir.
const mentionWindow = time.Hour

// wroteRepo çağrının YAZDIĞI repoyu döner (yoksa nil): Edit, Write ve NotebookEdit için dosyanın bulunduğu repo; Bash ve AgentShell
// run için depoyu değiştiren bir git komutu (commit, push, checkout, switch, merge, rebase, cherry-pick, tag, worktree add) ya da
// MR açma, çözülen repoda (yoksa oturumun cwd reposunda). Okuma, arama, cd ve git status yazma değildir.
func wroteRepo(h agents.HookInput, cls agents.Classification, focus, cwdRepo *agents.GitFacts) *agents.GitFacts {
	switch h.ToolName {
	case "Edit", "Write", "NotebookEdit":
		return focus // dosyanın repoda olması gerekir: cwd reposuna düşülmez
	}
	// commit, push ve tag türleri komut satırı kuralından türer; tırnak içindeki "git commit" metni yazma sayılmasın diye
	// komut satırı kendi başına (bölüm başı eşleşmesiyle) denetlenir. MR açmak (glab/gh ya da MCP aracı) ayrıca yazma sayılır.
	if !agents.IsGitWriteCommand(commandOf(h)) && cls.Kind != domain.EventKindMR {
		return nil
	}
	if focus != nil {
		return focus
	}
	return cwdRepo
}

// commandOf Bash ve AgentShell run çağrısının komut satırını döner; diğer araçlarda boştur.
func commandOf(h agents.HookInput) string {
	if h.ToolName != "Bash" && !(strings.HasPrefix(h.ToolName, "mcp__") && strings.Contains(h.ToolName, "agentshell") && strings.HasSuffix(h.ToolName, "__run")) {
		return ""
	}
	var input struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(h.ToolInput, &input)
	return input.Command
}

// rememberCommit oturumun son commit mesajını bellekte tutar (bağ çözücünün "commit" kaynağı).
func (a *agentIngest) rememberCommit(sessionID string, cls agents.Classification) {
	if msg, _ := cls.Refs["message"].(string); msg != "" {
		a.linkMu.Lock()
		a.commitMsg[sessionID] = msg
		a.linkMu.Unlock()
	}
}

// recordJiraRead oturumun bir Jira anahtarını okuduğunu ya da geçiş yaptığını kaydeder; son bir saatteki en çok okunan anahtar
// zayıf bir "mention" bağı olur. Görev 18'in Jira ayrıştırıcısı bu tohumu besler.
func (a *agentIngest) recordJiraRead(sessionID, key string, at time.Time) {
	key = normalizeWorkItemKey(key)
	if !ValidWorkItemKey(key) {
		return // bozuk anahtar (ör. dev bir issue_key) kanıt olmaz
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if a.jiraReads[sessionID] == nil {
		a.jiraReads[sessionID] = map[string][]time.Time{}
	}
	a.jiraReads[sessionID][key] = append(a.jiraReads[sessionID][key], at)
}

// mentionsFor son bir saatteki okuma sayılarını ve son okuma zamanlarını döner; eski kayıtları atar. linkMu tutulurken çağrılır.
func (a *agentIngest) mentionsFor(sessionID string, now time.Time) (map[string]int, map[string]time.Time) {
	counts := map[string]int{}
	last := map[string]time.Time{}
	for key, times := range a.jiraReads[sessionID] {
		kept := times[:0]
		for _, at := range times {
			if now.Sub(at) < mentionWindow {
				kept = append(kept, at)
				if at.After(last[key]) {
					last[key] = at
				}
			}
		}
		if len(kept) == 0 {
			delete(a.jiraReads[sessionID], key)
			continue
		}
		a.jiraReads[sessionID][key] = kept
		counts[key] = len(kept)
	}
	return counts, last
}

func repoFacts(repos []domain.AgentSessionRepo) []workitems.RepoFact {
	out := make([]workitems.RepoFact, 0, len(repos))
	for _, r := range repos {
		fact := workitems.RepoFact{Root: r.RepoRoot, Branch: r.Branch, LastSeenAt: r.LastSeenAt}
		if r.Worktree {
			fact.WorktreeFolder = filepath.Base(r.RepoRoot)
		}
		if r.WroteAt != nil {
			fact.WroteAt = *r.WroteAt
		}
		out = append(out, fact)
	}
	return out
}

// recompute oturumun iş maddesi bağını yeniden hesaplar: anahtar değiştiyse yeni bağ açılır (önceki kapanır), yalnız kaynak değiştiyse açık bağın kaynağı güncellenir, sonuç boşsa
// (açık olmayan) bağ kapanır; session.work_item açık bağı yansıtır. Mevcut olaylar yeniden yazılmaz.
// Yalnız işçi goroutine'inden çağrılır (a.touched'a dokunur); farklı bir goroutine'den gelen SetExplicitWorkItem recomputeLocked kullanır.
func (a *agentIngest) recompute(ctx context.Context, session *domain.AgentSession, at time.Time) {
	a.ensureEvidence(ctx, session.ID, at)
	a.linkMu.Lock()
	changed := a.recomputeLocked(ctx, session, at)
	a.linkMu.Unlock()
	if changed {
		a.touched[session.ID] = true
	}
}

// ensureEvidence oturumun bellek kanıtını (son commit iletisi, son saatin Jira okumaları) kalıcı olaylardan, oturum başına bir kez kurar; böylece yeniden başlatma
// kanıtı silmez ve çözücü tek doğruluk kaynağı kalır. Okumaların bir saatlik penceresi olay zaman damgalarından işler. Veritabanı okumaları linkMu DIŞINDA yapılır
// (olayı çok olan bir oturumun okuması bağ hesabını ve SetExplicitWorkItem'ı bekletmesin); birleştirme kilit altında, yinelenmeye karşı güvenlidir
// (aynı oturum iki goroutine'den yüklenirse ikinci birleştirme bir şeyi ikilemez). Yalnız linkMu TUTULMAYAN yerlerden çağrılır.
func (a *agentIngest) ensureEvidence(ctx context.Context, sessionID string, now time.Time) {
	a.linkMu.Lock()
	loaded := a.evidenceLoaded[sessionID]
	a.linkMu.Unlock()
	if loaded {
		return
	}
	var hookErr error
	if a.evidenceReadHook != nil {
		hookErr = a.evidenceReadHook()
	}
	st := a.m.store
	message, err := st.SessionCommitMessage(ctx, sessionID)
	reads, readErr := st.SessionJiraReads(ctx, sessionID, now.Add(-mentionWindow))
	if hookErr != nil || err != nil || readErr != nil {
		return // geçici okuma hatası: yüklenmiş sayılmaz (recomputeLocked bellek kanıtlı bağları kapatmaz), bir sonraki hesapta yeniden denenir
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	a.evidenceLoaded[sessionID] = true
	// Bu süreçte zaten bellekte olan kanıt (daha yeni) ezilmez.
	if message != "" && a.commitMsg[sessionID] == "" {
		a.commitMsg[sessionID] = message
	}
	for _, read := range reads {
		if !ValidWorkItemKey(read.Key) {
			continue // bozuk anahtar kanıt sayılmaz
		}
		if a.jiraReads[sessionID] == nil {
			a.jiraReads[sessionID] = map[string][]time.Time{}
		}
		known := a.jiraReads[sessionID][read.Key]
		if !slices.ContainsFunc(known, read.At.Equal) {
			a.jiraReads[sessionID][read.Key] = append(known, read.At)
		}
	}
}

// volatileLinkSource bağın kanıtının yalnız süreç belleğinde (son commit iletisi, son saatin Jira okumaları) durduğu kaynakları söyler.
func volatileLinkSource(source string) bool {
	return source == domain.LinkSourceCommit || source == domain.LinkSourceMention
}

// recomputeLocked linkMu tutulurken çağrılır; session.work_item değiştiyse true döner.
func (a *agentIngest) recomputeLocked(ctx context.Context, session *domain.AgentSession, at time.Time) bool {
	st := a.m.store
	full, err := st.AgentSession(ctx, session.ID)
	if err != nil {
		return false
	}
	current, linkErr := st.CurrentWorkItemLink(ctx, session.ID)
	explicit := ""
	if linkErr == nil && current.Source == domain.LinkSourceExplicit {
		explicit = current.Key
	}
	counts, last := a.mentionsFor(session.ID, at)
	key, source := workitems.Resolve(workitems.ResolveInput{
		Explicit: explicit, Title: session.Title, Repos: repoFacts(full.Repos), LastCommitMessage: a.commitMsg[session.ID], JiraReads: counts, JiraLastRead: last,
	})
	// Çözücünün başlık, dal, worktree ve commit iletisinden çıkardığı anahtar da madde ya da bağ yaratmadan önce doğrulanır (dev rakam dizileri anahtar sayılmaz).
	if key != "" && !ValidWorkItemKey(key) {
		key, source = "", ""
	}
	// Kanıt okunamadıysa ("yok" değil, "okunamadı") bellek kanıtlı açık bağ kapatılmaz; kanıt yüklenince hesap doğru sonucu verir.
	if key == "" && linkErr == nil && !a.evidenceLoaded[session.ID] && volatileLinkSource(current.Source) {
		key = current.Key
	}
	switch {
	case key == "":
		if linkErr == nil {
			_ = st.CloseWorkItemLink(ctx, session.ID, at)
		}
	case linkErr == nil && current.Key == key && source == "":
		// Kanıt okunamadığı için korunan bağ: kaynağı ve aralığı olduğu gibi kalır.
	case linkErr == nil && current.Key == key && current.Source != source:
		// Aynı anahtar, farklı kaynak (ör. başlık -> dal): aralık yerinde güncellenir, yeni aralık açılmaz.
		_ = st.UpdateWorkItemLinkSource(ctx, current.ID, source)
	case linkErr != nil || current.Key != key:
		_ = st.EnsureWorkItem(ctx, key, domain.WorkItemSourceObserved)
		_, _ = st.OpenWorkItemLink(ctx, session.ID, key, source, at)
	}
	if session.WorkItem == key {
		return false
	}
	session.WorkItem = key
	return st.SetAgentSessionWorkItem(ctx, session.ID, key) == nil
}

// recomputeTracked açılışta takipteki oturumların bağını bir kez yeniden hesaplar: eski kurallarla (okumayla) kurulmuş bir
// work_item yeni kurallara göre düzelir. Geçmiş olaylara dokunulmaz.
func (a *agentIngest) recomputeTracked() {
	ctx := context.Background()
	ids, err := a.m.store.TrackedAgentSessionIDs(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, id := range ids {
		if session, loadErr := a.m.store.AgentSession(ctx, id); loadErr == nil {
			a.recompute(ctx, &session, now)
		}
	}
}

// linkToolName MCP araç adından (mcp__<sunucu>__<araç>) AgentShell sunucusunun araç kısmını döner; başka sunucuların araçları boş döner.
func linkToolName(toolName string) string {
	rest, ok := strings.CutPrefix(toolName, "mcp__")
	if !ok {
		return ""
	}
	i := strings.LastIndex(rest, "__")
	if i < 0 || !strings.Contains(strings.ToLower(rest[:i]), "agentshell") {
		return ""
	}
	return rest[i+2:]
}

// linkFromTool takipteki bir konuşmanın başarılı link_work_item çağrısını açık bağa çevirir. MCP köprüsü konuşmanın kimliğini
// bilmez; bağ, aynı çağrının PostToolUse olayından (session_id ve tool_input.key) kurulur. Boş key açık bağı temizler; geçersiz anahtar
// hiçbir şey yapmaz. Olayın kendisi yeni maddeye yazılsın diye session.WorkItem tazelenir.
func (a *agentIngest) linkFromTool(ctx context.Context, session *domain.AgentSession, h agents.HookInput) {
	if h.HookEventName != "PostToolUse" || linkToolName(h.ToolName) != "link_work_item" || !a.isTracked(session.ID) {
		return
	}
	var input struct {
		Key string `json:"key"`
	}
	if json.Unmarshal(h.ToolInput, &input) != nil {
		return
	}
	key := strings.TrimSpace(input.Key)
	if key != "" && !ValidWorkItemKey(key) {
		return
	}
	if a.m.SetExplicitWorkItem(ctx, session.ID, key) != nil {
		return
	}
	if full, err := a.m.store.AgentSession(ctx, session.ID); err == nil {
		session.WorkItem = full.WorkItem
	}
	a.touched[session.ID] = true
}

// attributeItemUpdate takipteki bir konuşmanın başarılı update_work_item çağrısını sahiplenir: çağrının yazdığı güncelleme satırının konuşmasını
// (update_id > 0 ve satır sahipsizse) yazar ve konuşmanın maddesi yoksa onu tool_input.key'e açıkça bağlar; değişiklik olmasa (update_id 0) da bağ kurulur.
// update_id yanıttan (nesne, JSON metni ya da içerik blokları) okunur. Olay güncelleme satırı yazan bir milestone ise (cls.Kind item_update) olayın
// ait olacağı güncellenen madde anahtarı döner, aksi hâlde boş. Yalnız işçi goroutine'inden çağrılır.
func (a *agentIngest) attributeItemUpdate(ctx context.Context, session *domain.AgentSession, h agents.HookInput, cls agents.Classification) string {
	if !a.isTracked(session.ID) {
		return ""
	}
	// MCP aracı yerine Bash ile (curl, betik) agent-update ucuna yazan konuşmanın satırları da konuşmasına bağlanır; olay sınıfı değişmez.
	for _, bashID := range agents.BashAgentUpdateIDs(h) {
		_ = a.m.store.SetWorkItemUpdateSession(ctx, bashID, session.ID)
	}
	key, id, ok := agents.ItemUpdateCall(h)
	if !ok {
		return ""
	}
	if id > 0 {
		_ = a.m.store.SetWorkItemUpdateSession(ctx, id, session.ID)
	}
	// Çağrı bir Jira durumu da yazdıysa (jira_status) yazılan geçiş satırının yapanı bu konuşmadır.
	if transitionID := agents.ItemUpdateTransitionID(h); transitionID > 0 {
		_ = a.m.store.SetWorkItemTransitionActor(ctx, transitionID, shortSessionID(session.ID))
	}
	if !ValidWorkItemKey(key) {
		return ""
	}
	if session.WorkItem == "" && a.m.SetExplicitWorkItem(ctx, session.ID, key) == nil {
		if full, err := a.m.store.AgentSession(ctx, session.ID); err == nil {
			session.WorkItem = full.WorkItem
		}
	}
	a.touched[session.ID] = true
	if cls.Kind != domain.EventKindItemUpdate {
		return ""
	}
	return key
}

// SetExplicitWorkItem konuşmayı bir iş maddesine açıkça bağlar: açık bir bağ açılır ve oturumun iş maddesi boş olan olayları o maddeye
// taşınır (başka maddeli olaylar kalır). key boşsa açık bağ temizlenir ve çözücüye (başlık, repo, commit, mention) geri dönülür.
// Geçersiz anahtar ErrInvalidWorkItemKey, bilinmeyen oturum store.ErrNotFound döner.
func (m *Manager) SetExplicitWorkItem(ctx context.Context, sessionID, key string) error {
	if key != "" && !ValidWorkItemKey(key) {
		return ErrInvalidWorkItemKey
	}
	session, err := m.store.AgentSession(ctx, sessionID)
	if err != nil {
		return err
	}
	a := m.agent
	a.ensureEvidence(ctx, sessionID, time.Now())
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	now := time.Now()
	if key == "" {
		if current, linkErr := m.store.CurrentWorkItemLink(ctx, sessionID); linkErr == nil && current.Source == domain.LinkSourceExplicit {
			if err = m.store.CloseWorkItemLink(ctx, sessionID, now); err != nil {
				return err
			}
		}
		a.recomputeLocked(ctx, &session, now)
	} else {
		if err = m.store.EnsureWorkItem(ctx, key, domain.WorkItemSourceObserved); err != nil {
			return err
		}
		if _, err = m.store.OpenWorkItemLink(ctx, sessionID, key, domain.LinkSourceExplicit, now); err != nil {
			return err
		}
		if _, err = m.store.ReattributeEmptyAgentEvents(ctx, sessionID, key); err != nil {
			return err
		}
		if err = m.store.SetAgentSessionWorkItem(ctx, sessionID, key); err != nil {
			return err
		}
	}
	if m.bus != nil {
		m.bus.Publish(events.Event{Type: "agent", Data: map[string]any{"session_ids": []string{sessionID}}})
	}
	return nil
}
