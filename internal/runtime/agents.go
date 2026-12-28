package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	agentQueueSize = 2048
	agentBlockWait = 20 * time.Millisecond
	// agentTrackWait izleme komutunun kuyrukta yer açılmasını bekleyebileceği süredir (hook bütçesi 2 sn).
	agentTrackWait = 1500 * time.Millisecond
	// agentDedupeKeys yinelenen olayları elemek için hatırlanan son (oturum, araç kimliği, olay adı) sayısıdır.
	agentDedupeKeys    = 4096
	agentFlushEvery    = 200 * time.Millisecond
	agentFlushBatch    = 100
	agentTitleEvery    = 10 * time.Minute
	agentTitleMaxRunes = 200
	agentPruneEvery    = time.Hour
	agentSecretsEvery  = time.Minute
	agentGitTTL        = 60 * time.Second
	commitClockSlack   = 2 * time.Second
	agentCloseWait     = 3 * time.Second
	minAgentSecretSize = 4
	// agentMaxPayload tool_input ve tool_response için kuyrukta tutulan en büyük gövdedir.
	agentMaxPayload = 1 << 20
)

// agentTitleRetry başlık henüz bulunamadıysa konuşma dosyasının yeniden okunma aralığıdır (ai-title ilk istemden sonra yazılır).
// Değişken olması testlerin kısaltabilmesi içindir.
var agentTitleRetry = 30 * time.Second

// agentStartingTools run başlatan AgentShell araçlarıdır; yalnız bunların yanıtındaki run kimlikleri oturuma bağlanır.
// Listeleme ve okuma araçlarının yanıtı başkasının run'larını da içerir.
var agentStartingTools = map[string]bool{
	"run": true, "start_command": true, "start_stack": true, "restart_command": true, "restart_run": true,
	"restart_stack": true, "run_check": true, "run_checks": true,
}

// agentTitleWatchEvery konuşma dosyalarının yeniden adlandırma için yoklanma aralığıdır: yeniden adlandırma hiçbir hook
// tetiklemez, bu yüzden yeni olay gelmese de başlık izlenir.
const agentTitleWatchEvery = 15 * time.Second

// agentWatchWindow izleyicinin yoklayacağı oturumların son olay yaşıdır.
const agentWatchWindow = 24 * time.Hour

var agentRunIDPattern = regexp.MustCompile(`run_[0-9a-f]{20}`)

// AgentStats hook alımının sayaçlarıdır (Ayarlar paneli okur).
type AgentStats struct {
	Received int64 `json:"received"`
	Dropped  int64 `json:"dropped"`
	// Ignored takipte olmayan oturumların hiçbir işlem yapılmadan düşen olay sayısıdır.
	Ignored int64 `json:"ignored"`
	// Tracked takipteki oturum sayısıdır.
	Tracked int `json:"tracked"`
	// LastEventAt ilk olaya kadar nil'dir ve JSON'da hiç yazılmaz.
	LastEventAt *time.Time `json:"last_event_at,omitempty"`
}

// fileSig konuşma dosyasının son okunduğundaki değişim zamanı ve boyutudur.
type fileSig struct {
	mod  time.Time
	size int64
}

type agentItem struct {
	client string
	h      agents.HookInput
	at     time.Time
	// track /agentshell:track komutunun olayıdır: işçi, satır zaten varsa bağı hemen yeniden hesaplar.
	track bool
}

