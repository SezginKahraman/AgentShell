package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixturePage(t *testing.T, name string, limit int) TranscriptPage {
	t.Helper()
	page, err := ReadTranscriptPage(filepath.Join("testdata", "transcripts", name), "", limit)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func roles(page TranscriptPage) string {
	var out []string
	for _, m := range page.Messages {
		role := m.Role
		if m.Sidechain {
			role += "*"
		}
		out = append(out, role)
	}
	return strings.Join(out, ",")
}

func TestTranscriptPairsToolCalls(t *testing.T) {
	page := fixturePage(t, "basic.jsonl", 100)
	if got := roles(page); got != "user,assistant,tool,tool,assistant,user,assistant" {
		t.Fatalf("roller: %s", got)
	}
	m := page.Messages
	if m[0].Text != "Testleri çalıştır ve sonucu söyle" || m[0].UUID != "u1" || m[0].ParentUUID != "a0" || m[0].At.IsZero() {
		t.Errorf("kullanıcı mesajı: %+v", m[0])
	}
	// Düşünce bloğu ve meta satır görünmez.
	for _, msg := range m {
		if strings.Contains(msg.Text, "gizli düşünce") || strings.Contains(msg.Text, "system-reminder") {
			t.Errorf("gizli ya da meta metin göründü: %+v", msg)
		}
	}
	bash := m[2]
	if bash.Tool == nil || bash.Tool.Name != "Bash" || bash.Tool.ID != "toolu_1" || bash.Result == nil || bash.Result.ToolUseID != "toolu_1" || bash.Result.IsError {
		t.Fatalf("Bash çağrısı ve sonucu aynı mesajda olmalı: %+v", bash)
	}
	if !strings.HasPrefix(bash.Result.Preview, "ok  \texample/a") || !strings.Contains(bash.Result.Preview, "example/b") {
		t.Errorf("önizleme: %q", bash.Result.Preview)
	}
	// Özet maskelenir; ham girdi ayrıntı görünümü için kalır.
	if strings.Contains(bash.Tool.InputSummary, "supersecretvalue123") || !strings.Contains(bash.Tool.InputSummary, "go test") {
		t.Errorf("özet gizli değeri taşımamalı: %q", bash.Tool.InputSummary)
	}
	if !strings.Contains(string(bash.Tool.Input), "supersecretvalue123") {
		t.Errorf("ham girdi korunmalı: %s", bash.Tool.Input)
	}
	// Aynı satırdaki tool_use ve metin ayrı mesajlardır; UUID'ler benzersizdir.
	read, followText := m[3], m[4]
	if read.Tool == nil || read.Tool.Name != "Read" || read.Result == nil || !read.Result.IsError || read.Result.Preview != "package a\n[görsel]" {
		t.Errorf("Read: %+v", read)
	}
	if followText.Text != "İki dosya okuyorum." || followText.UUID != "a4#2" || read.UUID != "a4" {
		t.Errorf("aynı satırdan ikinci mesaj: %+v %+v", read, followText)
	}
	if m[5].Text != "Görseli de bak\n\n[görsel]" || m[6].Text != "Bitti." {
		t.Errorf("görsel yer tutucusu: %q %q", m[5].Text, m[6].Text)
	}
	seen := map[string]bool{}
	for _, msg := range m {
		if seen[msg.UUID] {
			t.Errorf("UUID tekrarı: %s", msg.UUID)
		}
		seen[msg.UUID] = true
	}
	if page.Next != "" {
		t.Errorf("tek sayfa: next %q", page.Next)
	}
}

func TestTranscriptResultWithoutItsCallRendersAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orphan.jsonl")
	line := `{"type":"user","uuid":"u9","isSidechain":false,"timestamp":"2026-12-09T10:00:00Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_old","content":"eski sonuç","is_error":false}]}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := ReadTranscriptPage(path, "", 10)
	if err != nil || len(page.Messages) != 1 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if m := page.Messages[0]; m.Role != RoleTool || m.Tool != nil || m.Result == nil || m.Result.ToolUseID != "toolu_old" || m.Result.Preview != "eski sonuç" {
		t.Fatalf("m = %+v", m)
	}
}

func TestTranscriptSkipsUnknownLines(t *testing.T) {
	dir := t.TempDir()
	lines := []string{
		`{"type":"queue-operation","operation":"enqueue"}`, `{"type":"mode","mode":"default"}`, `{"type":"custom-title","customTitle":"x"}`, `{"type":"ai-title","aiTitle":"y"}`,
		`{"type":"agent-name","agentName":"z"}`, `{"type":"pr-link","url":"https://x"}`, `{"type":"api-request"}`, `{"type":"system","subtype":"hook"}`,
		`{"type":"attachment","attachment":{}}`, `{"type":"file-history-snapshot"}`, `{"type":"last-prompt"}`, `{"type":"brand-new-type-2.2"}`,
		`not json`, `{"type":"user"`, `[1,2,3]`, `{"type":"user","message":"bozuk"}`, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"x"}]},"uuid":"t"}`,
		`{"type":"user","message":{"role":"user","content":"   "},"uuid":"blank"}`, ``,
	}
	path := filepath.Join(dir, "unknown.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := ReadTranscriptPage(path, "", 50)
	if err != nil || len(page.Messages) != 0 || page.Next != "" {
		t.Fatalf("hiçbiri görünür olmamalı: %+v err=%v", page, err)
	}
	// Boş dosya da hata değildir.
	empty := filepath.Join(dir, "empty.jsonl")
	_ = os.WriteFile(empty, nil, 0o600)
	if page, err = ReadTranscriptPage(empty, "", 50); err != nil || len(page.Messages) != 0 {
		t.Fatalf("boş dosya: %+v %v", page, err)
	}
	// Yol hataları: olmayan dosya, .jsonl olmayan dosya ve klasör ErrTranscriptUnavailable döner; bozuk imleç ErrTranscriptCursor.
	other := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(other, []byte("x"), 0o600)
	for _, p := range []string{filepath.Join(dir, "yok.jsonl"), other, dir} {
		if _, err = ReadTranscriptPage(p, "", 10); !errors.Is(err, ErrTranscriptUnavailable) {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, cursor := range []string{"abc", "-1", "99999999"} {
		if _, err = ReadTranscriptPage(path, cursor, 10); !errors.Is(err, ErrTranscriptCursor) {
			t.Errorf("imleç %q: %v", cursor, err)
		}
	}
}

// writeMessages n mesajlık, satır başına bodyBytes baytlık bir konuşma dosyası yazar ve satırların uuid listesini döner.
func writeMessages(t *testing.T, n, bodyBytes int) (string, []string) {
	t.Helper()
	var buf bytes.Buffer
	var uuids []string
	body := strings.Repeat("ş", bodyBytes/2)
	for i := 0; i < n; i++ {
		uuid := fmt.Sprintf("m%05d", i)
		uuids = append(uuids, uuid)
		kind, role := "user", "user"
		if i%2 == 1 {
			kind, role = "assistant", "assistant"
		}
		fmt.Fprintf(&buf, `{"type":%q,"uuid":%q,"isSidechain":false,"timestamp":"2026-12-09T10:00:00Z","message":{"role":%q,"content":[{"type":"text","text":%q}]}}`+"\n", kind, uuid, role, fmt.Sprintf("%05d %s", i, body))
	}
	path := filepath.Join(t.TempDir(), "long.jsonl")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, uuids
}

func collect(t *testing.T, path string, limit int) []string {
	t.Helper()
	var pages [][]string
	cursor := ""
	for guard := 0; guard < 1000; guard++ {
		page, err := ReadTranscriptPage(path, cursor, limit)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, m := range page.Messages {
			ids = append(ids, m.UUID)
		}
		pages = append([][]string{ids}, pages...) // her yeni sayfa daha eskidir
		if page.Next == "" {
			var all []string
			for _, p := range pages {
				all = append(all, p...)
			}
			return all
		}
		cursor = page.Next
	}
	t.Fatal("imleç ilerlemiyor")
	return nil
}

func TestTranscriptPagesBackwards(t *testing.T) {
	// Mesaj sınırıyla: 120 küçük satır 50'şerli sayfalanır; tamamı eski-yeni sırasıyla, tekrarsız gelir.
	path, uuids := writeMessages(t, 120, 40)
	page, err := ReadTranscriptPage(path, "", 50)
	if err != nil || len(page.Messages) != 50 || page.Next == "" {
		t.Fatalf("ilk sayfa: %d mesaj next=%q err=%v", len(page.Messages), page.Next, err)
	}
	if page.Messages[49].UUID != "m00119" || page.Messages[0].UUID != "m00070" {
		t.Fatalf("en yeni sayfa sondan başlar, eskiden yeniye sıralı: %s..%s", page.Messages[0].UUID, page.Messages[49].UUID)
	}
	if got := collect(t, path, 50); strings.Join(got, ",") != strings.Join(uuids, ",") {
		t.Fatalf("sayfalar birleşince dosyayla aynı olmalı: %d mesaj", len(got))
	}
	if got := collect(t, path, 7); strings.Join(got, ",") != strings.Join(uuids, ",") {
		t.Fatalf("küçük sayfalar: %d mesaj", len(got))
	}
	// Bayt sınırıyla: 60 KiB'lık satırlar 512 KiB pencereye sığmaz, sayfa başına birkaç satır gelir ama hiçbir şey kaybolmaz.
	big, bigIDs := writeMessages(t, 60, 60<<10)
	first, err := ReadTranscriptPage(big, "", 200)
	if err != nil || len(first.Messages) >= 20 || len(first.Messages) == 0 || first.Next == "" {
		t.Fatalf("pencere sınırı: %d mesaj next=%q err=%v", len(first.Messages), first.Next, err)
	}
	if got := collect(t, big, 200); strings.Join(got, ",") != strings.Join(bigIDs, ",") {
		t.Fatalf("pencereli sayfalar: %d mesaj, beklenen %d", len(got), len(bigIDs))
	}
}

type countingReaderAt struct {
	r     *bytes.Reader
	bytes int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.bytes += int64(n)
	return n, err
}

func TestTranscriptHugeFileReadsOnePage(t *testing.T) {
	// 40 MiB'lık dosya: bir sayfa en çok 512 KiB (+1 bayt) okur.
	var buf bytes.Buffer
	line := []byte(`{"type":"assistant","uuid":"x","isSidechain":false,"message":{"role":"assistant","content":[{"type":"text","text":"` + strings.Repeat("a", 4000) + `"}]}}` + "\n")
	for buf.Len() < 40<<20 {
		buf.Write(line)
	}
	reader := &countingReaderAt{r: bytes.NewReader(buf.Bytes())}
	page, err := readTranscriptPage(reader, int64(buf.Len()), "", 50)
	if err != nil || len(page.Messages) != 50 || page.Next == "" {
		t.Fatalf("page: %d next=%q err=%v", len(page.Messages), page.Next, err)
	}
	if reader.bytes > transcriptWindowBytes+1 {
		t.Fatalf("tek sayfa %d bayt okudu", reader.bytes)
	}
	// Ortadaki dev bir satır (3 MiB) sayfalamayı durdurmaz: imleç ilerler, satır atlanır, çevresindeki satırlar gelir.
	var mixed bytes.Buffer
	small := func(id string) []byte {
		return []byte(fmt.Sprintf(`{"type":"user","uuid":%q,"isSidechain":false,"message":{"role":"user","content":"kısa"}}`+"\n", id))
	}
	for i := 0; i < 5; i++ {
		mixed.Write(small(fmt.Sprintf("a%d", i)))
	}
	mixed.WriteString(`{"type":"assistant","uuid":"huge","isSidechain":false,"message":{"role":"assistant","content":[{"type":"text","text":"` + strings.Repeat("b", 3<<20) + `"}]}}` + "\n")
	for i := 0; i < 5; i++ {
		mixed.Write(small(fmt.Sprintf("z%d", i)))
	}
	data := mixed.Bytes()
	var ids []string
	cursor := ""
	for guard := 0; guard < 50; guard++ {
		page, err = readTranscriptPage(bytes.NewReader(data), int64(len(data)), cursor, 200)
		if err != nil {
			t.Fatal(err)
		}
		var pageIDs []string
		for _, m := range page.Messages {
			pageIDs = append(pageIDs, m.UUID)
		}
		ids = append(pageIDs, ids...) // her yeni sayfa daha eskidir
		if page.Next == "" {
			break
		}
		cursor = page.Next
		if guard == 49 {
			t.Fatal("imleç ilerlemiyor")
		}
	}
	// Dev satır atlanır (pencereye sığmaz), çevresindeki on küçük satır eskiden yeniye gelir.
	if joined := strings.Join(ids, ","); joined != "a0,a1,a2,a3,a4,z0,z1,z2,z3,z4" {
		t.Fatalf("küçük satırlar okunmalı, dev satır atlanmalı: %s", joined)
	}
}

func TestTranscriptSidechainFolded(t *testing.T) {
	page := fixturePage(t, "sidechain.jsonl", 100)
	if got := roles(page); got != "user,tool,user*,tool*,assistant*,assistant" {
		t.Fatalf("roller: %s", got)
	}
	task := page.Messages[1]
	if task.Tool == nil || task.Tool.Name != "Task" || task.Result == nil || task.Result.Preview != "abc üç yerde." || task.Sidechain {
		t.Errorf("Task çağrısı ana hatta ve sonucuyla eşli olmalı: %+v", task)
	}
	side := page.Messages[3]
	if side.Tool == nil || side.Tool.Name != "Grep" || side.Result == nil || side.Result.Preview != "3 eşleşme" || !side.Sidechain {
		t.Errorf("alt ajan aracı kendi sonucuyla eşli ve sidechain işaretli olmalı: %+v", side)
	}
	// Alt ajanın kullanıcı satırı (görev metni) üst düzey bir istem gibi görünmez: işaretlidir.
	if !page.Messages[2].Sidechain || page.Messages[2].Role != RoleUser || page.Messages[0].Sidechain {
		t.Errorf("sidechain işareti: %+v", page.Messages[:3])
	}
}

func TestTranscriptCompactDivider(t *testing.T) {
	page := fixturePage(t, "compact.jsonl", 100)
	if got := roles(page); got != "user,assistant,divider,assistant" {
		t.Fatalf("roller: %s", got)
	}
	divider := page.Messages[2]
	if divider.Text != "Konuşma sıkıştırıldı" || divider.UUID != "c1" || divider.At.IsZero() {
		t.Errorf("divider: %+v", divider)
	}
	for _, m := range page.Messages {
		if strings.Contains(m.Text, "özeti") {
			t.Errorf("sıkıştırma özeti gösterilmemeli: %+v", m)
		}
	}
}

func TestTranscriptCutsLongInputsAndPreviews(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.jsonl")
	input, _ := json.Marshal(map[string]string{"command": "echo " + strings.Repeat("ş", 6000)})
	result := strings.Repeat("satır\n", 50)
	wide := strings.Repeat("x", 9000)
	lines := []string{
		fmt.Sprintf(`{"type":"assistant","uuid":"a","isSidechain":false,"message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":%s}]}}`, input),
		fmt.Sprintf(`{"type":"user","uuid":"u","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":%q}]}}`, result),
		fmt.Sprintf(`{"type":"user","uuid":"u2","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":%q}]}}`, wide),
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := ReadTranscriptPage(path, "", 10)
	if err != nil || len(page.Messages) != 2 {
		t.Fatalf("page = %+v err=%v", page, err)
	}
	call := page.Messages[0]
	var cut string
	if !call.Tool.InputTruncated || json.Unmarshal(call.Tool.Input, &cut) != nil || len(cut) > transcriptInputLimit+4 || !strings.HasPrefix(cut, `{"command":"echo ş`) {
		t.Errorf("girdi 8 KiB'a kesilmeli ve geçerli JSON kalmalı: truncated=%v len=%d", call.Tool.InputTruncated, len(call.Tool.Input))
	}
	if !call.Result.Truncated || strings.Count(call.Result.Preview, "\n") != transcriptPreviewLines-1 || !strings.HasSuffix(call.Result.Preview, "…") {
		t.Errorf("önizleme 20 satır: %q (%d satır sonu)", call.Result.Preview, strings.Count(call.Result.Preview, "\n"))
	}
	orphan := page.Messages[1].Result
	if orphan == nil || len(orphan.Preview) > transcriptPreviewBytes+len("…") || !orphan.Truncated {
		t.Errorf("önizleme 4 KiB: %d", len(orphan.Preview))
	}
}
