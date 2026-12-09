package workitems

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "notes", name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestParseNoteRecordFull(t *testing.T) {
	key, patch, warnings := ParseNoteRecord("HOT-38017 Yatak Tipi ve Adedi", fixture(t, "HOT-38017 Yatak Tipi ve Adedi"))
	if key != "HOT-38017" {
		t.Fatalf("key = %q", key)
	}
	if deref(patch.Title) != "Otelde yatak tipi ve adedi seçimi (Wegsuite)" {
		t.Errorf("title = %q", deref(patch.Title))
	}
	// Durum: tarih "(tarih) " öneki olarak kalır, hemen ardındaki devam satırları (girintililer dahil) durumun parçasıdır; "Önceki durum" değildir.
	status := deref(patch.StatusNote)
	if !strings.HasPrefix(status, "(2026-12-07, 18:00) 🌐 **Canlıda.** Jira epik **UAT**") || !strings.Contains(status, "\n- **Prod sürümleri:**") ||
		!strings.Contains(status, "\n  - Test maddeleri HOT-40970") || !strings.Contains(status, "WSU-1127") || strings.Contains(status, "Önceki durum") {
		t.Errorf("status = %q", status)
	}
	if got := deref(patch.NextStep); !strings.HasPrefix(got, "Epik Done'unu PM çekecek") || strings.Contains(got, "Jira epik önceliği") {
		t.Errorf("next = %q", got)
	}
	// Açık konular bölümü bu notta yok.
	if patch.OpenPoints != nil {
		t.Errorf("open_points = %q", deref(patch.OpenPoints))
	}
	// Linkler: bir satırda üç MR, tek link, yalnız kod yolu; linksiz satır (PB-180) atlanır ve uyarı verir.
	urls := map[string]string{}
	notes := map[string]string{}
	kinds := map[string]string{}
	for _, ref := range patch.AddRefs {
		urls[ref.URL] = ref.Label
		notes[ref.URL] = ref.Note
		kinds[ref.URL] = ref.Kind
	}
	if len(patch.AddRefs) != 7 {
		t.Fatalf("refs = %+v", patch.AddRefs)
	}
	if urls["https://git.example.com/EnuygunCom/hotel/-/merge_requests/7841"] != "hotel !7841" || kinds["https://git.example.com/EnuygunCom/hotel/-/merge_requests/7841"] != "mr" ||
		!strings.HasPrefix(notes["https://git.example.com/hotel/gateway/-/merge_requests/427"], "Kod. Hepsi `feature/HOT-38017-yatak-secimi` →") {
		t.Errorf("çok linkli satır: %+v", patch.AddRefs)
	}
	if kinds["https://jira.example.com/browse/HOT-38017"] != "jira" || notes["https://jira.example.com/browse/HOT-38017"] != "Epik, In Development. Alt görevler HOT-40968..40971" ||
		kinds["https://2107.gcp.enuygun.dev/handbook/"] != "env" {
		t.Errorf("tek linkli satırlar: %+v", patch.AddRefs)
	}
	path := "~/projects/.claude/lessons/search-indexes-how-it-works.md"
	if urls[path] != "search-indexes-how-it-works.md" || kinds[path] != "doc" || notes[path] != "indeks nasıl çalışır" {
		t.Errorf("yol ref'i: %+v", patch.AddRefs)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Linki olmayan satır atlandı: PB-180") {
		t.Errorf("warnings = %v", warnings)
	}
	// Ayrıntılar: başlık ile ilk "## " arasındaki etiketli satırlar (Önceki durum, Jira epik önceliği, Test ortamı, Claude oturumu) üstte ve özgün biçimde,
	// ardından diğer bölümler sırasıyla; Linkler bölümü ve "İlgili:" satırı yok, linksiz PB-180 satırı ayrıca saklanır.
	details := deref(patch.Details)
	order := []string{"**Önceki durum (2026-11-20, 14:00):**", "**Jira epik önceliği:** Blocker", "**Test ortamı:** stage", "**Claude oturumu:** yok (Paperclip ajanı)",
		"## Linkler (içe aktarılamayan satırlar)\n| PB-180 |", "## Dikkat", "## Stage çıkışı (2026-11-18)", "| hotel (hot-core) | `stage-php84` |", "## Gelişmeler"}
	last := -1
	for _, part := range order {
		i := strings.Index(details, part)
		if i < 0 || i < last {
			t.Fatalf("%q yok ya da sırasız (%d, önceki %d):\n%s", part, i, last, details)
		}
		last = i
	}
	for _, absent := range []string{"İlgili:", "[[Takip Panosu]]", "## Linkler\n", "tags:", "**Durum (2026-12-07"} {
		if strings.Contains(details, absent) {
			t.Errorf("ayrıntılarda %q olmamalı", absent)
		}
	}
}