// agentIngest hook olaylarını kuyruğa alıp tek bir işçide sırayla işler. Hook yanıtı hiç bloklanmaz:
// işçi yavaşlarsa kuyruk dolar ve olaylar sayılarak düşürülür.
type agentIngest struct {
	m     *Manager
	queue chan agentItem
	git   *agents.GitResolver
	done  chan struct{}
	// resume yalnız testler içindir: Config.agentPaused doluyken işçi bu kanal kapanana kadar bekler.
	resume     chan struct{}
	resumeOnce sync.Once

	// tracked takipteki oturum kimlikleridir (açılışta veritabanından yüklenir); kapı kuyruğa girmeden önce buna bakar.
	trackedMu sync.RWMutex
	tracked   map[string]bool
	// optedOut otomatik takibin dokunmayacağı sohbetlerdir (trackedMu ile korunur).
	optedOut  map[string]bool
	autoTrack atomic.Bool

	received atomic.Int64
	dropped  atomic.Int64
	ignored  atomic.Int64
	lastNano atomic.Int64
	seq      atomic.Uint64

	// Aşağıdakiler yalnız işçi goroutine'inden okunur ve yazılır.
	readFacts  func(path string) (title, source, model string)
	fileSigs   map[string]fileSig
	dedupe     map[string]struct{}
	dedupeRing []string
	dedupeNext int
	// Bağ çözücünün bellek durumu: son commit mesajı ve Jira okuma zamanları (Görev 18 recordJiraRead ile besler). linkMu hem bunu
	// hem de açık/örtük bağ yazımlarını (SetExplicitWorkItem başka bir goroutine'den gelir) sıraya koyar.
	// transitionMaps oturum -> issue anahtarı -> hatırlanan jira_get_transitions eşlemesi (linkMu ile korunur).
	transitionMaps map[string]map[string]rememberedTransitions
	linkMu         sync.Mutex
	commitMsg      map[string]string
	// evidenceLoaded kalıcı olaylardan bellek kanıtının (commitMsg, jiraReads) kurulduğu oturumlardır (linkMu ile korunur).
	evidenceLoaded map[string]bool
	jiraReads      map[string]map[string][]time.Time
	pending        []domain.AgentEvent
	touched        map[string]bool
	titleReadAt    map[string]time.Time
	secrets        []string
	secretsLoaded  time.Time
	lastPrune      time.Time
	// evidenceReadHook yalnız testler içindir: kanıt okuması başlarken (linkMu dışında) çağrılır; hata dönerse okuma başarısız sayılır.
	evidenceReadHook func() error
	// ready işçi açılış geçişini (recomputeTracked) bitirince kapanır; testler tohumlamadan önce bunu bekler.
	ready chan struct{}
}

func newAgentIngest(m *Manager) *agentIngest {
	run := m.cfg.AgentGit
	if run == nil {
		run = agents.NewExecGitRunner()
	}
	a := &agentIngest{
		m: m, queue: make(chan agentItem, agentQueueSize), git: agents.NewGitResolver(run, agentGitTTL),
		done: make(chan struct{}), ready: make(chan struct{}), touched: map[string]bool{}, titleReadAt: map[string]time.Time{}, tracked: map[string]bool{}, optedOut: map[string]bool{},
		fileSigs: map[string]fileSig{}, readFacts: m.cfg.agentReadFacts,
		dedupe: map[string]struct{}{}, dedupeRing: make([]string, agentDedupeKeys),
		transitionMaps: map[string]map[string]rememberedTransitions{}, commitMsg: map[string]string{}, evidenceLoaded: map[string]bool{}, jiraReads: map[string]map[string][]time.Time{},
	}
	if a.readFacts == nil {
		a.readFacts = agents.ReadTranscriptFacts
	}
	if ids, err := m.store.TrackedAgentSessionIDs(context.Background()); err == nil {
		for _, id := range ids {
			a.tracked[id] = true
		}
	}
	if ids, err := m.store.OptedOutAgentSessionIDs(context.Background()); err == nil {
		for _, id := range ids {
			a.optedOut[id] = true
		}
	}
	a.autoTrack.Store(m.store.AgentAutoTrack(context.Background()))
	if m.cfg.agentPaused {
		a.resume = make(chan struct{})
	}
	return a
}

func (a *agentIngest) isTracked(id string) bool {
	a.trackedMu.RLock()
	defer a.trackedMu.RUnlock()
	return a.tracked[id]
}

func (a *agentIngest) setTracked(id string, tracked bool) {
	a.trackedMu.Lock()
	defer a.trackedMu.Unlock()
	if tracked {
		a.tracked[id] = true
		delete(a.optedOut, id)
	} else {
		delete(a.tracked, id)
		a.optedOut[id] = true
	}
}

// markTracked oturumu takibe alır (bellek kümesi); testler ve açılış yüklemesi içindir.
func (a *agentIngest) markTracked(id string) { a.setTracked(id, true) }

// trackReply izleme komutuna hook yanıtıyla dönen, sohbete eklenecek notu üretir.
func trackReply(action, sessionID string) string {
	short := sessionID
	if len(short) > 8 {
		short = short[:8]
	}
	if action == "untrack" {
		return "AgentShell: bu sohbet takipten çıkarıldı · " + short
	}
	return "AgentShell: bu sohbet takibe alındı · " + short
}

