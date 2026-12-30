package domain

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	watcherNotesMax   = 15
	watcherWorkingMax = 10
	watcherDetailMax  = 2000
)

var (
	// ErrWatcher geçersiz bir nöbetçi kaydıdır.
	ErrWatcher  = errors.New("geçersiz nöbetçi kaydı")
	watcherName = regexp.MustCompile(`^[a-z0-9-]{1,30}$`)
	watcherTone = map[string]bool{"": true, "bad": true, "good": true, "unsure": true}
)

// WatcherNote nöbetçinin bulduğu bir şeydir. Tone sonucun rengidir: bad gerçek sorun, good temiz, unsure belirsiz.
type WatcherNote struct {
	At     time.Time `json:"at"`
	Text   string    `json:"text"`
	Detail string    `json:"detail,omitempty"`
	Tone   string    `json:"tone,omitempty"`
	URL    string    `json:"url,omitempty"`
}

// Watcher arkada bakan bir betiğin son durumudur; betik her turda yazar. Yalnız bellekte durur: AgentShell yeniden açılınca ilk turda geri gelir.
type Watcher struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	// Live değilse bakar ve not alır, kimseye bir şey göndermez.
	Live bool `json:"live"`
	// Revises nöbetçinin açtığı kartlardaki "Düzelttir" isteklerini kendisinin beklediğini söyler; değilse istek bekleyen sohbete gider.
	Revises bool `json:"revises,omitempty"`
	// EverySeconds bir sonraki yazıma kadar geçecek süredir; bu süre çok aşıldıysa nöbetçi durmuştur.
	EverySeconds int `json:"every_seconds"`
	// Resting gece gibi bakılmayan zamanın açıklaması, Error son bakışın hatasıdır.
	Resting string `json:"resting,omitempty"`
	Error   string `json:"error,omitempty"`
	// Working arkada süren işlerdir.
	Working []string      `json:"working,omitempty"`
	Notes   []WatcherNote `json:"notes"`
	// LookedAt son başarılı bakış, CheckedAt son yazımdır.
	LookedAt  time.Time `json:"looked_at"`
	CheckedAt time.Time `json:"checked_at"`
}

const watcherSession = "watcher:"

// EventKindNews nöbetçinin bir işi ilerleten haberidir: Meydan'a yazılır ve kararları bekleyen sohbeti (lounge wait -replies) uyandırır.
const EventKindNews = "news"

// WatcherSession nöbetçinin Meydan'da ve kartlarda sohbet kimliği yerine kullandığı addır (AGENTSHELL_WATCHER).
func WatcherSession(name string) string { return watcherSession + name }

// WatcherOf kimlik bir nöbetçininse adını döner.
func WatcherOf(id string) (name string, ok bool) { return strings.CutPrefix(id, watcherSession) }

// NormalizeWatcher kaydı denetler ve metinleri kısaltır. Not adresi panelde tıklanır: yalnız https kabul edilir.
func NormalizeWatcher(w Watcher) (Watcher, error) {
	w.Title = shorten(w.Title, 40)
	if !watcherName.MatchString(w.Name) || w.Title == "" {
		return w, fmt.Errorf("%w: name (a-z, 0-9, -) ve title gerekli", ErrWatcher)
	}
	if w.EverySeconds <= 0 {
		return w, fmt.Errorf("%w: every_seconds sıfırdan büyük olmalı", ErrWatcher)
	}
	w.Resting, w.Error = shorten(w.Resting, 200), shorten(w.Error, 300)
	w.Working = append([]string{}, w.Working[:min(len(w.Working), watcherWorkingMax)]...)
	for i := range w.Working {
		w.Working[i] = shorten(w.Working[i], 200)
	}
	w.Notes = append([]WatcherNote{}, w.Notes[:min(len(w.Notes), watcherNotesMax)]...)
	for i := range w.Notes {
		note := &w.Notes[i]
		note.Text = shorten(note.Text, 200)
		note.Detail = cut(strings.TrimSpace(note.Detail), watcherDetailMax)
		if note.Text == "" || !watcherTone[note.Tone] {
			return w, fmt.Errorf("%w: notta text gerekli, tone bad, good ya da unsure olabilir", ErrWatcher)
		}
		if note.URL != "" && !httpsLink(note.URL) {
			return w, fmt.Errorf("%w: adres https olmalı", ErrWatcher)
		}
	}
	return w, nil
}

// shorten metni tek satıra indirir ve en çok limit harfte keser.
func shorten(text string, limit int) string {
	return cut(strings.Join(strings.Fields(text), " "), limit)
}

// httpsLink panelde tıklanabilecek adresi tanır.
func httpsLink(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil
}

func cut(text string, limit int) string {
	if utf8.RuneCountInString(text) > limit {
		return string([]rune(text)[:limit-1]) + "…"
	}
	return text
}
