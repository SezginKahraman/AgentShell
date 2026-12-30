package domain

import (
	"errors"
	"hash/fnv"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Meydan mesajının türleri: agent (bir ajan yazdı), user (panelden kullanıcı yazdı), event (AgentShell'in gördüğü önemli adım).
const (
	LoungeKindAgent = "agent"
	LoungeKindUser  = "user"
	LoungeKindEvent = "event"
)

// LoungeSystemName AgentShell'in kendi yazdığı satırların adıdır (takip sonucu, sabah özeti). Ayrılmış addır: hiçbir ajan kullanamaz.
const LoungeSystemName = "AgentShell"

const (
	// LoungeMaxText ajan mesajının sınırıdır (uzunu sayfa olur); kullanıcının yazdığına sınır yoktur.
	LoungeMaxText = 500
	loungeNickMin = 3
	loungeNickMax = 20
)

// LoungeMessage ortak sohbetin (Meydan) tek satırıdır.
type LoungeMessage struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	SessionID string    `json:"session_id,omitempty"`
	// Nickname sahibi bilinen mesajda oturumun güncel takma adıdır; bilinmeyende göndericinin yazdığı addır.
	Nickname string `json:"nickname"`
	// Verified mesajın hangi sohbetten geldiğinin bilindiğini söyler.
	Verified bool   `json:"verified"`
	Text     string `json:"text"`
	WorkItem string `json:"work_item,omitempty"`
	ReplyTo  int64  `json:"reply_to,omitempty"`
	// AnswersUser ajanın kullanıcının mesajına verdiği cevaptır. Soru kartı sayılmaz: o kendi yolundan bildirilir ve bekleyenlerde durur.
	AnswersUser bool `json:"-"`
	// EventKind yalnız event satırlarında doludur (mr, tag, deploy, jira_transition).
	EventKind string `json:"event_kind,omitempty"`
	// Page mesajın eklediği ya da güncellediği sayfadır; sayfa silindiyse boştur.
	Page *LoungePageRef `json:"page,omitempty"`
	// Question doluysa mesaj kullanıcıdan cevap bekleyen (ya da cevaplanmış) bir karttır.
	Question *LoungeQuestion `json:"question,omitempty"`
	// Asked bu kullanıcı mesajının cevapladığı sorunun metnidir; yalnız iletim için okunur.
	Asked string `json:"-"`
	// Targets kullanıcının @ad ile seslendiği sohbetlerdir; boşsa mesaj herkesedir. To aynı sohbetlerin güncel adlarıdır.
	Targets []string `json:"-"`
	To      []string `json:"to,omitempty"`
	// SeenBy kullanıcı mesajının iletildiği sohbetlerin adlarıdır.
	SeenBy []string `json:"seen_by,omitempty"`
	// Wake boştaki alıcının uyandırılma durumudur (ad -> WakeRinging, WakeClosed, WakeFailed); mesajı almış olan burada yoktur.
	Wake map[string]string `json:"wake,omitempty"`
	// DoneAt konuşmanın "bakıldı" diye ayrıldığı zamandır, DoneBy ayıran ajanın adı (kullanıcı ayırdıysa boş). Akışta görünmez, yeni cevap gelince geri döner.
	DoneAt *time.Time `json:"done_at,omitempty"`
	DoneBy string     `json:"done_by,omitempty"`
}

// UserSeen kullanıcının neyi gördüğüdür: UpTo'ya kadar gelen ajan mesajlarından yalnız Missed hiçbir pencerede ekrana girmedi. UpTo 0 ise kayıt yoktur.
type UserSeen struct {
	UpTo   int64   `json:"up_to"`
	Missed []int64 `json:"missed"`
}

// Unseen mesajın kullanıcının ekranına daha girmediğini söyler.
func (s UserSeen) Unseen(id int64) bool { return id > s.UpTo || slices.Contains(s.Missed, id) }

// Merge iki pencerenin kaydını birleştirir: birinde görülen mesaj görülmüştür.
func (s UserSeen) Merge(other UserSeen) UserSeen {
	older, newer := s, other
	if older.UpTo > newer.UpTo {
		older, newer = newer, older
	}
	missed := []int64{}
	for _, id := range newer.Missed {
		if id > older.UpTo || slices.Contains(older.Missed, id) {
			missed = append(missed, id)
		}
	}
	return UserSeen{UpTo: newer.UpTo, Missed: missed}
}

// Kullanıcının seslendiği, boştaki sohbetin uyandırılma durumları.
const (
	WakeRinging = "ringing"
	WakeClosed  = "closed"
	WakeFailed  = "failed"
)

const loungeNameMax = 60

var (
	loungeNameNoise = regexp.MustCompile(`https?://\S+|\b[A-Z][A-Z0-9]+-\d+\b`)
	loungeNameEdge  = " \t,;:.-–·|/"
)

const shortNameMax = 28

// ShortLoungeName sohbet başlığından okunur kısa bir ad çıkarır: adresler ve madde anahtarları (yanında zaten görünür) atılır, ilk virgülden ya da kelime
// sınırından kesilir. Geriye bir şey kalmazsa başlığın kendisi kullanılır.
func ShortLoungeName(title string) string {
	name := strings.Trim(strings.Join(strings.Fields(loungeNameNoise.ReplaceAllString(title, " ")), " "), loungeNameEdge)
	if name == "" {
		name = strings.TrimSpace(title)
	}
	if first := strings.Trim(strings.SplitN(name, ",", 2)[0], loungeNameEdge); utf8.RuneCountInString(first) >= 6 {
		name = first
	}
	runes := []rune(name)
	if len(runes) <= shortNameMax {
		return name
	}
	cut := string(runes[:shortNameMax+1])
	if at := strings.LastIndex(cut, " "); at > shortNameMax/2 {
		return strings.Trim(cut[:at], loungeNameEdge)
	}
	return string(runes[:shortNameMax])
}

// CleanLoungeName kullanıcının bir sohbete verdiği adı düzeltir: boşluklar teke iner; satır sonu ve @ kullanılamaz.
func CleanLoungeName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) > loungeNameMax {
		return "", errors.New("ad en çok 60 karakter olabilir")
	}
	if strings.ContainsAny(name, "@<>") {
		return "", errors.New("ad @, < ve > içeremez")
	}
	if reservedNicknames[FoldNickname(name)] && FoldNickname(name) != "agentshell" {
		return "", errors.New("bu ad ayrılmış, başka bir ad seç")
	}
	return name, nil
}