// IngestAgentEvent hook olayını doğrular ve kuyruğa alır; asla uzun süre bloklanmaz. Önce izleme komutu denetlenir
// (/agentshell:track ve /agentshell:untrack): takip kümesi hemen güncellenir, satır aynı olaydan oluşturulur ve hook
// yanıtına eklenecek not döner. Takipte olmayan oturumların olayları hiçbir iş yapılmadan düşer (yalnız sayılır):
// satır, git ya da konuşma dosyası okuması olmaz. İstem metni karşılaştırmadan sonra hemen silinir; kuyruğa girmez.
// Kuyruk doluyken yalnız activity olacak olaylar anında düşer, diğerleri en çok 20 ms bekler. Düşen olay hata sayılmaz.
func (m *Manager) IngestAgentEvent(client string, h agents.HookInput) (string, error) {
	if err := h.Validate(); err != nil {
		return "", err
	}
	if m.ctx.Err() != nil {
		return "", errors.New("runtime is shutting down")
	}
	a := m.agent
	m.bindLoungePost(h)
	action := ""
	if h.HookEventName == "UserPromptSubmit" {
		action, _ = agents.TrackCommand(h.Prompt)
	}
	h.Prompt = ""
	reply := ""
	if action != "" {
		tracked := action == "track"
		a.setTracked(h.SessionID, tracked)
		reply = trackReply(action, h.SessionID)
		// Bayrak, satır varsa bu istekte eşzamanlı yazılır: takipten çıkarma kuyruğa, işçiye ya da yeniden başlatmaya bağlı
		// kalmaz (kullanıcı çıkmayı seçtiyse yeniden başlatma onu sessizce geri almamalı). Satır yoksa ilk takipte işçi oluşturur.
		err := m.store.SetAgentTracking(context.Background(), h.SessionID, tracked, time.Now())
		// Karar hatırlanır; yoksa otomatik takip sohbeti yeniden başlatmadan sonra geri alırdı.
		_ = m.store.SetAgentOptOut(context.Background(), h.SessionID, !tracked)
		if err == nil && m.bus != nil {
			m.bus.Publish(events.Event{Type: "agent", Data: map[string]any{"session_ids": []string{h.SessionID}}})
		}
	} else if !a.isTracked(h.SessionID) {
		a.ignored.Add(1)
		return "", nil
	}
	// Kuyruktaki her öğe ham gövdeleri bellekte tutar: dev bir dosya okuması ya da yazması
	// 2048 öğe boyunca birikmesin diye 1 MiB üstü gövdeler atılır. Sınıflandırma yalnız girdiyle
	// devam eder; bu büyüklükteki yanıtlar neredeyse hep dosya okumasıdır (activity).
	if len(h.ToolResponse) > agentMaxPayload {
		h.ToolResponse = nil
	}
	if len(h.ToolInput) > agentMaxPayload {
		h.ToolInput = nil
	}
	a.received.Add(1)
	item := agentItem{client: client, h: h, at: time.Now(), track: action == "track"}
	select {
	case a.queue <- item:
		return reply, nil
	default:
	}
	if isToolEvent(h) && agents.ClassifyFor(h, m.cfg.AgentSelfAddr).Kind == domain.EventKindActivity {
		a.dropped.Add(1)
		return reply, nil
	}
	wait := agentBlockWait
	if action != "" {
		wait = agentTrackWait // izleme komutu düşürülmez: kuyrukta yer açılmasını hook bütçesi kadar bekler
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case a.queue <- item:
	case <-timer.C:
		a.dropped.Add(1)
	}
	return reply, nil
}

// AgentGate gövdesi henüz çözülmemiş bir hook olayının işlenip işlenmeyeceğini söyler: izleme komutuysa ya da oturum takipteyse
// true; aksi hâlde olay yok sayılır (sayılır) ve false döner. HTTP katmanı bununla takipsiz olayların gövdesini hiç çözmez.
func (m *Manager) AgentGate(sessionID, hookEvent, prompt string) bool {
	if hookEvent == "UserPromptSubmit" {
		if _, ok := agents.TrackCommand(prompt); ok {
			return true
		}
	}
	if m.agent.isTracked(sessionID) {
		return true
	}
	m.agent.ignored.Add(1)
	return false
}