func TestParseNoteRecordSecondKeyAndCodePaths(t *testing.T) {
	key, patch, warnings := ParseNoteRecord("DEV-21545 Test Ortami Ortak Indeks", fixture(t, "DEV-21545 Test Ortami Ortak Indeks"))
	if key != "DEV-21545" || deref(patch.Title) != "GCP test ortamları için ortak hot-inmemory-indexes" {
		t.Fatalf("key=%q title=%q", key, deref(patch.Title))
	}
	// "**Durum:**" (tarihsiz) ve "**Sıradaki:**" tek satırdır; tarih öneki yoktur.
	if got := deref(patch.StatusNote); !strings.HasPrefix(got, "Ortak indeks `test-env-hot`") || strings.Contains(got, "\n") {
		t.Errorf("status = %q", got)
	}
	if got := deref(patch.NextStep); !strings.HasPrefix(got, "indekse dışarıdan erişim") {
		t.Errorf("next = %q", got)
	}
	if got := deref(patch.OpenPoints); !strings.HasPrefix(got, "- DEV-21545 kabul kriteri 4") || !strings.Contains(got, "\n- Feature ortamında") || strings.Contains(got, "## ") {
		t.Errorf("open_points = %q", got)
	}
	details := deref(patch.Details)
	// "Test ortamı:" ve "Claude oturumu:" satırları ayrıntıların başında özgün biçimde kalır.
	if !strings.HasPrefix(details, "**Test ortamı:** `test-env-hot` (indeks) · doğrulama ortamı 2693\n**Claude oturumu:** bu oturum\n\n## Test ortamında hangi servis nerede (2026-11-27 10:45)") {
		t.Errorf("details başı:\n%s", details)
	}
	if !strings.Contains(details, "| `hot-inmemory-indexes` | Running 2/2 | ortak MySQL'i okur |") || !strings.HasSuffix(details, "## Gelişmeler\n- **2026-11-27:** Panel API yerine admin'e taşındı (kullanıcı kararı).") {
		t.Errorf("details sonu:\n%s", details)
	}
	if len(warnings) != 0 || len(patch.AddRefs) != 4 {
		t.Errorf("warnings=%v refs=%d", warnings, len(patch.AddRefs))
	}
	var paths int
	for _, ref := range patch.AddRefs {
		if strings.HasPrefix(ref.URL, "~/") {
			paths++
			if ref.Kind != "doc" || ref.Note == "" {
				t.Errorf("yol ref'i: %+v", ref)
			}
		}
	}
	if paths != 2 {
		t.Errorf("iki yol ref'i bekleniyordu: %d", paths)
	}

	// Başlıkta ikinci anahtar: başlıktan atılır ve uyarı verir.
	body := "# HOT-40181 / HOT-41577 · Trivago Member Rate\n\n**Durum (2026-12-01):** hazır\n"
	key, patch, warnings = ParseNoteRecord("HOT-40181 Trivago", []byte(body))
	if key != "HOT-40181" || deref(patch.Title) != "Trivago Member Rate" || deref(patch.StatusNote) != "(2026-12-01) hazır" {
		t.Fatalf("key=%q patch=%+v", key, patch)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "HOT-41577") {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestParseNoteRecordNoLinks(t *testing.T) {
	body := "---\ntags: [x]\n---\n# HOT-1 · Sade not\n\nSerbest bir paragraf.\n\n## Gelişmeler\n- **2026-12-01:** başladı\n"
	key, patch, warnings := ParseNoteRecord("HOT-1 Sade Not", []byte(body))
	if key != "HOT-1" || deref(patch.Title) != "Sade not" {
		t.Fatalf("key=%q title=%q", key, deref(patch.Title))
	}
	if patch.StatusNote != nil || patch.NextStep != nil || patch.OpenPoints != nil || len(patch.AddRefs) != 0 || len(warnings) != 0 {
		t.Errorf("patch=%+v warnings=%v", patch, warnings)
	}
	if got := deref(patch.Details); got != "Serbest bir paragraf.\n\n## Gelişmeler\n- **2026-12-01:** başladı" {
		t.Errorf("details = %q", got)
	}
	// Başlıksız not: başlık verilmez ve uyarı yazılır; anahtarsız dosya adı boş anahtar döner.
	_, patch, warnings = ParseNoteRecord("HOT-2 Başlıksız", []byte("sadece metin\n"))
	if patch.Title != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "Başlık") {
		t.Errorf("başlıksız: %+v %v", patch, warnings)
	}
	if k, _, w := ParseNoteRecord("Stage Paperclip Tagleri", []byte("# x\n")); k != "" || len(w) != 1 {
		t.Errorf("anahtarsız dosya: %q %v", k, w)
	}
}

func TestParseNoteRecordMalformedTable(t *testing.T) {
	body := strings.Join([]string{
		"# HOT-5 · Bozuk tablo", "", "## Linkler",
		"| Link | Ne işe yarıyor |", "|---|---|",
		"| [Jira HOT-5](https://jira.example.com/browse/HOT-5) |",
		"| [Aynı link](https://jira.example.com/browse/HOT-5) | tekrar | fazladan | hücre |",
		"| sadece düz metin | açıklama |",
		"- [madde işaretli](https://x.example.com/a) satırı",
		"| `~/notlar/b.md` | yol |",
		"| [İkinci](https://x.example.com/b) · [Üçüncü](https://x.example.com/c) | iki link |",
		"", "## Açık konular", "- biri", "",
	}, "\n")
	_, patch, warnings := ParseNoteRecord("HOT-5 Bozuk", []byte(body))
	var urls []string
	for _, ref := range patch.AddRefs {
		urls = append(urls, ref.URL)
	}
	want := "https://jira.example.com/browse/HOT-5,~/notlar/b.md,https://x.example.com/b,https://x.example.com/c"
	if strings.Join(urls, ",") != want {
		t.Fatalf("refs = %v", urls)
	}
	// Tek hücreli satır notsuz ref olur; yinelenen URL tekrar eklenmez.
	if patch.AddRefs[0].Note != "" {
		t.Errorf("tek hücreli satırda not boş: %+v", patch.AddRefs[0])
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0], "Linki olmayan satır atlandı: sadece düz metin") || !strings.Contains(warnings[1], "tablo olmayan satır atlandı") {
		t.Errorf("warnings = %v", warnings)
	}
	// Atlanan satırlar kaybolmaz: ayrıntılara taşınır. Açık konular yine okunur.
	details := deref(patch.Details)
	if !strings.Contains(details, "## Linkler (içe aktarılamayan satırlar)") || !strings.Contains(details, "| sadece düz metin | açıklama |") || !strings.Contains(details, "- [madde işaretli]") {
		t.Errorf("details = %q", details)
	}
	if deref(patch.OpenPoints) != "- biri" {
		t.Errorf("open_points = %q", deref(patch.OpenPoints))
	}
	// Hiç tablo satırı olmayan Linkler bölümü ve kod çiti içindeki "## " başlık sayılmaz.
	_, patch, _ = ParseNoteRecord("HOT-6 x", []byte("# HOT-6 · x\n\n## Notlar\n```\n## Linkler\n| a | b |\n```\n"))
	if len(patch.AddRefs) != 0 || !strings.Contains(deref(patch.Details), "## Linkler\n| a | b |") {
		t.Errorf("çit içi başlık: %+v", patch)
	}
}