var mentionStart = regexp.MustCompile(`(?:^|\s)@([\p{L}\p{N}][^\s/@]*)`)

// MistypedMention tanınmayan bir @sözcüğün ad yazım hatası sayılıp sayılmayacağını söyler: metin onunla başlıyorsa ya da bilinen bir adla aynı üç harfle
// başlıyorsa evet. "@Override ekledim" gibi metinler, e-posta ve @kapsam/paket sayılmaz.
func MistypedMention(text string, names []string) bool {
	if strings.HasPrefix(text, "@") {
		return true
	}
	for _, m := range mentionStart.FindAllStringSubmatch(text, -1) {
		word := []rune(FoldNickname(m[1]))
		if len(word) < 3 {
			continue
		}
		for _, name := range names {
			if strings.HasPrefix(FoldNickname(name), string(word[:3])) {
				return true
			}
		}
	}
	return false
}

var mentionAll = regexp.MustCompile(`(?i)(?:^|[\s(])@(?:all|herkes)(?:$|[^\p{L}\p{N}_])`)

// MentionsAll metnin @all ya da @herkes ile bütün ajanlara seslendiğini söyler.
func MentionsAll(text string) bool { return mentionAll.MatchString(text) }

// MentionedNames metinde @ ile seslenilen adları döner. Adlar boşluk içerebilir: her @ için uyan en uzun ad seçilir; büyük/küçük ve Türkçe harf farkı yok sayılır.
func MentionedNames(text string, names []string) map[string]bool {
	out, window := map[string]bool{}, 0
	for _, name := range names {
		window = max(window, 2*len(name)+8) // aynı harf metinde iki kat yer tutabilir (s, ş)
	}
	for i, r := range text {
		if r != '@' {
			continue
		}
		rest := FoldNickname("x" + text[i+1:min(len(text), i+1+window)])[1:] // x: katlama baştaki boşluğu kırpmasın
		best := ""
		for _, name := range names {
			fold := FoldNickname(name)
			if fold == "" || !strings.HasPrefix(rest, fold) || len(fold) < len(FoldNickname(best)) {
				continue
			}
			next, _ := utf8.DecodeRuneInString(rest[len(fold):])
			if len(rest) == len(fold) || (!unicode.IsLetter(next) && !unicode.IsDigit(next)) {
				best = name
			}
		}
		if best != "" {
			out[best] = true
		}
	}
	return out
}