// SetAgentTracked bilinen bir oturumu panelden takibe alır ya da takipten çıkarır; satır yoksa store.ErrNotFound döner.
func (m *Manager) SetAgentTracked(ctx context.Context, sessionID string, tracked bool) error {
	if err := m.store.SetAgentTracking(ctx, sessionID, tracked, time.Now()); err != nil {
		return err
	}
	_ = m.store.SetAgentOptOut(ctx, sessionID, !tracked)
	m.agent.setTracked(sessionID, tracked)
	if m.bus != nil {
		m.bus.Publish(events.Event{Type: "agent", Data: map[string]any{"session_ids": []string{sessionID}}})
	}
	return nil
}

// AgentStats alınan, düşürülen ve yok sayılan olay sayısını, takipteki oturum sayısını ve son olayın zamanını döner.
func (m *Manager) AgentStats() AgentStats {
	m.agent.trackedMu.RLock()
	tracked := len(m.agent.tracked)
	m.agent.trackedMu.RUnlock()
	stats := AgentStats{Received: m.agent.received.Load(), Dropped: m.agent.dropped.Load(), Ignored: m.agent.ignored.Load(), Tracked: tracked}
	if n := m.agent.lastNano.Load(); n != 0 {
		last := time.Unix(0, n).UTC()
		stats.LastEventAt = &last
	}
	return stats
}

// AgentReady ajan işçisi açılış geçişini (takipteki oturumların bağlarının yeniden hesabı) bitirince kapanan kanalı döner. Üretim kodu beklemez;
// testler, açılış geçişi sonradan tohumlanan oturumların bağlarını kapatmasın diye tohumlamadan önce bunu bekler.
func (m *Manager) AgentReady() <-chan struct{} { return m.agent.ready }

// resumeAgentWorker yalnız testler içindir: duraklatılmış işçiyi başlatır.
func (m *Manager) resumeAgentWorker() {
	if m.agent.resume != nil {
		m.agent.resumeOnce.Do(func() { close(m.agent.resume) })
	}
}

// isToolEvent zaman çizelgesine satır yazan olayları ayırır: araç çağrısı bittikten sonraki olaylar.
func isToolEvent(h agents.HookInput) bool {
	return h.HookEventName == "PostToolUse" || h.HookEventName == "PostToolUseFailure"
}

// run işçi döngüsüdür; m.ctx iptal edilince kuyruğu boşaltıp son kez yazar.
func (a *agentIngest) run() {
	defer close(a.done)
	if a.resume != nil {
		select {
		case <-a.resume:
		case <-a.m.ctx.Done():
		}
	}
	a.recomputeTracked()
	close(a.ready)
	ticker := time.NewTicker(agentFlushEvery)
	defer ticker.Stop()
	watchEvery := a.m.cfg.agentTitleWatch
	if watchEvery <= 0 {
		watchEvery = agentTitleWatchEvery
	}
	watch := time.NewTicker(watchEvery)
	defer watch.Stop()
	for {
		select {
		case <-watch.C:
			a.watchTitles()
			a.m.reviveOpenChats()
		case item := <-a.queue:
			a.process(item)
			if len(a.pending) >= agentFlushBatch {
				a.flush()
			}
		case <-ticker.C:
			a.flush()
			a.pruneIfDue()
		case <-a.m.ctx.Done():
			for {
				select {
				case item := <-a.queue:
					a.process(item)
				default:
					a.flush()
					return
				}
			}
		}
	}
}

// wait Close içindir: işçinin kuyruğu boşaltıp bitmesini sınırlı süre bekler.
func (a *agentIngest) wait() {
	select {
	case <-a.done:
	case <-time.After(agentCloseWait):
	}
}

