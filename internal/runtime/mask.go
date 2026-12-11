package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/url"
	"sort"
	"strings"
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
		// Yankılayan bir uç değeri JSON gövdesinde (tırnak, ters bölü, <, >, & kaçışlı) ya da HTML olarak geri verebilir.
		if encoded, err := json.Marshal(value); err == nil && len(encoded) >= 2 {
			add(string(encoded[1 : len(encoded)-1]))
		}
		if encoded, err := jsonNoHTMLEscape(value); err == nil {
			add(encoded)
		}
		add(html.EscapeString(value))
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

// MaskSecrets bir metindeki gizli değerleri (ve URL/JSON/HTML kodlu biçimlerini) "•••" ile değiştirir: süreç çıktısı maskesiyle aynı kalıplar. Pazar yeri bağlayıcı çağrı özetleri bunu kullanır.
func MaskSecrets(text string, secrets []string) string {
	patterns := maskPatterns(secrets)
	if len(patterns) == 0 {
		return text
	}
	return string(maskBytes([]byte(text), patterns))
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

// matchIntervals gizli değerlerin kapladığı [başlangıç, bitiş) aralıklarını soldan sağa verir. Üst üste binen eşleşmeler tek aralıkta birleşir; yalnız bitişik (aralarında bayt
// olmayan) ama üst üste binmeyen eşleşmeler ayrı aralık olarak kalır, yani ayrı maskelenir.
func matchIntervals(data []byte, patterns [][]byte) [][2]int {
	var out [][2]int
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
		out = append(out, [2]int{i, end})
		i = end
	}
	return out
}

// renderMasked data[:upto] kısmını verilen aralıklarla maskeleyerek üretir; aralıklar upto'yu aşmamalıdır.
func renderMasked(data []byte, intervals [][2]int, upto int) []byte {
	var out []byte
	last := 0
	for _, iv := range intervals {
		if iv[1] > upto {
			break
		}
		out = append(out, data[last:iv[0]]...)
		out = append(out, maskText...)
		last = iv[1]
	}
	return append(out, data[last:upto]...)
}

// maskBytes veriyi soldan sağa tarar ve gizli değerlerin kapladığı aralıkları tek bir maskeyle değiştirir (tam, kesintisiz veri için).
func maskBytes(data []byte, patterns [][]byte) []byte {
	if len(patterns) == 0 {
		return data
	}
	intervals := matchIntervals(data, patterns)
	if len(intervals) == 0 {
		return data
	}
	return renderMasked(data, intervals, len(data))
}

// heldSuffix tamponun, bir kalıbın ÖZ ÖNEKİ olan en uzun sonekinin uzunluğunu verir: yalnız o kadarı sonraki yazmayı bekler (kalıp iki yazma arasına bölünmüş olabilir). Gerisi hemen yazılır.
// Tamponun sonunda biten TAM bir eşleşme de, daha uzun başka bir gizli değerin öz öneki ise tutulur (uzun değer sonraki yazmada tamamlanabilir; kısa olan hemen maskelenirse uzun olanın
// kuyruğu açıkta kalırdı).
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
// ham hâliyle tutulur, çıktının geri kalanı gecikmeden maskelenip yazılır. Tutulan sonek zamanla bırakılmaz (zamanlayıcı kalıbı ikiye bölüp günlükte yeniden birleştirirdi); süreç bitince
// Close bırakır.
type maskWriter struct {
	mu       sync.Mutex
	out      io.Writer
	patterns [][]byte
	buf      []byte // ham (maskelenmemiş) bekleyen baytlar
}

func newMaskWriter(out io.Writer, patterns [][]byte) *maskWriter {
	return &maskWriter{out: out, patterns: patterns}
}

func (w *maskWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	cutoff := len(w.buf) - heldSuffix(w.buf, w.patterns)
	intervals := matchIntervals(w.buf, w.patterns)
	for _, iv := range intervals {
		if iv[0] < cutoff && cutoff < iv[1] {
			// Kesim bir eşleşmenin ortasına düştü: eşleşmenin BAŞINA çekilir (ileri uzatılırsa, eşleşmenin içinde başlayan ikinci bir gizli değerin tutulan öz öneki yazılıp açıkta kalırdı).
			// Eşleşme tamamen tutulur; sonraki yazma ya da Close karar verir.
			cutoff = iv[0]
		}
	}
	if cutoff > 0 {
		if _, err := w.out.Write(renderMasked(w.buf, intervals, cutoff)); err != nil {
			return 0, err
		}
		w.buf = append([]byte(nil), w.buf[cutoff:]...)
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

// jsonNoHTMLEscape değeri JSON dizgesi olarak kaçışlar ama <, >, & karakterlerini \u003c biçimine çevirmez (bazı sunucular böyle yazar).
func jsonNoHTMLEscape(value string) (string, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	text := strings.TrimSpace(buf.String())
	if len(text) < 2 {
		return "", errors.New("boş")
	}
	return text[1 : len(text)-1], nil
}

// maskTruncatedTail gövde sınırda kesildiyse, sonunda biten ve bir gizli değerin öz öneki olan kuyruğu maskeler: kesim bir değeri ortadan bölmüş olabilir. Kısa (8 karakterden az)
// bir gizli değerin kuyruğu 1 bayta kadar maskelenir (4-5 karakterlik bir değerin çoğu açıkta kalmasın); uzun değerlerde en az minMaskLen bayt aranır (kısa rastlantılar maskelenmez).
func maskTruncatedTail(body string, patterns [][]byte) string {
	tail := 0
	data := []byte(body)
	for _, pattern := range patterns {
		threshold := minMaskLen
		if len(pattern) < 8 {
			threshold = 1
		}
		max := len(pattern) - 1
		if max > len(data) {
			max = len(data)
		}
		for k := max; k >= threshold && k > tail; k-- {
			if bytes.HasSuffix(data, pattern[:k]) {
				tail = k
				break
			}
		}
	}
	if tail == 0 {
		return body
	}
	return body[:len(body)-tail] + maskText
}
