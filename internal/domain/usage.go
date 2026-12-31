package domain

import (
	"cmp"
	"strings"
	"time"
	"unicode"
)

// Kullanım kaynakları: sohbet (id oturum), akış (id akış adı, step adım) ve takip kontrolü (id madde).
const (
	UsageChat  = "chat"
	UsageFlow  = "flow"
	UsageCheck = "check"
	UsageOther = "other"
)

// TokenCounts bir API yanıtının sayaçlarıdır. Write5m ve Write1h önbelleğe yazmanın iki süresidir.
type TokenCounts struct {
	Input, Write5m, Write1h, CacheRead, Output int64
}

// modelPrice milyon token başına liste fiyatıdır (USD); yalnız ağırlık olarak kullanılır.
type modelPrice struct{ input, output, read float64 }

var modelPrices = map[string]modelPrice{
	"haiku":  {0.10, 0.50, 0.01},
	"sonnet": {2, 10, 0.10},
	"opus":   {4, 20, 0.20},
	"fable":  {8, 40, 0.20},
}

// haikuLong Haiku'nun istemi bu sayıyı aşınca fiyatı beşe katlanır.
const haikuLong = 100_000

func modelFamily(model string) string {
	for family := range modelPrices {
		if strings.Contains(model, family) {
			return family
		}
	}
	return ""
}

// ModelCost bir yanıtın liste fiyatıdır. Tanınmayan model Sonnet sayılır.
func ModelCost(model string, t TokenCounts) float64 {
	family := modelFamily(model)
	price := modelPrices[cmp.Or(family, "sonnet")]
	cost := (float64(t.Input)*price.input + float64(t.Write5m)*price.input*1.25 + float64(t.Write1h)*price.input*2 +
		float64(t.CacheRead)*price.read + float64(t.Output)*price.output) / 1e6
	if family == "haiku" && t.Input+t.Write5m+t.Write1h+t.CacheRead > haikuLong {
		cost *= 5
	}
	return cost
}

// CanonicalModel model kimliğinden bağlam ekini ([1m]) ve tarih ekini atar.
func CanonicalModel(model string) string {
	model, _, _ = strings.Cut(model, "[")
	if i := strings.LastIndexByte(model, '-'); i > 0 && len(model)-i == 9 && strings.Trim(model[i+1:], "0123456789") == "" {
		model = model[:i]
	}
	return model
}

// ModelName modelin ekranda görünen adıdır: claude-opus-5-6 -> Opus 5.6.
func ModelName(model string) string {
	family := modelFamily(model)
	if family == "" {
		return model
	}
	var version []string
	for _, part := range strings.Split(CanonicalModel(model), "-") {
		if part != "" && strings.Trim(part, "0123456789") == "" {
			version = append(version, part)
		}
	}
	return strings.TrimSpace(strings.ToUpper(family[:1]) + family[1:] + " " + strings.Join(version, "."))
}

// ModelUsage bir claude çağrısının bir modeldeki toplamıdır.
type ModelUsage struct {
	Input      int64   `json:"input"`
	CacheWrite int64   `json:"cache_write"`
	CacheRead  int64   `json:"cache_read"`
	Output     int64   `json:"output"`
	Cost       float64 `json:"cost"`
}

type LimitWindow struct {
	Used     float64   `json:"used"`
	ResetsAt time.Time `json:"resets_at"`
}

type Limits struct {
	FiveHour *LimitWindow `json:"five_hour,omitempty"`
	SevenDay *LimitWindow `json:"seven_day,omitempty"`
}

// UsageReport `agentshell ask`in POST /api/usage gövdesidir. Account claude ayar klasörüdür.
type UsageReport struct {
	Flow    string                `json:"flow"`
	Step    string                `json:"step,omitempty"`
	Account string                `json:"account,omitempty"`
	Models  map[string]ModelUsage `json:"models,omitempty"`
	Limits  *Limits               `json:"limits,omitempty"`
}

type AccountLimits struct {
	Account string    `json:"account"`
	At      time.Time `json:"at"`
	Limits
}

type Usage struct {
	Since    time.Time       `json:"since"`
	Limits   []AccountLimits `json:"limits"`
	Models   []UsageModel    `json:"models"`
	Days     []UsageDay      `json:"days"`
	Sources  []UsageSource   `json:"sources"`
	Scanning bool            `json:"scanning"`
}

type UsageModel struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Share float64 `json:"share"`
}

// UsageDay bir günün (days=1 ise bir saatin) toplamıdır. Models o satırın içindeki oranlardır.
type UsageDay struct {
	Day    string             `json:"day"`
	Cost   float64            `json:"cost"`
	Models map[string]float64 `json:"models"`
}

type UsageSource struct {
	Source string             `json:"source"`
	ID     string             `json:"id"`
	Title  string             `json:"title"`
	Share  float64            `json:"share"`
	Calls  int                `json:"calls"`
	Models map[string]float64 `json:"models"`
	Steps  []UsageStep        `json:"steps"`
}

