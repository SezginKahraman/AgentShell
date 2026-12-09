package workitems

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

// maxNoteImportBytes içe aktarılan bir notun en büyük boyutudur; daha büyük dosya atlanır (uyarıyla).
const maxNoteImportBytes = 2 << 20

var (
	// Etiket "**Durum:** metin", "**Durum (tarih):** metin" ya da kalın aralığın etiketten sonra sürdüğü "**Durum (tarih): 🌐 CANLIDA.** metin" biçimindedir.
	statusLabelPattern = regexp.MustCompile(`^\*\*Durum(?:\s*\(([^)]*)\))?:(.*)$`)
	nextLabelPattern   = regexp.MustCompile(`^\*\*Sıradaki(?:\s*\([^)]*\))?:(.*)$`)
	markdownLink       = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)\)`)
	codeSpan           = regexp.MustCompile("`([^`]+)`")
	trailingRelated    = regexp.MustCompile(`^İlgili:`)
)

// NoteRecord bir nottan çıkan madde kaydıdır: Name dosya adı (.md olmadan), Key dosya adındaki anahtar, Patch içe aktarılacak alanlar.
type NoteRecord struct {
	Name     string
	Key      string
	Patch    domain.WorkItemRecordPatch
	Warnings []string
}

// ReadNoteRecords dir içindeki "<ANAHTAR> <sözcükler>.md" notlarını okur ve her birini ParseNoteRecord ile ayrıştırır (alt klasörler ve anahtarsız
// dosyalar atlanır; sonuç dosya adına göre sıralıdır). Aynı anahtarlı ikinci dosya atlanır ve ilkine uyarı yazılır. Notlara asla yazılmaz.
func ReadNoteRecords(dir string) ([]NoteRecord, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	var out []NoteRecord
	byKey := map[string]int{}
	for _, file := range names {
		name := strings.TrimSuffix(file, ".md")
		if noteKeyOf(name) == "" {
			continue
		}
		info, statErr := os.Stat(filepath.Join(dir, file))
		if statErr != nil {
			return nil, statErr
		}
		if info.Size() > maxNoteImportBytes {
			out = append(out, NoteRecord{Name: name, Key: noteKeyOf(name), Warnings: []string{"Dosya çok büyük, atlandı: " + file}})
			continue
		}
		body, readErr := os.ReadFile(filepath.Join(dir, file))
		if readErr != nil {
			return nil, readErr
		}
		key, patch, warnings := ParseNoteRecord(name, body)
		if first, taken := byKey[key]; taken {
			out[first].Warnings = append(out[first].Warnings, "Aynı anahtarlı ikinci dosya atlandı: "+file)
			continue
		}
		byKey[key] = len(out)
		out = append(out, NoteRecord{Name: name, Key: key, Patch: patch, Warnings: warnings})
	}
	return out, nil
}

// noteKeyOf dosya adının başındaki Jira anahtarını döner; yoksa boş.
func noteKeyOf(name string) string {
	if loc := agents.DefaultKeyPattern.FindStringIndex(name); loc != nil && loc[0] == 0 {
		return name[:loc[1]]
	}
	return ""
}

// ParseNoteRecord bir takip notunu madde kaydına çevirir; key dosya adındaki anahtardır (anahtarsız dosya için boş döner). Kurallar:
//   - Başlık: YAML başlığından sonraki ilk "# " satırı; baştaki anahtar(lar) ve ayırıcı ("·", ":", "-", "/") atılır.
//   - Durum: ilk "**Durum:**" ya da "**Durum (tarih):**" satırı (tarih varsa "(tarih) " öneki olarak kalır) ve hemen ardındaki girintili ya da "-" ile
//     başlayan devam satırları. "Önceki durum" ve "Eski durum" satırları durum değildir, ayrıntılara gider.
//   - Sıradaki: ilk "**Sıradaki:**" satırı ve devam satırları.
//   - Linkler: "## Linkler" tablosunun satırları; "[metin](url)" hücreleri ref olur (ikinci hücre not), tek başına kod aralığı yolları (`~/x.md`) yol ref'idir.
//     Tablo olmayan ya da link içermeyen satırlar atlanır ve uyarı yazılır; atlanan satırlar ayrıntılara "## Linkler" altında taşınır.
//   - Açık konular: "## Açık konular" bölümünün gövdesi.
//   - Ayrıntılar: geri kalan her şey özgün biçimiyle. Başlıktan sonraki ve ilk "## " öncesi satırlar ("**Claude oturumu:**", "**Test ortamı:**", "**Jira:**" gibi
//     etiketli satırlar dahil) önce gelir, ardından diğer bölümler sırasıyla. YAML başlığı ve sondaki "İlgili: [[...]]" satırı (not içi gezinme) alınmaz.
//
// warnings Türkçedir ve neyin atlandığını ya da uyarlandığını söyler. Notun kendisine hiçbir şey yazılmaz.
func ParseNoteRecord(name string, body []byte) (key string, patch domain.WorkItemRecordPatch, warnings []string) {
	key = noteKeyOf(name)
	if key == "" {
		return "", patch, []string{"Dosya adı bir madde anahtarıyla başlamıyor"}
	}
	lines := strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	lines = skipFrontmatter(lines)

	// Başlık.
	heading := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "# ") {
			heading = i
			break
		}
	}
	if heading < 0 {
		warnings = append(warnings, "Başlık (# satırı) bulunamadı")
	} else {
		title, extra := titleWithoutKeys(strings.TrimSpace(strings.TrimPrefix(lines[heading], "# ")), key)
		for _, k := range extra {
			warnings = append(warnings, "Başlıktaki ikinci anahtar ("+k+") başlıktan çıkarıldı")
		}
		if title != "" {
			patch.Title = &title
		}
		lines = lines[heading+1:]
	}

	// Bölümlere ayır: ilk "## " öncesi preamble, sonra (başlık, satırlar) çiftleri. Kod çitleri içindeki "## " başlık sayılmaz.
	var preamble []string
	type section struct {
		heading string
		lines   []string
	}
	var sections []section
	inFence := false
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(line, "## ") {
			sections = append(sections, section{heading: strings.TrimSpace(strings.TrimPrefix(line, "## "))})
			continue
		}
		if len(sections) == 0 {
			preamble = append(preamble, line)
		} else {
			sections[len(sections)-1].lines = append(sections[len(sections)-1].lines, line)
		}
	}
	if n := len(sections); n > 0 {
		sections[n-1].lines = dropTrailingRelated(sections[n-1].lines)
	} else {
		preamble = dropTrailingRelated(preamble)
	}

	// Preamble: Durum ve Sıradaki alanları çıkarılır, kalan satırlar ayrıntıların başına gider.
	var leftover []string
	statusDone, nextDone := false, false
	for i := 0; i < len(preamble); i++ {
		line := preamble[i]
		if m := statusLabelPattern.FindStringSubmatch(line); m != nil && !statusDone {
			statusDone = true
			text := afterLabel(m[2])
			if date := strings.TrimSpace(m[1]); date != "" {
				text = "(" + date + ") " + text
			}
			cont, next := continuation(preamble, i+1)
			value := strings.TrimSpace(strings.Join(append([]string{text}, cont...), "\n"))
			if value != "" {
				patch.StatusNote = &value
			}
			i = next - 1
			continue
		}
		if m := nextLabelPattern.FindStringSubmatch(line); m != nil && !nextDone {
			nextDone = true
			cont, next := continuation(preamble, i+1)
			value := strings.TrimSpace(strings.Join(append([]string{afterLabel(m[1])}, cont...), "\n"))
			if value != "" {
				patch.NextStep = &value
			}
			i = next - 1
			continue
		}
		leftover = append(leftover, line)
	}

	var details []string
	if block := strings.TrimSpace(strings.Join(leftover, "\n")); block != "" {
		details = append(details, block)
	}
	for _, sec := range sections {
		body := strings.TrimSpace(strings.Join(sec.lines, "\n"))
		switch strings.ToLower(sec.heading) {
		case "linkler":
			refs, rest, skipped := parseLinks(sec.lines)
			patch.AddRefs = append(patch.AddRefs, refs...)
			warnings = append(warnings, skipped...)
			if len(rest) > 0 {
				details = append(details, "## Linkler (içe aktarılamayan satırlar)\n"+strings.TrimSpace(strings.Join(rest, "\n")))
			}
		case "açık konular":
			if body != "" {
				patch.OpenPoints = &body
			}
		default:
			text := "## " + sec.heading
			if body != "" {
				text += "\n" + body
			}
			details = append(details, text)
		}
	}
	if len(details) > 0 {
		joined := strings.Join(details, "\n\n")
		patch.Details = &joined
	}
	return key, patch, warnings
}

