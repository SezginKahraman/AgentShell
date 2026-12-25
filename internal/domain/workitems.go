package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// İş maddesinin kaynakları (WorkItem.Source), başlık kaynakları (TitleSource), bağ kaynakları ve geçiş kaynakları.
const (
	WorkItemSourceObserved = "observed"
	WorkItemSourceManual   = "manual"

	WorkItemTitleObserved = "observed"
	WorkItemTitleManual   = "manual"

	WorkItemCategoryTodo       = "todo"
	WorkItemCategoryInProgress = "in_progress"
	WorkItemCategoryDone       = "done"

	LinkSourceExplicit = "explicit"
	LinkSourceTitle    = "title"
	LinkSourceBranch   = "branch"
	LinkSourceWorktree = "worktree"
	LinkSourceCommit   = "commit"
	LinkSourceMention  = "mention"

	TransitionSourceObserved = "observed"
	TransitionSourceManual   = "manual"

	// Madde kaydı güncellemesinin kaynağı (WorkItemUpdate.Source).
	UpdateSourceAgent = "agent"
	UpdateSourceUser  = "user"

	// Link türleri (WorkItemRef.Kind).
	RefKindJira    = "jira"
	RefKindMR      = "mr"
	RefKindBuild   = "build"
	RefKindEnv     = "env"
	RefKindSnippet = "snippet"
	RefKindDoc     = "doc"
	RefKindOther   = "other"
	// RefKindAnalysis bir analiz kartıdır (ör. AIDLC); RefKindExternal adresi olmayan bir kişi, ekip ya da dış iştir (yalnız bu türde url boş olabilir).
	RefKindAnalysis = "analysis"
	RefKindExternal = "external"

	// Link ilişkileri (WorkItemRef.Relation): madde sayfasındaki ağın kenar türü.
	RelationBlockedBy = "blocked_by"
	RelationBlocks    = "blocks"
	RelationRelated   = "related"
	RelationSource    = "source"

	// Alan sınırları (karakter).
	RefOwnerMax  = 80
	RefStatusMax = 60
	RefTitleMax  = 200
)

// WorkItemRefKinds geçerli link türleridir; tanınmayan tür "other" sayılır.
var WorkItemRefKinds = []string{RefKindJira, RefKindMR, RefKindBuild, RefKindEnv, RefKindSnippet, RefKindDoc, RefKindOther, RefKindAnalysis, RefKindExternal}

// RefURLPrefix adressiz (external) linklerin saklanan sentetik adresinin önekidir.
const RefURLPrefix = "urn:agentshell:ref:"

// ErrWorkItemRef geçersiz link girdisi hatasıdır (HTTP katmanı 400 yazar).
var ErrWorkItemRef = errors.New("geçersiz link")

// ErrWorkItemPhase geçersiz AgentShell fazı hatasıdır (HTTP katmanı 400 yazar).
var ErrWorkItemPhase = errors.New("geçersiz faz")

// ErrWorkItemDate geçersiz açık başlangıç ya da bitiş tarihi hatasıdır (HTTP katmanı 400 yazar).
var ErrWorkItemDate = errors.New("geçersiz tarih")

// ErrWorkItemStep geçersiz adım girdisi hatasıdır (HTTP katmanı 400 yazar).
var ErrWorkItemStep = errors.New("geçersiz adım")

// WorkItemRefRelations geçerli ilişkilerdir; boş ilişki "related" sayılır.
var WorkItemRefRelations = []string{RelationBlockedBy, RelationBlocks, RelationRelated, RelationSource}

