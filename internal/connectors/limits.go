package connectors

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Kötü niyetli ya da bozuk bir bağlayıcı sunucusuna karşı sınırlar. go-sdk istemcisinin kendi ileti sınırı yoktur; bu paket giriş akışını sarar.
const (
	defaultMessageBytes     = 8 << 20  // tek gelen ileti
	defaultMaxPages         = 20       // tools/list sayfaları
	defaultMaxTools         = 500      // önbelleğe alınan araç
	defaultDescriptionBytes = 4 << 10  // araç açıklaması
	defaultSchemaBytes      = 64 << 10 // araç giriş şeması
	defaultResultBytes      = 1 << 20  // ajanlara dönen çağrı sonucu
)

// Limits sınırların değerleridir; sıfır alan varsayılanı kullanır (testler küçültür).
type Limits struct {
	MessageBytes, MaxPages, MaxTools, DescriptionBytes, SchemaBytes, ResultBytes int
}

func (l Limits) withDefaults() Limits {
	if l.MessageBytes <= 0 {
		l.MessageBytes = defaultMessageBytes
	}
	if l.MaxPages <= 0 {
		l.MaxPages = defaultMaxPages
	}
	if l.MaxTools <= 0 {
		l.MaxTools = defaultMaxTools
	}
	if l.DescriptionBytes <= 0 {
		l.DescriptionBytes = defaultDescriptionBytes
	}
	if l.SchemaBytes <= 0 {
		l.SchemaBytes = defaultSchemaBytes
	}
	if l.ResultBytes <= 0 {
		l.ResultBytes = defaultResultBytes
	}
	return l
}

// ErrMessageTooLarge tek bir gelen iletinin sınırı aştığını bildirir (taşıma hatasıdır: bağlantı kesilir ve normal yeniden bağlanma yoluna girer).
var ErrMessageTooLarge = errors.New("gelen ileti çok büyük")

// valueLimitReader stdio iletilerini JSON DEĞERİ başına sınırlar. go-sdk iletileri json.NewDecoder ile okur: tek bir değer birçok satıra yayılabilir (jetonlar arasında satır sonu serbest),
// bu yüzden satır sayımı aşılabilirdi. Okuyucu ham baytlarda iç içe derinliği ve dizge/kaçış durumunu izler; üst düzey değer tamamlanınca sayaç sıfırlanır. Değerler arasındaki
// baytlar (boşluk, satır sonu) da sayılır: son değerden beri okunan bayt sınırı aşarsa hata verir.
type valueLimitReader struct {
	io.ReadCloser
	max      int
	since    int
	depth    int
	inString bool
	escape   bool
}

func (l *valueLimitReader) Read(p []byte) (int, error) {
	n, err := l.ReadCloser.Read(p)
	exceeded := false
	for _, c := range p[:n] {
		l.since++
		if l.since > l.max {
			exceeded = true
		}
		if l.inString {
			switch {
			case l.escape:
				l.escape = false
			case c == '\\':
				l.escape = true
			case c == '"':
				l.inString = false
			}
			continue
		}
		switch c {
		case '"':
			l.inString = true
		case '{', '[':
			l.depth++
		case '}', ']':
			if l.depth > 0 {
				l.depth--
			}
			if l.depth == 0 {
				l.since = 0 // üst düzey değer tamamlandı
			}
		}
	}
	if exceeded {
		return n, fmt.Errorf("%w (sınır %d MiB)", ErrMessageTooLarge, l.max>>20)
	}
	return n, err
}

// bodyLimit bir http yanıt gövdesini iletiye göre sınırlar: text/event-stream için iki satır sonu arasındaki olay, diğerleri için bütün gövde bir iletidir.
type bodyLimit struct {
	io.ReadCloser
	max    int
	sse    bool
	since  int
	lastNL bool
}