type UsageStep struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Model string  `json:"model"`
	Share float64 `json:"share"`
	Calls int     `json:"calls"`
}

// Arama grupları, gösterildikleri sırayla.
const (
	SearchWorkItem = "work_item"
	SearchLounge   = "lounge"
	SearchPage     = "page"
	SearchChat     = "chat"
)

type SearchResult struct {
	Groups   []SearchGroup `json:"groups"`
	Scanning bool          `json:"scanning"`
}

type SearchGroup struct {
	Kind  string      `json:"kind"`
	Total int         `json:"total"`
	Hits  []SearchHit `json:"hits"`
}

type SearchHit struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Text      string    `json:"text"`
	At        time.Time `json:"at"`
	SessionID string    `json:"session_id"`
	MessageID int64     `json:"message_id"`
}

// foldRune aramada büyük küçük harfi ve aksanları yok sayar. Birleşen işaretler için 0 döner.
func foldRune(r rune) rune {
	if unicode.Is(unicode.Mn, r) {
		return 0
	}
	switch r = unicode.ToLower(r); r {
	case 'ı', 'î', 'í', 'ì', 'ï':
		return 'i'
	case 'ö', 'ó', 'ò', 'ô', 'õ':
		return 'o'
	case 'ü', 'ú', 'ù', 'û':
		return 'u'
	case 'ş':
		return 's'
	case 'ç':
		return 'c'
	case 'ğ':
		return 'g'
	case 'â', 'á', 'à', 'ä', 'ã':
		return 'a'
	case 'é', 'è', 'ê', 'ë':
		return 'e'
	case 'ñ':
		return 'n'
	}
	return r
}

// Fold metni arama biçimine getirir: "İnternal Ödeme" -> "internal odeme".
func Fold(text string) string {
	return strings.Map(func(r rune) rune {
		if r = foldRune(r); r == 0 {
			return -1
		}
		return r
	}, text)
}

const (
	searchTermsMax = 8
	snippetBefore  = 60
	snippetRunes   = 160
)

// SearchQuery aranan sözcüklerdir; hepsi geçmelidir ve sözcük başı yeter.
type SearchQuery struct{ Terms []string }

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Mn, r)
}

// words metnin sözcüklerini arama biçiminde ve ilk harfinin rune sırasıyla verir.
func words(text []rune, each func(word string, at int)) {
	var word strings.Builder
	start := 0
	for i := 0; i <= len(text); i++ {
		if i < len(text) && isWordRune(text[i]) {
			if word.Len() == 0 {
				start = i
			}
			if r := foldRune(text[i]); r != 0 {
				word.WriteRune(r)
			}
			continue
		}
		if word.Len() > 0 {
			each(word.String(), start)
			word.Reset()
		}
	}
}

// NewSearchQuery sorguyu sözcüklerine ayırır; tek harflik sorgu boş sayılır.
func NewSearchQuery(text string) SearchQuery {
	var q SearchQuery
	length := 0
	words([]rune(text), func(word string, _ int) {
		if len(q.Terms) < searchTermsMax {
			q.Terms = append(q.Terms, word)
			length += len([]rune(word))
		}
	})
	if length < 2 {
		q.Terms = nil
	}
	return q
}

// SearchMatch bir metinde bulunanlardır: Found sözcük başı tutan, Exact tam tutan sorgu sözcükleri (bit olarak); First ilk eşleşmenin rune sırası.
type SearchMatch struct {
	Found, Exact uint
	First        int
}

func (q SearchQuery) all() uint { return 1<<len(q.Terms) - 1 }

// All bütün sorgu sözcüklerinin bulunup bulunmadığını söyler.
func (q SearchQuery) All(m SearchMatch) bool { return len(q.Terms) > 0 && m.Found == q.all() }

// AllExact bütün sorgu sözcüklerinin tam sözcük olarak bulunup bulunmadığını söyler.
func (q SearchQuery) AllExact(m SearchMatch) bool { return len(q.Terms) > 0 && m.Exact == q.all() }

func (q SearchQuery) Match(text string) SearchMatch {
	m := SearchMatch{First: -1}
	words([]rune(text), func(word string, at int) {
		for i, term := range q.Terms {
			if !strings.HasPrefix(word, term) {
				continue
			}
			m.Found |= 1 << i
			if word == term {
				m.Exact |= 1 << i
			}
			if m.First < 0 {
				m.First = at
			}
		}
	})
	return m
}

// Snippet eşleşmenin çevresindeki tek satırlık parçadır.
func Snippet(text string, at int) string {
	runes := []rune(text)
	start := min(max(0, at-snippetBefore), len(runes))
	end := min(len(runes), start+snippetRunes)
	out := strings.Join(strings.Fields(string(runes[start:end])), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}
