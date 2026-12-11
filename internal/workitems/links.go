package workitems

import (
	"sort"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

// RepoFact bir konuşmanın dokunduğu bir repoyu ve bağ çözücünün ihtiyaç duyduğu bilgileri taşır. WroteAt sıfırsa konuşma o repoda
// hiç yazmamıştır (yalnız okumuştur). WorktreeFolder yalnız bağlı bir worktree için dolu olan klasör adıdır.
type RepoFact struct {
	Root           string
	Branch         string
	WorktreeFolder string
	WroteAt        time.Time
	LastSeenAt     time.Time
}

// ResolveInput bağ çözücünün girdisidir. JiraReads son bir saatte konuşmanın Jira'da okuduğu ya da geçiş yaptığı anahtarların
// sayısıdır; eşitlikte JiraLastRead'deki son okuma zamanı belirler.
type ResolveInput struct {
	Explicit          string
	Title             string
	Repos             []RepoFact
	LastCommitMessage string
	JiraReads         map[string]int
	JiraLastRead      map[string]time.Time
	// Valid aday anahtarların toplanırken doğrulanmasını sağlar: geçersiz yüksek öncelikli anahtar atlanır, sıradaki geçerli kaynak kazanır. nil ise domain.ValidWorkItemKey kullanılır.
	Valid func(key string) bool
}

// Resolve bir konuşmanın hangi iş maddesine bağlı olduğunu saf biçimde hesaplar. Öncelik: açık (explicit) bağ, başlıktaki anahtar,
// en son YAZILAN (dalı ya da worktree klasörü anahtar veren) reponun dalındaki, sonra worktree klasöründeki anahtar, son commit mesajındaki anahtar,
// son saatte Jira'da en çok okunan anahtar (zayıf, "tahmini"). Yalnız okunan repo (WroteAt sıfır) dalı başka birinin maddesi
// olsa bile bağ üretmez: paylaşılan bir checkout'a bakmak o maddeye çalışmak değildir. Hiçbiri uymazsa ("", "") döner.
func Resolve(in ResolveInput) (key, source string) {
	if in.Valid == nil {
		in.Valid = domain.ValidWorkItemKey // doğrulayıcı unutulursa doğrulama sessizce kapanmaz
	}
	if in.Explicit != "" && (in.Valid == nil || in.Valid(in.Explicit)) {
		return in.Explicit, domain.LinkSourceExplicit
	}
	if k := agents.ExtractValidKey(in.Title, in.Valid); k != "" {
		return k, domain.LinkSourceTitle
	}
	for _, repo := range writtenNewestFirst(in.Repos) {
		if k := agents.ExtractValidKey(repo.Branch, in.Valid); k != "" {
			return k, domain.LinkSourceBranch
		}
		if k := agents.ExtractValidKey(repo.WorktreeFolder, in.Valid); k != "" {
			return k, domain.LinkSourceWorktree
		}
	}
	if k := agents.ExtractValidKey(in.LastCommitMessage, in.Valid); k != "" {
		return k, domain.LinkSourceCommit
	}
	if k := mostRead(validReads(in.JiraReads, in.Valid), in.JiraLastRead); k != "" {
		return k, domain.LinkSourceMention
	}
	return "", ""
}

// writtenNewestFirst yazılan repoları (WroteAt dolu) en son yazılandan eskiye sıralar (eşitlikte daha yeni görülen, sonra kök yolu).
// Çözücü bunlar arasında dalı ya da worktree klasörü bir anahtar veren ilkini alır: anahtarsız bir repoya yazmak (ör. notlar
// ya da main'deki bir araç deposu) daha önce kurulmuş dal bağını silmez.
func writtenNewestFirst(repos []RepoFact) []RepoFact {
	out := make([]RepoFact, 0, len(repos))
	for _, r := range repos {
		if !r.WroteAt.IsZero() {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.WroteAt.Equal(b.WroteAt) {
			return a.WroteAt.After(b.WroteAt)
		}
		if !a.LastSeenAt.Equal(b.LastSeenAt) {
			return a.LastSeenAt.After(b.LastSeenAt)
		}
		return a.Root < b.Root
	})
	return out
}

// validReads Valid verildiyse yalnız geçerli anahtarların okuma sayılarını döner.
func validReads(counts map[string]int, valid func(string) bool) map[string]int {
	if valid == nil {
		return counts
	}
	out := make(map[string]int, len(counts))
	for k, n := range counts {
		if valid(k) {
			out[k] = n
		}
	}
	return out
}

// mostRead en çok okunan anahtarı döner; eşitlikte en son okunan, o da eşitse anahtar sırasındaki ilk.
func mostRead(counts map[string]int, last map[string]time.Time) string {
	keys := make([]string, 0, len(counts))
	for k, n := range counts {
		if n > 0 {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	best := keys[0]
	for _, k := range keys[1:] {
		if counts[k] > counts[best] || (counts[k] == counts[best] && last[k].After(last[best])) {
			best = k
		}
	}
	return best
}