func (a *agentIngest) flush() {
	if len(a.pending) > 0 {
		if err := a.m.store.InsertAgentEvents(context.Background(), a.pending); err != nil {
			// Yazılamayan olaylar bir sonraki flush'ta yeniden denenir; kuyruk sınırsız büyümesin diye en eski olaylar düşer.
			if len(a.pending) > agentQueueSize {
				a.dropped.Add(int64(len(a.pending) - agentQueueSize))
				a.pending = a.pending[len(a.pending)-agentQueueSize:]
			}
			return
		}
		a.pending = a.pending[:0]
	}
	if len(a.touched) == 0 {
		return
	}
	ids := make([]string, 0, len(a.touched))
	for id := range a.touched {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	a.touched = map[string]bool{}
	if a.m.bus != nil {
		a.m.bus.Publish(events.Event{Type: "agent", Data: map[string]any{"session_ids": ids}})
	}
}

func (a *agentIngest) pruneIfDue() {
	now := time.Now()
	if !a.lastPrune.IsZero() && now.Sub(a.lastPrune) < agentPruneEvery {
		return
	}
	a.lastPrune = now
	ctx := context.Background()
	days := a.m.store.AgentEventRetentionDays(ctx)
	_, _ = a.m.store.PruneAgentEvents(ctx, now.Add(-time.Duration(days)*24*time.Hour))
}

// secretValues ortam kütüphanesindeki secret anahtarların bütün ortam profillerindeki değerlerini döner; en çok bir dakika önbelleklenir.
// Çok kısa değerler atlanır: bir karakterlik "parola" bütün özeti bozardı.
func (a *agentIngest) secretValues() []string {
	if !a.secretsLoaded.IsZero() && time.Since(a.secretsLoaded) < agentSecretsEvery {
		return a.secrets
	}
	a.secretsLoaded = time.Now()
	lib, err := a.m.store.EnvironmentLibrary(context.Background())
	if err != nil {
		return a.secrets
	}
	var values []string
	for _, key := range lib.SecretKeys {
		for _, v := range lib.Values[key] {
			if len(v) >= minAgentSecretSize {
				values = append(values, v)
			}
		}
	}
	a.secrets = values
	return values
}

func (a *agentIngest) redactRefs(refs map[string]any) {
	secrets := a.secretValues()
	for k, v := range refs {
		switch t := v.(type) {
		case string:
			refs[k] = agents.RedactSummary(t, secrets)
		case []string:
			out := make([]string, len(t))
			for i, s := range t {
				out[i] = agents.RedactSummary(s, secrets)
			}
			refs[k] = out
		}
	}
}

// process tek bir olayı işler: oturum, alt ajan, repo, olay satırı ve run bağı.
func (a *agentIngest) process(it agentItem) {
	ctx := context.Background()
	h, at := it.h, it.at
	st := a.m.store
	session, err := st.AgentSession(ctx, h.SessionID)
	if errors.Is(err, store.ErrNotFound) {
		session = domain.AgentSession{ID: h.SessionID, StartedAt: at, StateSince: at}
	} else if err != nil {
		return
	}
	isNew := session.StartedAt.Equal(at) && session.State == ""
	if isNew && !a.isTracked(h.SessionID) {
		// Satır yalnız takipteki oturum için oluşur: takip sonradan bırakıldıysa (ya da kaydı olmayan oturum
		// takipten çıkarıldıysa) bu olay satır oluşturmaz.
		return
	}
	if a.duplicate(h) {
		return
	}
	titleBefore := session.Title
	if it.client != "" {
		session.Client = it.client
	}
	if h.Cwd != "" {
		session.Cwd = h.Cwd
	}
	if h.Model != "" {
		session.Model = h.Model
	}
	if h.TranscriptPath != "" {
		session.TranscriptPath = h.TranscriptPath
	}
	if h.SessionTitle != "" {
		session.Title, session.TitleSource = capTitle(h.SessionTitle), "custom"
	}
	a.refreshFacts(&session, isNew, at, h.SessionTitle != "")

	a.lastNano.Store(at.UnixNano())

	var focus, cwdRepo, writeRepo *agents.GitFacts
	var cls agents.Classification
	if isToolEvent(h) {
		cls = agents.ClassifyFor(h, a.m.cfg.AgentSelfAddr)
		if cls.Kind == domain.EventKindCommit {
			// Konuyu en doğru depo bilir: "commit -q -F dosya" mesajı ne komutta ne çıktıda gösterir. Commit saati saniyeye yuvarlıdır, pay bırakılır.
			started := at.Add(-time.Duration(h.DurationMS)*time.Millisecond - commitClockSlack)
			cls = cls.WithSubject(a.git.CommitSubject(agents.CommitDir(commandOf(h), h.Cwd), started))
		}
		focus, cwdRepo = a.resolveRepos(h)
		if focus == nil && cwdRepo != nil && session.RepoRoot == "" {
			focus = cwdRepo
		}
		if focus != nil {
			// Repo ve dal yalnız görünüm içindir; iş maddesi bağı bunlardan değil yazılan repodan türetilir (bkz. recompute).
			session.RepoRoot, session.Branch, session.Worktree = focus.RepoRoot, focus.Branch, focus.Worktree
		}
		writeRepo = wroteRepo(h, cls, focus, cwdRepo)
	}
	// Durum, sohbet çalıştırıcısının SetChatState yazımıyla aynı kilit altında okunup yazılır: arada yazılan bir durum bayat okumayla ezilmez.
	a.m.stateMu.Lock()
	a.applyState(ctx, &session, h, at)
	err = st.UpsertAgentSession(ctx, &session)
	a.m.stateMu.Unlock()
	if err != nil {
		return
	}
	if isNew {
		// Yeni satırın takip durumu açıkça yazılır (sütun varsayılanı takipsizdir).
		_ = st.SetAgentTracking(ctx, session.ID, true, at)
	}
	a.touched[session.ID] = true

	repoRow := func(f *agents.GitFacts, seen time.Time) domain.AgentSessionRepo {
		row := domain.AgentSessionRepo{RepoRoot: f.RepoRoot, Branch: f.Branch, Worktree: f.Worktree, LastSeenAt: seen}
		if writeRepo != nil && writeRepo.RepoRoot == f.RepoRoot {
			row.WroteAt = &at
		}
		return row
	}
	if focus != nil {
		_ = st.UpsertAgentSessionRepo(ctx, session.ID, repoRow(focus, at))
	}
	if cwdRepo != nil && (focus == nil || focus.RepoRoot != cwdRepo.RepoRoot) {
		switch {
		case writeRepo != nil && writeRepo.RepoRoot == cwdRepo.RepoRoot:
			_ = st.UpsertAgentSessionRepo(ctx, session.ID, repoRow(cwdRepo, at))
		case !hasRepo(session.Repos, cwdRepo.RepoRoot):
			_ = st.UpsertAgentSessionRepo(ctx, session.ID, repoRow(cwdRepo, at.Add(-time.Nanosecond)))
		}
	}
	a.trackSubagent(session, h, at)
	if isToolEvent(h) {
		a.observeJira(ctx, session.ID, h, &cls, at)
		a.linkFromTool(ctx, &session, h)
	}
	if cls.Kind == domain.EventKindCommit {
		a.rememberCommit(session.ID, cls)
	}
	// Takip komutu mevcut satırda da hemen yeniden hesaplanır (başlıktaki anahtar önce); bayrak IngestAgentEvent'te zaten yazıldığı için işçi takipli görür.
	if isNew || it.track || session.Title != titleBefore || isToolEvent(h) {
		a.recompute(ctx, &session, at)
	}
	if !isToolEvent(h) {
		return
	}
	a.linkRuns(session.ID, h)
	eventSession := session
	if key := a.attributeItemUpdate(ctx, &session, h, cls); key != "" {
		// Güncelleme olayı konuşmanın maddesine değil güncellenen maddeye aittir.
		eventSession = session
		eventSession.WorkItem = key
	}
	a.recordEvent(eventSession, h, at, cls)
}

// applyState hook olayının durumunu oturuma uygular (Manager.stateMu tutulurken çağrılır). Önce satırın güncel durumu okunur (bayat okuma yerine); çalıştırıcı
// bu sohbette bekleyen bir onay tutuyorsa needs_approval, oturum sonu dışında hiçbir hook olayıyla değişmez.
func (a *agentIngest) applyState(ctx context.Context, session *domain.AgentSession, h agents.HookInput, at time.Time) {
	if fresh, err := a.m.store.AgentSession(ctx, session.ID); err == nil {
		session.State, session.StateSince = fresh.State, fresh.StateSince
		if fresh.LastEventAt.After(session.LastEventAt) {
			session.LastEventAt = fresh.LastEventAt
		}
	}
	next := agents.NextState(session.State, h)
	if next == "" {
		next = domain.AgentYourTurn
	}
	if next != domain.AgentEnded && a.m.chatApproval[session.ID] {
		next = domain.AgentNeedsApproval
	}
	// Aynı anda birden çok izin sorulmuşsa birinin cevaplanması ötekileri kapatmaz.
	if next == domain.AgentWorking && session.State == domain.AgentNeedsApproval && a.m.permissions.waiting(session.ID) {
		next = domain.AgentNeedsApproval
	}
	if next != session.State {
		session.State, session.StateSince = next, at
	}
	if next == domain.AgentEnded {
		session.EndedAt, session.EndReason = &at, h.Reason
		delete(a.titleReadAt, session.ID)
	} else {
		session.EndedAt, session.EndReason = nil, ""
	}
	if at.After(session.LastEventAt) {
		session.LastEventAt = at
	}
}

// capTitle başlığı 200 karakterle sınırlar.
func capTitle(title string) string {
	if runes := []rune(title); len(runes) > agentTitleMaxRunes {
		return string(runes[:agentTitleMaxRunes])
	}
	return title
}

// applyFacts konuşma dosyasından okunan başlığı ve modeli oturuma uygular ve bir şey değiştiyse true döner. Elle verilmiş
// (custom) başlık dosyadaki yeni bir custom başlıkla değişir ama ai-title onu ezmez. titleLocked doluysa (hook'un
// session_title'ı bu olayda geçerlidir) başlığa dokunulmaz.
func applyFacts(s *domain.AgentSession, title, source, model string, titleLocked bool) bool {
	changed := false
	if title != "" && !titleLocked && (s.TitleSource != "custom" || source == "custom") {
		if capped := capTitle(title); capped != s.Title || source != s.TitleSource {
			s.Title, s.TitleSource = capped, source
			changed = true
		}
	}
	if model != "" && model != s.Model {
		s.Model = model
		changed = true
	}
	return changed
}

// duplicate aynı (oturum, araç kimliği, olay adı) ile gelen olayı ikinci kez görürse true döner. Eski kancalar ve eklenti
// birlikte kuruluysa her olay iki kez gelir; kimliği olmayan olaylar elenmez. Son agentDedupeKeys anahtar hatırlanır.
func (a *agentIngest) duplicate(h agents.HookInput) bool {
	if h.ToolUseID == "" {
		return false
	}
	key := h.SessionID + "\x00" + h.ToolUseID + "\x00" + h.HookEventName
	if _, seen := a.dedupe[key]; seen {
		return true
	}
	if old := a.dedupeRing[a.dedupeNext]; old != "" {
		delete(a.dedupe, old)
	}
	a.dedupeRing[a.dedupeNext] = key
	a.dedupe[key] = struct{}{}
	a.dedupeNext = (a.dedupeNext + 1) % len(a.dedupeRing)
	return false
}

// refreshFacts yeni oturumda ve son okumadan sonra belli aralıkla konuşma dosyasından başlığı ve modeli okur.
// Başlık ya da model henüz bulunamadıysa kısa aralıkla (agentTitleRetry) yeniden denenir (SessionStart model taşımaz,
// ai-title ilk istemden sonra yazılır); ikisi de varsa 10 dakikada bir tazelenir.
func (a *agentIngest) refreshFacts(s *domain.AgentSession, isNew bool, at time.Time, titleLocked bool) {
	if s.TranscriptPath == "" {
		return
	}
	interval := agentTitleEvery
	if s.Title == "" || s.Model == "" {
		interval = agentTitleRetry
	}
	last, seen := a.titleReadAt[s.ID]
	if !isNew && seen && at.Sub(last) < interval {
		return
	}
	a.titleReadAt[s.ID] = at
	title, source, model := a.readFacts(s.TranscriptPath)
	applyFacts(s, title, source, model, titleLocked)
}

// watchTitles takipteki, bitmemiş ve son 24 saatte olay almış oturumların konuşma dosyalarını yoklar. Değişim zamanı ya da
// boyutu son okumadan beri değiştiyse başlığı ve modeli yeniden okur; fark varsa kaydeder ve panele bildirir.
// Yeniden adlandırma hook tetiklemediği için bunu yalnızca bu yoklama yakalar. Takipsiz oturumlar listeye hiç girmez:
// dosyalarına bakılmaz, okunmaz.
func (a *agentIngest) watchTitles() {
	ctx := context.Background()
	listed, err := a.m.store.AgentSessions(ctx, store.AgentSessionFilter{Limit: 500})
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-agentWatchWindow)
	seen := make(map[string]fileSig, len(listed))
	for _, candidate := range listed {
		if candidate.TranscriptPath == "" || candidate.LastEventAt.Before(cutoff) || !a.isTracked(candidate.ID) {
			continue
		}
		info, statErr := os.Stat(candidate.TranscriptPath)
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		sig := fileSig{mod: info.ModTime(), size: info.Size()}
		seen[candidate.ID] = sig
		if previous, ok := a.fileSigs[candidate.ID]; ok && previous == sig {
			continue
		}
		title, source, model := a.readFacts(candidate.TranscriptPath)
		session, loadErr := a.m.store.AgentSession(ctx, candidate.ID)
		if loadErr != nil {
			continue
		}
		if applyFacts(&session, title, source, model, false) {
			if a.m.store.UpsertAgentSession(ctx, &session) == nil {
				a.touched[session.ID] = true
				// Yeniden adlandırma başlıktaki anahtarı değiştirebilir: bağ yeniden hesaplanır.
				a.recompute(ctx, &session, time.Now())
			}
		}
	}
	a.fileSigs = seen
}