// afterLabel etiketten sonraki metni döner: etiketin kapanış "**"ı hemen sonrasındaysa atılır; kalın aralık etiketten sonra sürüyorsa ("**Durum: 🌐 X.** metin")
// Markdown dengeli kalsın diye metin "**" ile açılır.
func afterLabel(rest string) string {
	rest = strings.TrimSpace(rest)
	if after, ok := strings.CutPrefix(rest, "**"); ok {
		return strings.TrimSpace(after)
	}
	if strings.Contains(rest, "**") {
		return "**" + rest
	}
	return rest
}

// skipFrontmatter baştaki YAML başlığını ("---" ... "---") atar; kapanmayan başlık atlanmaz.
func skipFrontmatter(lines []string) []string {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return lines
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return lines[i+1:]
		}
	}
	return lines
}

// titleWithoutKeys başlığın başındaki anahtarları ("HOT-1 / HOT-2 · ") ve ayırıcıyı atar. Dosya adındaki anahtardan farklı olanlar ikinci anahtar olarak döner.
func titleWithoutKeys(heading, fileKey string) (title string, extra []string) {
	rest := heading
	for {
		loc := agents.DefaultKeyPattern.FindStringIndex(rest)
		if loc == nil || loc[0] != 0 {
			break
		}
		if k := rest[:loc[1]]; k != fileKey {
			extra = append(extra, k)
		}
		rest = strings.TrimLeft(rest[loc[1]:], " ")
		if after, ok := strings.CutPrefix(rest, "/"); ok {
			rest = strings.TrimLeft(after, " ")
			continue
		}
		if after, ok := strings.CutPrefix(rest, ","); ok {
			rest = strings.TrimLeft(after, " ")
			continue
		}
		break
	}
	rest = strings.TrimLeft(rest, "·:-–— ")
	return strings.TrimSpace(rest), extra
}

