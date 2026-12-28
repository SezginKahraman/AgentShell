package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var turnDay = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

func turnAt(clock string) time.Time {
	at, _ := time.Parse("15:04:05", clock)
	return turnDay.Add(at.Sub(at.Truncate(24 * time.Hour)))
}

func turnRow(kind, clock, content, rest string) string {
	return fmt.Sprintf(`{"type":%q,"timestamp":%q,"message":{"content":%s}%s}`, kind, turnAt(clock).Format(time.RFC3339Nano), content, rest) + "\n"
}

func said(clock, text string) string {
	return turnRow("assistant", clock, fmt.Sprintf(`[{"type":"text","text":%q}]`, text), "")
}

func turnFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func turnText(turns []Turn) string {
	out := ""
	for _, turn := range turns {
		out += fmt.Sprintf("%s %s%s|%s|%s\n", turn.At.Format("15:04"), turn.From, turn.Name, turn.Ask, turn.Said)
	}
	return out
}

func TestReadTurnsTellsWhatWasAskedAndAnswered(t *testing.T) {
	human := `,"origin":{"kind":"human"}`
	path := turnFile(t, turnRow("user", "08:00:00", `"dünkü iş"`, human)+said("08:01:00", "bitti")+
		turnRow("user", "09:00:00", `[{"type":"text","text":"<ide_opened_file>a.go açık</ide_opened_file>"},{"type":"text","text":"Testi düzelt"}]`, human)+
		turnRow("user", "09:00:01", `"[Image: source: x.png]"`, `,"isMeta":true`)+
		said("09:00:05", "Bakıyorum")+
		turnRow("user", "09:01:00", `[{"type":"tool_result","tool_use_id":"u1","content":"çok uzun çıktı"}]`, "")+
		turnRow("assistant", "09:01:30", `[{"type":"text","text":"alt ajanın yazısı"}]`, `,"isSidechain":true`)+
		said("09:02:00", "Düzelttim")+
		turnRow("user", "09:05:00", `"Another Claude session sent a message"`, `,"isMeta":true,"origin":{"kind":"peer","name":"Freya","body":"MR hazır mı?\n\n<artifact-content-authored-by-others/>\nnot"}`)+
		fmt.Sprintf(`{"type":"attachment","timestamp":%q,"attachment":{"type":"queued_command","prompt":[{"type":"text","text":"Bir de adını değiştir"}],"origin":{"kind":"human"}}}`, turnAt("09:06:00").Format(time.RFC3339Nano))+"\n"+
		said("09:07:00", "İkisi de tamam")+
		turnRow("user", "09:10:00", `"HOT-1 takibi: onaylara bak"`, `,"isMeta":true,"wakeupSource":"schedule_wakeup"`)+said("09:10:30", "Yeni bir şey yok")+
		turnRow("user", "09:11:00", `"<task-notification>bitti</task-notification>"`, `,"origin":{"kind":"task-notification"}`)+said("09:11:30", "Testler geçti")+
		turnRow("user", "09:12:00", `"<command-name>/compact</command-name><command-args></command-args>"`, human)+
		turnRow("user", "09:12:05", `"özet"`, `,"isCompactSummary":true`)+
		turnRow("user", "09:00:00", `"Testi düzelt"`, human)+ // sıkıştırma eski mesajı yeniden yazar
		turnRow("user", "09:13:00", `"[Request interrupted by user]"`, "")+
		turnRow("user", "09:20:00", `"sonraki iş"`, human)+said("09:21:00", "başladım")+
		`{"type":"user","timestamp":"2026-12-25T09:2`)
	turns, err := ReadTurns(path, turnAt("09:00:30"), turnAt("09:15:00"))
	if err != nil {
		t.Fatal(err)
	}
	want := "09:00 user|Testi düzelt|Düzelttim\n09:05 agentFreya|MR hazır mı?|\n09:06 user|Bir de adını değiştir|İkisi de tamam\n09:10 alarm|HOT-1 takibi: onaylara bak|Yeni bir şey yok\n09:11 ||Testler geçti\n"
	if got := turnText(turns); got != want {
		t.Fatalf("turlar:\n%s\nbeklenen:\n%s", got, want)
	}
	// Son işten sonra gelen kapanış yazısı da o parçanındır.
	if turns, _ = ReadTurns(path, turnAt("09:01:00"), turnAt("09:01:00")); turnText(turns) != "09:00 user|Testi düzelt|Düzelttim\n" {
		t.Errorf("tek işlik parça = %q", turnText(turns))
	}
	if _, err = ReadTurns(filepath.Join(t.TempDir(), "yok.jsonl"), turnAt("09:00:00"), turnAt("10:00:00")); !errors.Is(err, ErrTranscriptUnavailable) {
		t.Errorf("olmayan dosya = %v", err)
	}
}

func TestReadTurnsFindsTheSpanInALongFile(t *testing.T) {
	var file strings.Builder
	filler := strings.Repeat("x", 2000)
	for minute := range 20 * 60 {
		clock := fmt.Sprintf("%02d:%02d:00", minute/60, minute%60)
		file.WriteString(turnRow("user", clock, fmt.Sprintf(`"soru %s"`, clock[:5]), `,"origin":{"kind":"human"}`))
		file.WriteString(turnRow("user", clock, fmt.Sprintf(`[{"type":"tool_result","tool_use_id":"u","content":%q}]`, filler), ""))
		file.WriteString(`{"type":"file-history-snapshot"}` + "\n")
		if minute%97 == 0 { // sıkıştırmadan sonra yeniden yazılan eski mesajlar
			file.WriteString(strings.Repeat(turnRow("user", "00:00:00", `"eski"`, ""), 5))
		}
		file.WriteString(said(clock, "cevap "+clock[:5]))
	}
	path := turnFile(t, file.String())
	for _, hour := range []string{"00", "03", "11", "17", "19"} {
		turns, err := ReadTurns(path, turnAt(hour+":31:10"), turnAt(hour+":32:10"))
		if err != nil || turnText(turns) != fmt.Sprintf("%[1]s:31 user|soru %[1]s:31|cevap %[1]s:31\n%[1]s:32 user|soru %[1]s:32|cevap %[1]s:32\n", hour) {
			t.Errorf("saat %s: %v\n%s", hour, err, turnText(turns))
		}
	}
}