func (b *bodyLimit) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	exceeded := false
	for _, c := range p[:n] {
		b.since++
		if b.since > b.max {
			exceeded = true
		}
		if !b.sse {
			continue
		}
		switch c {
		case '\n':
			if b.lastNL {
				b.since = 0
			}
			b.lastNL = true
		case '\r':
		default:
			b.lastNL = false
		}
	}
	if exceeded || b.since > b.max {
		return n, fmt.Errorf("%w (sınır %d MiB)", ErrMessageTooLarge, b.max>>20)
	}
	return n, err
}

// guardTransport bildirimdeki başlıkları her isteğe ekler (değerler bağlanma anında çözülmüştür; hiçbir yere yazılmaz) ve yanıt gövdesini ileti sınırıyla sarar.
type guardTransport struct {
	base    http.RoundTripper
	headers map[string]string
	max     int
}

func (t guardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	for name, value := range t.headers {
		clone.Header.Set(name, value)
	}
	resp, err := t.base.RoundTrip(clone)
	if err != nil {
		return resp, err
	}
	resp.Body = &bodyLimit{ReadCloser: resp.Body, max: t.max, sse: strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")}
	return resp, nil
}

// newHTTPClient bağlayıcı isteklerinin (MCP oturumu ve SSE yoklaması) ortak istemcisidir: başka bir ana makineye yönlendirmeyi REDDEDER (başlıklar, gizli değer dahil, oraya gitmesin);
// aynı ana makineye yönlendirme başlıkları korur.
func newHTTPClient(headers map[string]string, maxMessage int) *http.Client {
	return &http.Client{
		Transport: guardTransport{base: http.DefaultTransport, headers: headers, max: maxMessage},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("çok fazla yönlendirme")
			}
			if req.URL.Host != via[0].URL.Host {
				return fmt.Errorf("başka bir ana makineye yönlendirme reddedildi (%s)", req.URL.Host)
			}
			// Aynı ana makinede bile şema düşürmek (https -> http) gizli başlığı düz metin gönderirdi.
			if req.URL.Scheme != via[0].URL.Scheme {
				return fmt.Errorf("şema değiştiren yönlendirme reddedildi (%s -> %s)", via[0].URL.Scheme, req.URL.Scheme)
			}
			return nil
		},
	}
}

// sanitizeText bir araç açıklamasından denetim karakterlerini (\n ve \t hariç) ve görünmez biçim karakterlerini (sıfır genişlikli, çift yönlü, BOM, yumuşak kısa çizgi gibi Unicode Cf) siler:
// gizli talimat ya da yanıltıcı görünüm taşımasınlar. Bağlayıcının kendisine ya da öteki araçlara dokunmaz.
func sanitizeText(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, text)
}

// sanitizeSchema bir şemadaki HER metin değerini (description, title, enum, default, examples, const, ...) sanitizeText'ten geçirir (derin kopyada; özgün değişmez). Harita ANAHTARLARI
// (özellik adları dahil) olduğu gibi kalır.
func sanitizeSchema(value any) any {
	switch v := value.(type) {
	case string:
		return sanitizeText(v)
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = sanitizeSchema(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = sanitizeSchema(item)
		}
		return out
	}
	return value
}

// truncateText metni bayt sınırında (karakter ortasında kesmeden) kısaltır ve "…" ekler.
func truncateText(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return strings.ToValidUTF8(text[:max], "") + "…"
}

// scrubArgs argümanların derin kopyasını verir; bilinen gizli değerler "•••" olur. Kancaya yalnız bu kopya gider.
func scrubArgs(value any, secrets []string) any {
	switch v := value.(type) {
	case string:
		for _, secret := range secrets {
			if len(secret) >= 4 {
				v = strings.ReplaceAll(v, secret, "•••")
			}
		}
		return v
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = scrubArgs(item, secrets)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = scrubArgs(item, secrets)
		}
		return out
	}
	return value
}

// oversizedResult çağrı sonucunun JSON boyutu sınırı aşıyorsa ajanlara dönecek isError sonucunu verir.
func oversizedResult(result *mcp.CallToolResult, limit int) *mcp.CallToolResult {
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) <= limit {
		return nil
	}
	text := fmt.Sprintf("sonuç çok büyük (%d KiB, sınır %d KiB)", (len(encoded)+1023)/1024, limit/1024)
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}