// dropTrailingRelated sondaki boş satırlardan önceki "İlgili: [[...]]" gezinme satırını atar.
func dropTrailingRelated(lines []string) []string {
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if end > 0 && trailingRelated.MatchString(strings.TrimSpace(lines[end-1])) {
		return lines[:end-1]
	}
	return lines
}

// continuation bir etiket satırından sonra gelen devam satırlarını toplar: girintili ya da "- " / "* " ile başlayan, boş olmayan ardışık satırlar.
// Boş satırda, başka bir etiket satırında ya da başlıkta durur. İkinci değer ilk işlenmemiş satırın dizinidir.
func continuation(lines []string, from int) ([]string, int) {
	i := from
	var out []string
	for ; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "**") || strings.HasPrefix(line, "#") {
			break
		}
		if !(strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ")) {
			break
		}
		out = append(out, line)
	}
	return out, i
}

// parseLinks "## Linkler" bölümünün tablo satırlarını ref'e çevirir. rest ref'e çevrilemeyen satırlardır (tablo olmayan, linksiz ya da kod yolu olmayan);
// başlık ve ayırıcı satırları atılır. skipped Türkçe uyarılardır.
func parseLinks(lines []string) (refs []domain.WorkItemRef, rest []string, warnings []string) {
	seen := map[string]bool{}
	add := func(url, label, note string) {
		if url == "" || seen[url] {
			return
		}
		seen[url] = true
		refs = append(refs, domain.WorkItemRef{URL: url, Label: label, Kind: refKindOf(url), Note: note})
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "|") {
			rest = append(rest, line)
			warnings = append(warnings, "Linkler bölümünde tablo olmayan satır atlandı: "+cutRunes(trimmed, 60))
			continue
		}
		cells := splitRow(trimmed)
		if isSeparatorRow(cells) || isHeaderRow(cells) {
			continue
		}
		note := ""
		if len(cells) > 1 {
			note = strings.TrimSpace(strings.Join(cells[1:], " | "))
		}
		found := false
		for _, m := range markdownLink.FindAllStringSubmatch(cells[0], -1) {
			add(m[2], m[1], note)
			found = true
		}
		if !found {
			cell := strings.TrimSpace(cells[0])
			if m := codeSpan.FindStringSubmatch(cell); m != nil && strings.TrimSpace(strings.ReplaceAll(cell, m[0], "")) == "" {
				add(m[1], filepath.Base(m[1]), note)
				found = true
			}
		}
		if !found {
			rest = append(rest, line)
			warnings = append(warnings, "Linki olmayan satır atlandı: "+cutRunes(strings.TrimSpace(cells[0]), 60))
		}
	}
	return refs, rest, warnings
}

func splitRow(row string) []string {
	row = strings.TrimSpace(row)
	row = strings.TrimPrefix(row, "|")
	row = strings.TrimSuffix(row, "|")
	parts := strings.Split(row, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func isSeparatorRow(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, "-: ") != "" {
			return false
		}
	}
	return true
}

func isHeaderRow(cells []string) bool {
	return len(cells) >= 1 && strings.EqualFold(cells[0], "Link")
}

func cutRunes(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}

// refKindOf adresin türünü tahmin eder: Jira, GitLab MR, pipeline/Jenkins build, snippet, GCP test ortamı, yerel .md yolu (doc); aksi hâlde other.
func refKindOf(url string) string {
	lower := strings.ToLower(url)
	switch {
	case strings.Contains(lower, "/browse/") && strings.Contains(lower, "jira"):
		return domain.RefKindJira
	case strings.Contains(lower, "/merge_requests/"):
		return domain.RefKindMR
	case strings.Contains(lower, "/pipelines/") || strings.Contains(lower, "jenkins"):
		return domain.RefKindBuild
	case strings.Contains(lower, "/snippets/"):
		return domain.RefKindSnippet
	case strings.Contains(lower, ".gcp.enuygun.dev"):
		return domain.RefKindEnv
	case !strings.Contains(lower, "://") && strings.HasSuffix(lower, ".md"):
		return domain.RefKindDoc
	}
	return domain.RefKindOther
}
