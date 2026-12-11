package workitems

import (
	"strings"
	"testing"
	"time"
)

var linkNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func repo(root, branch string, worktree bool, wrote time.Duration, seen time.Duration) RepoFact {
	f := RepoFact{Root: root, Branch: branch, LastSeenAt: linkNow.Add(-seen)}
	if worktree {
		f.WorktreeFolder = root[len(root)-len(lastSegment(root)):]
	}
	if wrote > 0 {
		f.WroteAt = linkNow.Add(-wrote)
	}
	return f
}

func lastSegment(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			return path[i+1:]
		}
	}
	return path
}

func TestResolvePrecedence(t *testing.T) {
	written := repo("/work/hotel", "feature/HOT-40499-badge", false, time.Hour, time.Minute)
	cases := []struct {
		name       string
		in         ResolveInput
		wantKey    string
		wantSource string
	}{
		{"explicit wins over everything", ResolveInput{Explicit: "HOT-1", Title: "HOT-2 başlık", Repos: []RepoFact{written}, LastCommitMessage: "HOT-3: x", JiraReads: map[string]int{"HOT-4": 9}}, "HOT-1", "explicit"},
		{"title wins over branch, commit and mention", ResolveInput{Title: "HOT-38017 Misafir badge", Repos: []RepoFact{written}, LastCommitMessage: "HOT-3: x", JiraReads: map[string]int{"HOT-4": 9}}, "HOT-38017", "title"},
		{"first key of several in the title", ResolveInput{Title: "ilk HOT-5 sonra HOT-6"}, "HOT-5", "title"},
		{"branch of the written repo", ResolveInput{Title: "anahtarsız", Repos: []RepoFact{written}, LastCommitMessage: "HOT-3: x"}, "HOT-40499", "branch"},
		{"worktree folder when the branch has no key", ResolveInput{Repos: []RepoFact{repo("/work/hotel-wt-HOT-7", "master", true, time.Hour, 0)}, LastCommitMessage: "HOT-3: x"}, "HOT-7", "worktree"},
		{"commit message when repos give nothing", ResolveInput{Repos: []RepoFact{repo("/work/plain", "master", false, time.Hour, 0)}, LastCommitMessage: "DEV-21545: index", JiraReads: map[string]int{"HOT-4": 2}}, "DEV-21545", "commit"},
		{"mention when only reads exist", ResolveInput{JiraReads: map[string]int{"HOT-4": 2, "HOT-8": 1}, JiraLastRead: map[string]time.Time{"HOT-4": linkNow, "HOT-8": linkNow}}, "HOT-4", "mention"},
		{"nothing matches", ResolveInput{Title: "anahtarsız sohbet", Repos: []RepoFact{repo("/work/plain", "master", false, time.Hour, 0)}}, "", ""},
		{"empty input", ResolveInput{}, "", ""},
	}
	for _, c := range cases {
		key, source := Resolve(c.in)
		if key != c.wantKey || source != c.wantSource {
			t.Errorf("%s: (%q, %q), want (%q, %q)", c.name, key, source, c.wantKey, c.wantSource)
		}
	}
}

func TestResolveOnlyUsesWrittenRepos(t *testing.T) {
	// Yalnız okunan (wrote_at boş) repo, dalı başka birinin maddesi olsa bile bağ üretmez.
	readOnly := repo("/projects/hotel", "feature/HOT-41156-encoin-payment-strip-accent", false, 0, time.Minute)
	if key, source := Resolve(ResolveInput{Title: "wingie sms whatsapp AgentShell sohbet takibi", Repos: []RepoFact{readOnly}}); key != "" || source != "" {
		t.Fatalf("okunan repo bağlamamalı: (%q, %q)", key, source)
	}
	// En son yazılan repo seçilir; okunması daha yeni olan başka repo sonucu değiştirmez.
	older := repo("/a", "feature/HOT-1-a", false, 3*time.Hour, 0)
	newer := repo("/b", "feature/HOT-2-b", false, time.Hour, 2*time.Hour)
	reader := repo("/c", "feature/HOT-3-c", false, 0, time.Second)
	if key, _ := Resolve(ResolveInput{Repos: []RepoFact{older, reader, newer}}); key != "HOT-2" {
		t.Fatalf("en son yazılan repo: %q", key)
	}
	// Anahtarsız yazılan repo atlanır: dalı anahtar veren en son yazılan repo kazanır (en son yazan değil).
	keyless := repo("/d", "main", false, time.Minute, 0)
	if key, source := Resolve(ResolveInput{Repos: []RepoFact{older, keyless}, LastCommitMessage: "HOT-9: x"}); key != "HOT-1" || source != "branch" {
		t.Fatalf("anahtarsız yazma dal bağını silmemeli: (%q, %q)", key, source)
	}
	// Dalı anahtarsız ama worktree klasörü anahtarlı repo da, daha eski anahtarlı bir dal reposunun önüne geçer.
	wt := repo("/work/hotel-wt-HOT-7", "master", true, 30*time.Minute, 0)
	if key, source := Resolve(ResolveInput{Repos: []RepoFact{older, wt, keyless}}); key != "HOT-7" || source != "worktree" {
		t.Fatalf("(%q, %q)", key, source)
	}
	// Hiçbir yazılan repo anahtar vermiyorsa sıradaki kaynaklara geçilir.
	if key, source := Resolve(ResolveInput{Repos: []RepoFact{keyless}, LastCommitMessage: "HOT-9: x"}); key != "HOT-9" || source != "commit" {
		t.Fatalf("(%q, %q)", key, source)
	}
}

