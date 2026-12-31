package runtime

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

type transcriptFixture struct {
	t    *testing.T
	root string
}

func newTranscripts(t *testing.T) transcriptFixture {
	return transcriptFixture{t, t.TempDir()}
}

func userLine(text string) string {
	raw, _ := json.Marshal(map[string]any{"type": "user", "timestamp": time.Now().UTC().Format(time.RFC3339Nano), "message": map[string]any{"role": "user", "content": text}})
	return string(raw)
}

func answerLine(id, text string, output int) string {
	raw, _ := json.Marshal(map[string]any{"type": "assistant", "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"message": map[string]any{"id": id, "model": "claude-opus-5-6", "content": []map[string]any{{"type": "text", "text": text}},
			"usage": map[string]any{"input_tokens": 100, "output_tokens": output}}})
	return string(raw)
}

func (f transcriptFixture) path(rel string) string { return filepath.Join(f.root, "proje", rel) }

func (f transcriptFixture) write(rel, content string) {
	f.t.Helper()
	path := f.path(rel)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// opus is the price of 100 input and `output` output tokens per answer.
func opus(answers, output int) float64 { return float64(answers*100*4+output*20) / 1e6 }

func chatUsage(t *testing.T, m *Manager) (calls int, cost float64) {
	t.Helper()
	usage, err := m.Usage(context.Background(), 1, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, day := range usage.Days {
		cost += day.Cost
	}
	for _, source := range usage.Sources {
		calls += source.Calls
	}
	return calls, cost
}

func chatHits(t *testing.T, m *Manager, query string) domain.SearchGroup {
	t.Helper()
	result, err := m.Search(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	return result.Groups[3]
}

func wantUsage(t *testing.T, m *Manager, calls int, cost float64) {
	t.Helper()
	if gotCalls, got := chatUsage(t, m); gotCalls != calls || math.Abs(got-cost) > 1e-12 {
		t.Fatalf("kullanım = %d %.8f, beklenen %d %.8f", gotCalls, got, calls, cost)
	}
}

func TestScanCountsOnlyWhatIsNew(t *testing.T) {
	m, _ := testManager(t, time.Second)
	ctx := context.Background()
	f := newTranscripts(t)
	scan := func() { m.scanTranscripts(ctx, f.root) }

	first := userLine("Ödeme neden bozuk?") + "\n" + answerLine("m1", "Bakıyorum", 5) + "\n"
	half := answerLine("m1", "Taksit hatası", 50)
	f.write("s1.jsonl", first+half[:40])
	scan()
	wantUsage(t, m, 1, opus(1, 5))
	if got := chatHits(t, m, "taksit"); got.Total != 0 {
		t.Fatalf("yarım satır okundu: %+v", got)
	}

	// Aynı yanıtın devamı sonraki turda gelir: çağrı artmaz, sayı en büyüğe çıkar.
	forked := strings.Replace(answerLine("m9", "kopya satır", 900), `"type":"assistant"`, `"forkedFrom":{"sessionId":"eski"},"type":"assistant"`, 1)
	f.write("s1.jsonl", first+half+"\n"+forked+"\n"+answerLine("m2", "Düzeldi", 7)+"\n")
	scan()
	scan()
	wantUsage(t, m, 2, opus(2, 57))
	if got := chatHits(t, m, "kopya"); got.Total != 0 {
		t.Fatalf("fork kopyası dizine girdi: %+v", got)
	}

	// Yardımcı ajan ana sohbete sayılır, aramaya girmez.
	f.write("s1/subagents/agent-1.jsonl", answerLine("h1", "yardımcının sözü", 3)+"\n")
	scan()
	wantUsage(t, m, 3, opus(3, 60))
	if got := chatHits(t, m, "yardimcinin"); got.Total != 0 {
		t.Fatalf("yardımcı satırı arandı: %+v", got)
	}

	// Küçülen dosya baştan okunur; diğer dosyanın satırları kalır.
	f.write("s1.jsonl", answerLine("m3", "Yeni başlangıç", 1)+"\n")
	scan()
	wantUsage(t, m, 2, opus(2, 4))
	if got := chatHits(t, m, "taksit"); got.Total != 0 {
		t.Fatalf("eski satır kaldı: %+v", got)
	}
	if got := chatHits(t, m, "baslangic"); got.Total != 1 {
		t.Fatalf("yeni satır yok: %+v", got)
	}

	// Silinen dosyanın kullanımı kalır, arama satırı gider.
	if err := os.Remove(f.path("s1.jsonl")); err != nil {
		t.Fatal(err)
	}
	scan()
	wantUsage(t, m, 2, opus(2, 4))
	if got := chatHits(t, m, "baslangic"); got.Total != 0 {
		t.Fatalf("silinen dosya arandı: %+v", got)
	}
}

func TestOldFilesAndReportedChecksAreSearchedButNotCounted(t *testing.T) {
	m, s := testManager(t, time.Second)
	ctx := context.Background()
	f := newTranscripts(t)
	f.write("eski.jsonl", answerLine("m1", "arşiv kaydı", 5)+"\n")
	old := time.Now().Add(-40 * 24 * time.Hour)
	_ = os.Chtimes(f.path("eski.jsonl"), old, old)
	if err := s.ReportSession(ctx, "kontrol", time.Time{}); err != nil {
		t.Fatal(err)
	}
	f.write("kontrol.jsonl", answerLine("m2", "takip bakışı", 5)+"\n")
	m.scanTranscripts(ctx, f.root)
	wantUsage(t, m, 0, 0)
	if chatHits(t, m, "arsiv").Total != 1 || chatHits(t, m, "takip").Total != 1 {
		t.Fatal("aramada yok")
	}
}

func TestSearchShowsEachChatOnceWithItsBestLine(t *testing.T) {
	m, _ := testManager(t, time.Second)
	f := newTranscripts(t)
	f.write("a.jsonl", userLine("İnternal ödeme hatası")+"\n"+userLine("ödemeler sonra yine konuşuldu")+"\n")
	f.write("b.jsonl", userLine("ödemelerde sorun yok")+"\n")
	m.scanTranscripts(context.Background(), f.root)
	got := chatHits(t, m, "Odeme")
	if got.Total != 2 || len(got.Hits) != 2 || got.Hits[0].ID != "a" || got.Hits[0].Text != "İnternal ödeme hatası" || got.Hits[1].ID != "b" || got.Hits[0].SessionID != "a" || got.Hits[0].At.IsZero() {
		t.Fatalf("%+v", got)
	}
	if got = chatHits(t, m, "internal ODE"); got.Total != 1 {
		t.Fatalf("iki sözcük = %+v", got)
	}
	if got = chatHits(t, m, `"OR" NOT *`); got.Total != 0 {
		t.Fatalf("sorgu sözdizimi sızdı: %+v", got)
	}
}

func TestTheScanLoopRunsInTheBackgroundAndStopsOnClose(t *testing.T) {
	m, _ := testManager(t, time.Second)
	dir := t.TempDir()
	f := transcriptFixture{t, filepath.Join(dir, "projects")}
	f.write("a.jsonl", userLine("arka plan taraması")+"\n")
	m.StartTranscriptScan(dir, nil)
	for deadline := time.Now().Add(5 * time.Second); m.Scanning(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("ilk tarama bitmedi")
		}
	}
	if chatHits(t, m, "tarama").Total != 1 {
		t.Fatal("taranmadı")
	}
	m.Close()
}