// WorkItem panodaki bir iş maddesidir (Jira anahtarıyla). Bir konuşmanın bağlandığı anahtardan (observed) ya da
// elle (manual: kullanıcı ya da bir sohbet) oluşur.
type WorkItem struct {
	Key            string `json:"key"`
	Title          string `json:"title"`
	TitleSource    string `json:"title_source,omitempty"`
	Status         string `json:"status,omitempty"`
	StatusCategory string `json:"status_category,omitempty"`
	IssueType      string `json:"issue_type,omitempty"`
	ParentKey      string `json:"parent_key,omitempty"`
	Priority       string `json:"priority,omitempty"`
	Blocked        bool   `json:"blocked"`
	BlockedReason  string `json:"blocked_reason,omitempty"`
	Hidden         bool   `json:"hidden"`
	Source         string `json:"source"`
	// Phase maddenin AgentShell fazıdır (todo, development, review, testing, uat, live); boşsa faz Jira durumundan türer. Kullanıcı ya da bir sohbet
	// (kullanıcıya sorduktan sonra) yazar. JSON'da agentshell_phase adını taşır: phase alanı API'de etkin fazdır.
	Phase string `json:"agentshell_phase,omitempty"`
	// StartedAtExplicit ve DoneAtExplicit konuşmanın ya da kullanıcının açıkça yazdığı başlangıç ve bitiş anlarıdır (RFC3339; geçmiş eksik olduğunda). Doluysa
	// geçişlerden türeyen değerin yerine geçer. API'de started_at_explicit ve done_at_explicit olarak görünür.
	StartedAtExplicit string `json:"started_at_explicit,omitempty"`
	DoneAtExplicit    string `json:"done_at_explicit,omitempty"`
	// LiveAtExplicit canlıya (prod) çıkışın açıkça yazılmış anıdır (RFC3339); doluysa faz geçmişinden türeyen canlıya çıkış tarihinin yerine geçer. Jira Done'dan (done_at) ayrıdır.
	LiveAtExplicit string `json:"live_at_explicit,omitempty"`
	// Madde kaydı alanları (Markdown olabilir): Durum, Sıradaki, Kim blokluyor, Açık konular, Ayrıntılar.
	StatusNote string `json:"status_note,omitempty"`
	NextStep   string `json:"next_step,omitempty"`
	BlockedBy  string `json:"blocked_by,omitempty"`
	OpenPoints string `json:"open_points,omitempty"`
	Details    string `json:"details,omitempty"`
	// WaitingOn sıranın kimde olduğudur (Sen, Ajan, Review, Test ekibi, Ürün, Canlıya çıkış ya da ekip adı); boşsa faz, blokaj ve MR'lardan türer. WaitingSince değerin
	// son değiştiği andır.
	WaitingOn    string    `json:"waiting_on,omitempty"`
	WaitingSince time.Time `json:"waiting_since,omitzero"`
	// StatusChangedAt durumun son değiştiği an; bilinmiyorsa sıfır değerdir.
	StatusChangedAt time.Time `json:"status_changed_at,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// WorkItemLink bir konuşmanın bir iş maddesine bağlı olduğu zaman aralığıdır. To nil iken bağ açıktır;
// bir oturumun en çok bir açık bağı olur.
type WorkItemLink struct {
	ID        int64      `json:"id"`
	SessionID string     `json:"session_id"`
	Key       string     `json:"key"`
	Source    string     `json:"source"`
	From      time.Time  `json:"from"`
	To        *time.Time `json:"to,omitempty"`
}

// WorkItemTransition bir maddenin durum geçişidir (zaman çizelgesinin mavi satırları ve faz çubuğu bundan beslenir).
// Actor geçişi yapan konuşmanın kısa kimliğidir, yoksa boştur.
type WorkItemTransition struct {
	ID         int64     `json:"id"`
	Key        string    `json:"key"`
	At         time.Time `json:"at"`
	FromStatus string    `json:"from_status,omitempty"`
	ToStatus   string    `json:"to_status"`
	Actor      string    `json:"actor,omitempty"`
	Source     string    `json:"source"`
}

// WorkItemRef bir maddenin bir linkidir (Jira, MR, build, ortam, snippet, doküman ya da yerel yol). (Key, URL) tekildir.
// SessionID linki ekleyen konuşmadır; kullanıcı eklediyse boştur.
type WorkItemRef struct {
	// RefID linkin kararlı kimliğidir (anahtar ve adres, adressizde etiketten türer); remove_refs url yerine bunu da kabul eder.
	RefID string `json:"ref_id"`
	Key   string `json:"key"`
	// URL yalnız external türünde boş olabilir.
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
	Kind  string `json:"kind"`
	Note  string `json:"note,omitempty"`
	// Relation ağdaki kenar türüdür (blocked_by, blocks, related, source). Owner kişi ya da (tercihen) ekip/rol, Since beklemenin başladığı gün ya da an
	// (ISO), Status dış düğümün kısa durumu, Title düğüm başlığıdır.
	Relation  string    `json:"relation"`
	Owner     string    `json:"owner,omitempty"`
	Since     string    `json:"since,omitempty"`
	Status    string    `json:"status,omitempty"`
	Title     string    `json:"title,omitempty"`
	AddedAt   time.Time `json:"added_at"`
	SessionID string    `json:"session_id,omitempty"`
	// Parent bu linkin bağlı olduğu başka bir linkin ref_id'sidir (aynı maddenin linki); boşsa link doğrudan maddeye bağlıdır. Relation kenarın ne anlama geldiğini,
	// Parent nereye asıldığını söyler. ParentRaw yazım isteğindeki ham değerdir (ref_id, etiket, adres ya da Jira anahtarı; sunucu Parent'a çözer, "none" bağı kaldırır) ve saklanmaz.
	Parent    string `json:"parent,omitempty"`
	ParentRaw string `json:"-"`
	// DependsOn bu linkin "ardından geldiği" başka linklerin ref_id'leridir (aynı madde): A.DependsOn = [B] "A, B'den sonra" demektir (ör. SQL Request 1 -> deployment -> SQL Request 2).
	// Döngü olamaz. DependsOnRaw yazım isteğindeki ham değerlerdir (parent gibi çözülür); SetDependsOn açıksa liste tümüyle değişir (boş liste temizler) ve saklanmaz.
	DependsOn    []string `json:"depends_on,omitempty"`
	DependsOnRaw []string `json:"-"`
	SetDependsOn bool     `json:"-"`
	// Type düğümün rozetidir ("SQL Request", "BE Task", "Test", "Deployment", "Epic", "Bug"; en çok RefTypeMax karakter, serbest metin); tür (Kind) simge ve varsayılan renk için kalır.
	// Color sabit palet adıdır (RefColors, hex asla), Icon sabit simge adıdır (RefIcons); ikisi boşsa Type'a göre varsayılan (SQL Request amber + db...) ya da türün rengi kullanılır.
	// Yazımda boş değer mevcut değeri korur, "none" kaldırır.
	Type string `json:"type,omitempty"`
	// IssueType Jira linkinin Jira'daki türüdür (Epic, Task...): okurken doldurulur, linkle saklanmaz; elle yazılan Type önce gelir.
	IssueType string `json:"issue_type,omitempty"`
	Color     string `json:"color,omitempty"`
	Icon      string `json:"icon,omitempty"`
	// ClearFields yazım isteğinde açıkça boşaltılacak alanlardır (RefClearable): verilmeyen alan mevcut değeri korur, bir alanı silmenin tek yolu budur. Saklanmaz.
	ClearFields []string `json:"-"`
}

// RefClearable adresle güncellemede ClearFields ile boşaltılabilen alanlardır (etiket ve tür kimliğin parçası olduğundan boşaltılamaz; renk ve simge ayrıca "none" ile de silinir).
var RefClearable = []string{"note", "owner", "since", "status", "title", "type", "color", "icon"}

// ValidateRefClear ClearFields adlarını ve "hem değer hem temizleme" çakışmasını doğrular.
func ValidateRefClear(ref WorkItemRef) error {
	values := map[string]string{"note": ref.Note, "owner": ref.Owner, "since": ref.Since, "status": ref.Status, "title": ref.Title, "type": ref.Type, "color": ref.Color, "icon": ref.Icon}
	for _, field := range ref.ClearFields {
		if !slices.Contains(RefClearable, field) {
			return fmt.Errorf("clear_fields %q geçersiz: %s adlarından biri olmalı", field, strings.Join(RefClearable, ", "))
		}
		if strings.TrimSpace(values[field]) != "" {
			return fmt.Errorf("%s hem verilmiş hem clear_fields içinde: ya değer ver ya temizle", field)
		}
	}
	return nil
}

// RefID anahtar ve kimlikten (adres, adressizde küçük harfli etiket) kararlı bir kısa kimlik üretir.
func RefID(key, identity string) string {
	sum := sha256.Sum256([]byte(key + "\x00" + identity))
	return hex.EncodeToString(sum[:])[:12]
}

// RefIdentity bir linkin kimlik metnidir: adres varsa adres, yoksa küçük harfli etiket.
func RefIdentity(url, label string) string {
	if strings.TrimSpace(url) != "" {
		return strings.TrimSpace(url)
	}
	return "label:" + strings.ToLower(strings.TrimSpace(label))
}

// NormalizeRef linki doğrular ve alanları temizler: ilişki boşsa related, tür tanınmıyorsa other; external dışında adres zorunlu, external'da etiket zorunlu;
// owner, status, title ve since sınırları denetlenir (since ISO tarih ya da RFC3339 an olmalı). Hata Türkçe mesajdır.
func NormalizeRef(ref WorkItemRef) (WorkItemRef, error) {
	ref.URL, ref.Label, ref.Note = strings.TrimSpace(ref.URL), strings.TrimSpace(ref.Label), strings.TrimSpace(ref.Note)
	ref.Owner, ref.Status, ref.Title, ref.Since = strings.TrimSpace(ref.Owner), strings.TrimSpace(ref.Status), strings.TrimSpace(ref.Title), strings.TrimSpace(ref.Since)
	if !slices.Contains(WorkItemRefKinds, ref.Kind) {
		ref.Kind = RefKindOther
	}
	if ref.Relation == "" {
		ref.Relation = RelationRelated
	}
	if !slices.Contains(WorkItemRefRelations, ref.Relation) {
		return ref, fmt.Errorf("relation %s geçersiz: blocked_by, blocks, related ya da source olmalı", ref.Relation)
	}
	if ref.URL == "" && (ref.Kind != RefKindExternal || ref.Label == "") {
		return ref, errors.New("link adresi boş olamaz; yalnız external türünde adres boş olabilir ve etiket zorunludur")
	}
	if len([]rune(ref.Owner)) > RefOwnerMax || len([]rune(ref.Status)) > RefStatusMax || len([]rune(ref.Title)) > RefTitleMax {
		return ref, fmt.Errorf("owner en çok %d, status en çok %d, title en çok %d karakter olabilir", RefOwnerMax, RefStatusMax, RefTitleMax)
	}
	if ref.Since != "" {
		if _, err := time.Parse("2006-01-02", ref.Since); err != nil {
			if _, err = time.Parse(time.RFC3339, ref.Since); err != nil {
				return ref, errors.New("since ISO tarih (2026-12-02) ya da RFC3339 an olmalı")
			}
		}
	}
	ref.Type, ref.Color, ref.Icon = strings.TrimSpace(ref.Type), strings.ToLower(strings.TrimSpace(ref.Color)), strings.ToLower(strings.TrimSpace(ref.Icon))
	if err := ValidateRefStyle(ref.Type, ref.Color, ref.Icon); err != nil {
		return ref, err
	}
	if err := ValidateRefClear(ref); err != nil {
		return ref, err
	}
	ref.RefID = RefID(ref.Key, RefIdentity(ref.URL, ref.Label))
	return ref, nil
}

// WorkItemFieldChange bir alanın önceki ve sonraki değeridir (her değer 300 karaktere kesilir).
type WorkItemFieldChange struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// WorkItemUpdate madde kaydındaki bir değişikliğin zaman çizelgesi satırıdır; yalnız bir şey değişen yazımlar satır bırakır.
type WorkItemUpdate struct {
	ID        int64                 `json:"id"`
	Key       string                `json:"key"`
	At        time.Time             `json:"at"`
	SessionID string                `json:"session_id,omitempty"`
	Source    string                `json:"source"`
	Changes   []WorkItemFieldChange `json:"changes"`
	Summary   string                `json:"summary"`
}

// WorkItemRecordPatch madde kaydına uygulanacak değişikliktir: nil alanlara dokunulmaz, boş metin alanı temizler.
// AddRefs aynı URL'yi güncelleyerek ekler, RemoveRefs URL ile siler.
type WorkItemRecordPatch struct {
	Title         *string
	StatusNote    *string
	NextStep      *string
	Blocked       *bool
	BlockedReason *string
	BlockedBy     *string
	OpenPoints    *string
	WaitingOn     *string
	Details       *string
	// Phase AgentShell fazıdır; boş metin fazı Jira'dan türetmeye döndürür. Geçerli değerleri çağıran doğrular (workitems.ParsePhase), depo yeniden doğrular.
	Phase *string
	// StartedAt ve DoneAt açık başlangıç ve bitiş anıdır (2026-12-03 ya da RFC3339); boş metin açık değeri kaldırır ve türetilene döner.
	StartedAt *string
	DoneAt    *string
	LiveAt    *string
	// Steps maddenin sıralı planıdır; SetSteps açıksa listenin tamamını değiştirir (kimliksiz adım başlığa göre eşlenir, boş liste planı siler). Step tek adımın durumunu değiştirir.
	Steps      []WorkItemStepInput
	SetSteps   bool
	Step       *WorkItemStepMove
	AddRefs    []WorkItemRef
	RemoveRefs []string
}

// MaxWorkItemKeyLength bir madde anahtarının toplam en çok uzunluğudur (gerçek anahtarlar ~10 karakterdir; dev rakam dizileri anahtar sayılmaz).
const MaxWorkItemKeyLength = 32

var workItemKeyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]+-\d+$`)

// NormalizeWorkItemKey bir ajanın ya da kullanıcının yazdığı madde anahtarını doğrulamadan önce düzeltir: kenar boşlukları atılır ve yalnız ASCII
// harfler büyütülür ("hot-123" -> "HOT-123"). strings.ToUpper Türkçe ı'yı I'ya çevirip "hoıt-1"i başka bir anahtara (HOIT-1) dönüştürürdü; ı, İ, ş gibi
// harfler olduğu gibi kalır ve anahtar geçersiz sayılır. Anahtar alan her yer (daemon, MCP köprüsü, HTTP uçları) bu kuralı kullanır.
func NormalizeWorkItemKey(key string) string {
	b := []byte(strings.TrimSpace(key))
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

// ValidWorkItemKey anahtarın Jira biçiminde (HOT-123) ve en çok MaxWorkItemKeyLength karakter olup olmadığını söyler; normalleştirilmiş anahtar beklenir.
func ValidWorkItemKey(key string) bool {
	return len(key) <= MaxWorkItemKeyLength && workItemKeyPattern.MatchString(key)
}