func TestResolveMentionTiesBreakByMostRecentRead(t *testing.T) {
	in := ResolveInput{
		JiraReads:    map[string]int{"HOT-1": 3, "HOT-2": 3, "HOT-3": 1},
		JiraLastRead: map[string]time.Time{"HOT-1": linkNow.Add(-10 * time.Minute), "HOT-2": linkNow.Add(-time.Minute), "HOT-3": linkNow},
	}
	if key, source := Resolve(in); key != "HOT-2" || source != "mention" {
		t.Fatalf("(%q, %q)", key, source)
	}
	// Son okuma zamanı da eşitse (ya da bilinmiyorsa) sonuç anahtar sırasıyla kararlıdır.
	in.JiraLastRead = nil
	if key, _ := Resolve(in); key != "HOT-1" {
		t.Fatalf("kararlı seçim: %q", key)
	}
	// Sıfır ya da negatif sayılar sayılmaz.
	if key, _ := Resolve(ResolveInput{JiraReads: map[string]int{"HOT-1": 0}}); key != "" {
		t.Fatalf("sıfır okuma: %q", key)
	}
}

func TestResolveSkipsInvalidCandidatesAndTakesTheNextValidOne(t *testing.T) {
	valid := func(key string) bool { return len(key) <= 32 }
	long := "HOT-" + strings.Repeat("9", 40)
	// Başlıktaki anahtar geçersiz: dal kazanır. Aynı metinde sonraki geçerli anahtar da kullanılabilir.
	key, source := Resolve(ResolveInput{Title: long + " yatak", Repos: []RepoFact{repo("/r", "feature/HOT-5-x", false, time.Hour, time.Hour)}, Valid: valid})
	if key != "HOT-5" || source != "branch" {
		t.Fatalf("dal kazanmalı: %q %q", key, source)
	}
	key, source = Resolve(ResolveInput{Title: long + " ve HOT-6", Valid: valid})
	if key != "HOT-6" || source != "title" {
		t.Fatalf("başlıktaki sıradaki geçerli anahtar: %q %q", key, source)
	}
	key, source = Resolve(ResolveInput{LastCommitMessage: long, JiraReads: map[string]int{"HOT-7": 1}, Valid: valid})
	if key != "HOT-7" || source != "mention" {
		t.Fatalf("geçersiz commit anahtarı atlanmalı: %q %q", key, source)
	}
	if key, _ = Resolve(ResolveInput{Title: long, Valid: valid}); key != "" {
		t.Fatalf("hiç geçerli aday yok: %q", key)
	}
	// Valid verilmezse varsayılan domain.ValidWorkItemKey'dir (32 karakter sınırı dahil): doğrulama sessizce kapanmaz.
	if key, _ = Resolve(ResolveInput{Title: long}); key != "" {
		t.Fatalf("Valid nil iken varsayılan doğrulama uygulanmalı: %q", key)
	}
	if key, source = Resolve(ResolveInput{Title: long + " HOT-8"}); key != "HOT-8" || source != "title" {
		t.Fatalf("varsayılan doğrulama sıradaki geçerli anahtarı almalı: %q %q", key, source)
	}
}