var reservedNicknames = map[string]bool{"sen": true, "kullanici": true, "user": true, "agentshell": true, "sistem": true, "system": true, "anonim": true, "all": true, "herkes": true}

// turkishASCII Türkçe harfleri aksansız karşılığına çevirir.
var turkishASCII = strings.NewReplacer("İ", "i", "I", "i", "ı", "i", "Ş", "s", "ş", "s", "Ğ", "g", "ğ", "g", "Ü", "u", "ü", "u", "Ö", "o", "ö", "o", "Ç", "c", "ç", "c")

// FoldNickname takma adları karşılaştırmak için tek biçime indirir: büyük/küçük harf ve Türkçe harf farkı yok sayılır.
func FoldNickname(nick string) string {
	return strings.ToLower(turkishASCII.Replace(strings.TrimSpace(nick)))
}

// ValidateNickname takma adın biçimini denetler: 3-20 harf, rakam ya da alt çizgi; ayrılmış adlar kullanılamaz.
func ValidateNickname(nick string) error {
	if n := utf8.RuneCountInString(nick); n < loungeNickMin || n > loungeNickMax {
		return errors.New("nickname 3-20 karakter olmalı")
	}
	for _, r := range nick {
		// Yalnız Latin harfleri: başka alfabenin aynı görünen harfiyle var olan bir ad taklit edilemez.
		if r != '_' && !unicode.Is(unicode.Latin, r) && (r < '0' || r > '9') {
			return errors.New("nickname yalnız harf, rakam ve alt çizgi içerebilir")
		}
	}
	if reservedNicknames[FoldNickname(nick)] {
		return errors.New("bu nickname ayrılmış, başka bir ad seç")
	}
	return nil
}

// Kelimeler kişi adı ya da soyadı olarak kullanılmayanlardan seçilir (kayıtlarda gerçek kişi adı görünmemeli).
var (
	nickAdjectives = []string{"Hızlı", "Sakin", "Neşeli", "Gözüpek", "Uykusuz", "Meraklı", "Çevik", "Dalgın", "Şanslı", "Sessiz", "Parlak", "İnatçı", "Kurnaz", "Gezgin", "Titiz", "Turbo"}
	nickAnimals    = []string{"Martı", "Tilki", "Vaşak", "Kirpi", "Penguen", "Baykuş", "Zebra", "Sincap", "Panda", "Flamingo", "Kunduz", "Ahtapot", "Leylek", "Rakun", "Porsuk", "Kedi"}
)

// GeneratedNickname oturum kimliğinden kararlı bir takma ad üretir; attempt çakışmada sıradaki adı verir, bütün adlar doluysa sona sayı ekler.
func GeneratedNickname(sessionID string, attempt int) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(sessionID))
	total := len(nickAdjectives) * len(nickAnimals)
	i := (int(h.Sum32()%uint32(total)) + attempt*37) % total // 37 toplamla (256) aralarında asal: her deneme farklı bir ad verir
	nick := nickAdjectives[i/len(nickAnimals)] + nickAnimals[i%len(nickAnimals)]
	if round := attempt / total; round > 0 {
		nick += strconv.Itoa(round + 1)
	}
	return nick
}