// resolveRepos araç çağrısının dokunduğu dizinleri çözer. focus çağrının kendi dizinlerinden ilk repodur
// (oturumun "güncel repo"su); cwdRepo hook cwd'sinin reposudur.
func (a *agentIngest) resolveRepos(h agents.HookInput) (focus, cwdRepo *agents.GitFacts) {
	for _, dir := range agents.ToolDirs(h) {
		if facts, ok := a.git.Resolve(dir); ok {
			focus = &facts
			break
		}
	}
	if h.Cwd != "" {
		if facts, ok := a.git.Resolve(h.Cwd); ok {
			cwdRepo = &facts
		}
	}
	return focus, cwdRepo
}

func hasRepo(repos []domain.AgentSessionRepo, root string) bool {
	for _, r := range repos {
		if r.RepoRoot == root {
			return true
		}
	}
	return false
}

// trackSubagent alt ajan başlangıcını, bitişini ve araç sayısını günceller; oturum satırı önceden yazılmış olmalıdır.
func (a *agentIngest) trackSubagent(session domain.AgentSession, h agents.HookInput, at time.Time) {
	if h.AgentID == "" {
		return
	}
	sub, known := domain.AgentSubagent{AgentID: h.AgentID, AgentType: h.AgentType, StartedAt: at}, false
	for _, existing := range session.Subagents {
		if existing.AgentID == h.AgentID {
			sub, known = existing, true
			if sub.AgentType == "" {
				sub.AgentType = h.AgentType
			}
		}
	}
	switch {
	case h.HookEventName == "SubagentStop" && !known && h.AgentType == "":
		return // Claude Code'un kendi yardımcısı: başlangıcı ve türü bildirilmez
	case h.HookEventName == "SubagentStop":
		sub.StoppedAt = &at
	case isToolEvent(h):
		sub.ToolCount++
	case h.HookEventName != "SubagentStart":
		return
	}
	_ = a.m.store.UpsertAgentSubagent(context.Background(), session.ID, sub)
}

