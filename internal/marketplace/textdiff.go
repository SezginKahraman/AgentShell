package marketplace

import (
	"fmt"
	"strings"
)

// Birleşik (unified) metin farkı: iki bildirim metni arasındaki satır farkı. Her taraf diffSideCap baytla sınırlıdır (onay tam görünümüyle aynı sınır); sınır aşılırsa metin satır sınırından
// kesilir ve Truncated işaretlenir. Algoritma: ortak önek/sonek atılır, kalan satırlarda LCS (en uzun ortak altdizi) hesaplanır; bağlam 3 satırdır.

const (
	diffSideCap = 64 << 10
	diffContext = 3
	// diffMaxLines LCS tablosunun boyutunu sınırlar (satır sayısı çarpımı); aşılırsa fark "tamamı değişti" olarak verilir.
	diffMaxCells = 4_000_000
)

// TextDiff bir metin farkıdır: Text birleşik fark metni (fark yoksa boş), Truncated iki taraftan biri sınıra takıldıysa doğrudur.
type TextDiff struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
	Changed   bool   `json:"changed"`
}

func capSide(text string) (string, bool) {
	if len(text) <= diffSideCap {
		return text, false
	}
	cut := text[:diffSideCap]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i+1]
	}
	return cut, true
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	return lines
}

type diffOp struct {
	kind byte // ' ', '-', '+'
	text string
}

// lineOps iki satır listesinin düzenleme dizisini verir.
func lineOps(a, b []string) []diffOp {
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	midA, midB := a[prefix:len(a)-suffix], b[prefix:len(b)-suffix]
	var ops []diffOp
	for _, line := range a[:prefix] {
		ops = append(ops, diffOp{' ', line})
	}
	switch {
	case len(midA)*len(midB) > diffMaxCells:
		for _, line := range midA {
			ops = append(ops, diffOp{'-', line})
		}
		for _, line := range midB {
			ops = append(ops, diffOp{'+', line})
		}
	default:
		// lcs[i][j]: midA[i:] ve midB[j:] için en uzun ortak altdizi uzunluğu.
		n, m := len(midA), len(midB)
		lcs := make([][]int32, n+1)
		for i := range lcs {
			lcs[i] = make([]int32, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if midA[i] == midB[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else if lcs[i+1][j] >= lcs[i][j+1] {
					lcs[i][j] = lcs[i+1][j]
				} else {
					lcs[i][j] = lcs[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			switch {
			case midA[i] == midB[j]:
				ops = append(ops, diffOp{' ', midA[i]})
				i++
				j++
			case lcs[i+1][j] >= lcs[i][j+1]:
				ops = append(ops, diffOp{'-', midA[i]})
				i++
			default:
				ops = append(ops, diffOp{'+', midB[j]})
				j++
			}
		}
		for ; i < n; i++ {
			ops = append(ops, diffOp{'-', midA[i]})
		}
		for ; j < m; j++ {
			ops = append(ops, diffOp{'+', midB[j]})
		}
	}
	for _, line := range a[len(a)-suffix:] {
		ops = append(ops, diffOp{' ', line})
	}
	return ops
}

// UnifiedDiff eski ve yeni metin arasındaki birleşik farkı üretir (oldName/newName başlık satırlarıdır).
func UnifiedDiff(oldText, newText, oldName, newName string) TextDiff {
	oldText, oldCut := capSide(oldText)
	newText, newCut := capSide(newText)
	out := TextDiff{Truncated: oldCut || newCut}
	ops := lineOps(splitLines(oldText), splitLines(newText))
	changed := false
	for _, op := range ops {
		if op.kind != ' ' {
			changed = true
			break
		}
	}
	if !changed {
		return out
	}
	out.Changed = true
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n+++ %s\n", oldName, newName)
	// Hunk'lar: değişikliklerin diffContext satır çevresi; birbirine değen hunk'lar birleşir.
	n := len(ops)
	keep := make([]bool, n)
	for i, op := range ops {
		if op.kind == ' ' {
			continue
		}
		for k := i - diffContext; k <= i+diffContext; k++ {
			if k >= 0 && k < n {
				keep[k] = true
			}
		}
	}
	oldLine, newLine := 1, 1
	for i := 0; i < n; {
		if !keep[i] {
			if ops[i].kind != '+' {
				oldLine++
			}
			if ops[i].kind != '-' {
				newLine++
			}
			i++
			continue
		}
		j := i
		oldCount, newCount := 0, 0
		for j < n && keep[j] {
			if ops[j].kind != '+' {
				oldCount++
			}
			if ops[j].kind != '-' {
				newCount++
			}
			j++
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldLine, oldCount, newLine, newCount)
		for k := i; k < j; k++ {
			b.WriteByte(ops[k].kind)
			b.WriteString(ops[k].text)
			b.WriteByte('\n')
		}
		oldLine += oldCount
		newLine += newCount
		i = j
	}
	out.Text = b.String()
	return out
}
