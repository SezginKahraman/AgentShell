package runtime

import (
	"bytes"
	"io"
	"net/url"
	"sort"
	"sync"
)

// maskText gizli değerlerin yerine yazılan işarettir.
const maskText = "•••"

// minMaskLen bundan kısa değerler maskelenmez (tek harfli bir "gizli değer" bütün çıktıyı bozardı).
const minMaskLen = 4

// maskPatterns gizli değerlerden maskelenecek kalıpları üretir: değerin kendisi ve URL kodlu biçimleri (sorgu ve yol). Uzun olan önce gelir.
func maskPatterns(values []string) [][]byte {
	seen := map[string]bool{}
	var out [][]byte
	add := func(text string) {
		if len(text) >= minMaskLen && !seen[text] {
			seen[text] = true
			out = append(out, []byte(text))
		}
	}
	for _, value := range values {
		if len(value) < minMaskLen {
			continue
		}
		add(value)
		add(url.QueryEscape(value))
		add(url.PathEscape(value))
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

// matchEnd data[i:] bir kalıpla başlıyorsa en uzun eşleşmenin bitiş indisini, aksi hâlde 0 verir.
func matchEnd(data []byte, i int, patterns [][]byte) int {
	end := 0
	for _, pattern := range patterns {
		if bytes.HasPrefix(data[i:], pattern) && i+len(pattern) > end {
			end = i + len(pattern)
		}
	}
	return end
}

// maskBytes veriyi soldan sağa tarar ve gizli değerlerin kapladığı aralıkları tek bir maskeyle değiştirir. Üst üste binen ya da bitişik eşleşmeler birleştirilir (iki gizli değerin
// kesişimi yarım artık bırakmaz).
func maskBytes(data []byte, patterns [][]byte) []byte {
	if len(patterns) == 0 {
		return data
	}
	var out []byte
	last := 0
	for i := 0; i < len(data); {
		end := matchEnd(data, i, patterns)
		if end == 0 {
			i++
			continue
		}
		for j := i + 1; j < end; j++ { // eşleşmenin içinde başlayan başka eşleşme aralığı uzatır
			if e := matchEnd(data, j, patterns); e > end {
				end = e
			}
		}
		out = append(out, data[last:i]...)
		out = append(out, maskText...)
		i, last = end, end
	}
	if last == 0 && out == nil {
		return data
	}
	return append(out, data[last:]...)
}

// heldSuffix tamponun, bir kalıbın ÖZ ÖNEKİ olan en uzun sonekinin uzunluğunu verir: yalnız o kadarı sonraki yazmayı bekler (kalıp iki yazma arasına bölünmüş olabilir). Gerisi hemen yazılır.
func heldSuffix(buf []byte, patterns [][]byte) int {
	longest := 0
	for _, pattern := range patterns {
		max := len(pattern) - 1
		if max > len(buf) {
			max = len(buf)
		}
		for k := max; k > longest; k-- {
			if bytes.HasSuffix(buf, pattern[:k]) {
				longest = k
				break
			}
		}
	}
	return longest
}

// maskWriter akışa yazılan baytlardaki gizli değerleri maskeyle değiştirir. Kalıp iki Write arasına bölünse de yakalanır: yalnız bir kalıbın öz öneki olan sonek (pratikte birkaç bayt)
// tutulur, çıktının geri kalanı gecikmeden yazılır. Tutulan sonek zamanla bırakılmaz (zamanlayıcı kalıbı ikiye bölüp günlükte yeniden birleştirirdi); süreç bitince Close bırakır.
type maskWriter struct {
	mu       sync.Mutex
	out      io.Writer
	patterns [][]byte
	buf      []byte
}

func newMaskWriter(out io.Writer, patterns [][]byte) *maskWriter {
	return &maskWriter{out: out, patterns: patterns}
}

func (w *maskWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = maskBytes(append(w.buf, p...), w.patterns)
	if emit := len(w.buf) - heldSuffix(w.buf, w.patterns); emit > 0 {
		if _, err := w.out.Write(w.buf[:emit]); err != nil {
			return 0, err
		}
		w.buf = append([]byte(nil), w.buf[emit:]...)
	}
	return len(p), nil
}

// Close tutulan soneki da yazar (süreç bittiğinde çağrılır).
func (w *maskWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) == 0 {
		return nil
	}
	_, err := w.out.Write(maskBytes(w.buf, w.patterns))
	w.buf = nil
	return err
}