// linkRuns AgentShell araçlarının yanıtındaki run kimliklerini oturuma bağlar.
func (a *agentIngest) linkRuns(sessionID string, h agents.HookInput) {
	if !strings.HasPrefix(h.ToolName, "mcp__") || !strings.Contains(h.ToolName, "agentshell") {
		return
	}
	if i := strings.LastIndex(h.ToolName, "__"); i < 0 || !agentStartingTools[h.ToolName[i+2:]] {
		return
	}
	seen := map[string]bool{}
	for _, id := range agentRunIDPattern.FindAllString(string(h.ToolResponse), -1) {
		if !seen[id] {
			seen[id] = true
			_ = a.m.store.LinkRunToAgentSession(context.Background(), id, sessionID)
		}
	}
}

// recordEvent olayı sınıflandırıp yazma tamponuna ekler. Disk kritikken activity olayları düşer;
// milestone'lar ve durum değişiklikleri korunur.
func (a *agentIngest) recordEvent(session domain.AgentSession, h agents.HookInput, at time.Time, cls agents.Classification) {
	if cls.Kind == domain.EventKindActivity && errors.Is(a.m.guardDisk(), ErrDiskCritical) {
		a.dropped.Add(1)
		return
	}
	a.redactRefs(cls.Refs)
	server := h.MCPServer
	if server == "" && strings.HasPrefix(h.ToolName, "mcp__") {
		if rest := strings.TrimPrefix(h.ToolName, "mcp__"); strings.Contains(rest, "__") {
			server = rest[:strings.LastIndex(rest, "__")]
		}
	}
	summary := agents.RedactSummary(cls.Summary, a.secretValues())
	a.m.announceEvent(session, h.ToolName, cls, summary, at)
	a.pending = append(a.pending, domain.AgentEvent{
		ID: fmt.Sprintf("ev_%016x_%06x", at.UnixNano(), a.seq.Add(1)&0xffffff), SessionID: session.ID, AgentID: h.AgentID, At: at,
		HookEvent: h.HookEventName, ToolName: h.ToolName, MCPServer: server, OK: cls.OK, DurationMS: h.DurationMS,
		Kind: cls.Kind, Summary: summary, Refs: cls.Refs, WorkItem: session.WorkItem,
	})
}