func TestReadNoteRecordsSkipsAndNeverWrites(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("HOT-1 Birinci.md", "# HOT-1 · Birinci\n")
	write("HOT-1 Ikinci Kopya.md", "# HOT-1 · Kopya\n")
	write("HOT-2 Ikinci.md", "# HOT-2 · İkinci\n")
	write("Stage Tagleri.md", "# etiket\n")
	write("notlar.txt", "x")
	if err := os.Mkdir(filepath.Join(dir, "arsiv"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join("arsiv", "HOT-3 Arsiv.md"), "# HOT-3 · Arşiv\n")
	before, _ := os.ReadDir(dir)
	records, err := ReadNoteRecords(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Key != "HOT-1" || records[1].Key != "HOT-2" || deref(records[0].Patch.Title) != "Birinci" {
		t.Fatalf("records = %+v", records)
	}
	if len(records[0].Warnings) != 1 || !strings.Contains(records[0].Warnings[0], "ikinci dosya atlandı") {
		t.Errorf("warnings = %v", records[0].Warnings)
	}
	after, _ := os.ReadDir(dir)
	if len(before) != len(after) {
		t.Error("klasöre yazılmamalı")
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "HOT-1 Birinci.md")); string(body) != "# HOT-1 · Birinci\n" {
		t.Error("not değişmemeli")
	}
	if _, err = ReadNoteRecords(filepath.Join(dir, "yok")); err == nil {
		t.Error("olmayan klasör hata vermeli")
	}
}

func TestParseNoteRecordBoldLabelThatContinuesPastTheColon(t *testing.T) {
	body := "# HOT-7 · Etiket biçimleri\n\n**Durum (2026-11-25): 🌐 CANLIDA.** hotel !7971 merged\n**Sıradaki (07.12):** QA'nın kontrolü\n**Eski durum (2026-11-23):** eski\n"
	_, patch, _ := ParseNoteRecord("HOT-7 Etiket", []byte(body))
	if got := deref(patch.StatusNote); got != "(2026-11-25) **🌐 CANLIDA.** hotel !7971 merged" {
		t.Errorf("status = %q", got)
	}
	if got := deref(patch.NextStep); got != "QA'nın kontrolü" {
		t.Errorf("next = %q", got)
	}
	if got := deref(patch.Details); got != "**Eski durum (2026-11-23):** eski" {
		t.Errorf("details = %q", got)
	}
}
