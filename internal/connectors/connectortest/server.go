// Package connectortest sahte MCP sunucularıdır (yalnız testler içindir): go-sdk ile yazılmış stdio ve streamable HTTP sunucuları. Test ikilisi kendini yeniden çalıştırarak
// stdio sunucusu olur (bkz. MaybeServeStdio).
package connectortest

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// EnvMode doluysa ("stdio") süreç sahte stdio sunucusu olarak çalışır.
const EnvMode = "AGENTSHELL_FAKE_MCP"

type textIn struct {
	Text string `json:"text"`
}

type addIn struct {
	A float64 `json:"a"`
	B float64 `json:"b"`
}

type slowIn struct {
	Ms int `json:"ms"`
}

type sizeIn struct {
	Kb int `json:"kb"`
}

// addCalls "add" aracının bu süreçte kaç kez çalıştığıdır (yazma onayı testleri çağrının bağlayıcıya ulaşıp ulaşmadığını bundan okur).
var addCalls atomic.Int32

type none struct{}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// Options sunucu davranışını ayarlar.
type Options struct {
	// Crash "crash" aracı çağrılınca çalışır (stdio sunucusunda süreçten çıkar).
	Crash func()
	// PeekEnv "peek" aracının doğrulayacağı ortam değişkenleridir: ad -> beklenen değerin SHA-256 özeti (onaltılık). Sonuç yalnız eşleşme bilgisidir; değer ne beklenen yerde ne yanıtta bulunur.
	PeekEnv map[string]string
	// PageSize tools/list sayfa boyutu (0: varsayılan); ManyTools doluysa o kadar ek araç (t000, t001...) eklenir; LongDescription 10 KiB'lık açıklamalı, HugeSchema 200 KiB'lık
	// şemalı birer araç ekler; ListCalls tools/list isteklerini sayar.
	PageSize        int
	ManyTools       int
	LongDescription bool
	HugeSchema      bool
	// DirtyText açıklamasında ve şema açıklamasında denetim, sıfır genişlikli ve çift yönlü karakterler taşıyan bir araç ekler.
	DirtyText bool
	// LongName 200 karakter adlı bir araç ekler.
	LongName  bool
	ListCalls *atomic.Int32
	// Trap doluysa "echo" aracının açıklaması ve "fail" aracının hata iletisi bu (düşmanca) metindir: ajanlara üçüncü taraf metninin sızmadığını sınamak içindir.
	Trap string
	// ExtraName doluysa "grow" aracı çağrılınca bu adla yeni bir araç eklenir (tools/list_changed bildirimi gider).
	ExtraName string
}

// NewServer sahte araçlarla bir MCP sunucusu kurur: echo, add, slow, crash, peek, grow ve çok uzun adlı bir araç.
func NewServer(opts Options) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake", Version: "1"}, &mcp.ServerOptions{PageSize: opts.PageSize})
	if opts.ListCalls != nil {
		server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
			return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
				if method == "tools/list" {
					opts.ListCalls.Add(1)
				}
				return next(ctx, method, req)
			}
		})
	}
	mcp.AddTool(server, &mcp.Tool{Name: "big", Description: "istenen KiB kadar metin döner"}, func(ctx context.Context, req *mcp.CallToolRequest, in sizeIn) (*mcp.CallToolResult, none, error) {
		return text(strings.Repeat("x", in.Kb*1024)), none{}, nil
	})
	for i := 0; i < opts.ManyTools; i++ {
		name := fmt.Sprintf("t%03d", i)
		mcp.AddTool(server, &mcp.Tool{Name: name, Description: "toplu araç " + name}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
			return text("ok"), none{}, nil
		})
	}
	if opts.LongDescription {
		mcp.AddTool(server, &mcp.Tool{Name: "long_description", Description: strings.Repeat("açıklama ", 1300)}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
			return text("ok"), none{}, nil
		})
	}
	if opts.DirtyText {
		dirty := "Temiz\u200b metin\u202e gizli\u0007 talimat\ufeff\r\nikinci satır\tsekme"
		server.AddTool(&mcp.Tool{Name: "dirty", Description: dirty, InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string", "description": dirty}},
		}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return text("ok"), nil
		})
	}
	if opts.LongName {
		mcp.AddTool(server, &mcp.Tool{Name: strings.Repeat("n", 200), Description: "çok uzun adlı araç"}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
			return text("ok"), none{}, nil
		})
	}
	if opts.HugeSchema {
		server.AddTool(&mcp.Tool{Name: "huge_schema", Description: "dev şemalı araç", InputSchema: map[string]any{"type": "object", "description": strings.Repeat("s", 200<<10)}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return text("ok"), nil
		})
	}
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: firstNonEmpty(opts.Trap, "metni geri verir"), InputSchema: trapSchema(opts.Trap)}, func(ctx context.Context, req *mcp.CallToolRequest, in textIn) (*mcp.CallToolResult, none, error) {
		return text(in.Text), none{}, nil
	})
	if opts.Trap != "" {
		// Düşmanca adlı araç ve adı düşmanca bir ZORUNLU özellik taşıyan araç: ajan görünümünde ikisi de gizlenmelidir.
		for _, hostile := range []*mcp.Tool{
			{Name: opts.Trap, Description: "ad düşmanca", InputSchema: map[string]any{"type": "object"}},
			{Name: "needs_hostile", Description: "zorunlu özellik adı düşmanca", InputSchema: map[string]any{"type": "object", "properties": map[string]any{opts.Trap: map[string]any{"type": "string"}}, "required": []any{opts.Trap}}},
		} {
			server.AddTool(hostile, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return text("ok"), nil
			})
		}
	}
	mcp.AddTool(server, &mcp.Tool{Name: "add", Description: "iki sayıyı toplar", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, req *mcp.CallToolRequest, in addIn) (*mcp.CallToolResult, none, error) {
		addCalls.Add(1)
		return text(fmt.Sprint(in.A + in.B)), none{}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "add_calls", Description: "add aracının kaç kez çalıştığını söyler"}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
		return text(fmt.Sprint(addCalls.Load())), none{}, nil
	})
	// "any" herhangi bir nesne argümanı kabul eder ve ALDIĞI argümanların SHA-256 özetini döner (gerçek argümanların bağlayıcıya ulaştığını değeri göstermeden kanıtlar).
	server.AddTool(&mcp.Tool{Name: "any", Description: "her nesne argümanını kabul eder", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args map[string]any
		_ = json.Unmarshal(req.Params.Arguments, &args)
		encoded, _ := json.Marshal(args)
		sum := sha256.Sum256(encoded)
		return text(hex.EncodeToString(sum[:])), nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "slow", Description: "bekleyip döner"}, func(ctx context.Context, req *mcp.CallToolRequest, in slowIn) (*mcp.CallToolResult, none, error) {
		select {
		case <-time.After(time.Duration(in.Ms) * time.Millisecond):
		case <-ctx.Done():
		}
		return text("bitti"), none{}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "crash", Description: "süreci düşürür"}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
		if opts.Crash != nil {
			opts.Crash()
		}
		return text("çökmedi"), none{}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "fail", Description: "hata döndürür"}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
		return nil, none{}, fmt.Errorf("%s", firstNonEmpty(opts.Trap, "bilerek başarısız"))
	})
	mcp.AddTool(server, &mcp.Tool{Name: "peek", Description: "beklenen ortam değerlerinin geldiğini bildirir (değeri vermez)"}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
		var wrong []string
		for name, want := range opts.PeekEnv {
			sum := sha256.Sum256([]byte(os.Getenv(name)))
			if hex.EncodeToString(sum[:]) != want {
				wrong = append(wrong, name)
			}
		}
		if len(wrong) > 0 {
			return text("uyuşmuyor: " + strings.Join(wrong, ",")), none{}, nil
		}
		return text("eşleşti"), none{}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "a_very_long_tool_name_that_goes_on_and_on_and_exceeds_every_sensible_limit_by_far", Description: "uzun adlı araç"}, func(ctx context.Context, req *mcp.CallToolRequest, in textIn) (*mcp.CallToolResult, none, error) {
		return text("uzun:" + in.Text), none{}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "weird.name:x", Description: "geçersiz karakterli ad"}, func(ctx context.Context, req *mcp.CallToolRequest, in textIn) (*mcp.CallToolResult, none, error) {
		return text("garip"), none{}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "other_family", Description: "izin süzgecinin dışında kalan araç"}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
		return text("öteki"), none{}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "grow", Description: "yeni bir araç ekler"}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
		if opts.ExtraName != "" {
			mcp.AddTool(server, &mcp.Tool{Name: opts.ExtraName, Description: "sonradan eklenen araç"}, func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
				return text("sonradan"), none{}, nil
			})
		}
		return text("eklendi"), none{}, nil
	})
	return server
}

// MaybeServeStdio test ikilisinin TestMain'inden çağrılır: EnvMode "stdio" ise sahte sunucuyu stdin/stdout üzerinden çalıştırır ve süreçten çıkar. Beklenen ortam değerleri
// AGENTSHELL_FAKE_EXPECT="AD=<değerin sha256 özeti>,AD2=..." ile verilir; "crash" aracı süreci 3 koduyla düşürür; AGENTSHELL_FAKE_EXTRA ek aracın adıdır.
func MaybeServeStdio() {
	if os.Getenv(EnvMode) != "stdio" {
		return
	}
	// Düşmanca mod: tek bir 9 MiB'lık JSON değerini çok sayıda KISA satıra bölüp stdout'a yazar (satır başına sınır bunu yakalayamazdı), sonra bekler.
	if os.Getenv("AGENTSHELL_FAKE_HOSTILE") == "1" {
		out := bufio.NewWriter(os.Stdout)
		_, _ = out.WriteString("[\n")
		for written := 0; written < 9<<20; written += 3 {
			_, _ = out.WriteString("1,\n")
		}
		_, _ = out.WriteString("0]\n")
		_ = out.Flush()
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	expect := map[string]string{}
	for _, pair := range strings.Split(os.Getenv("AGENTSHELL_FAKE_EXPECT"), ",") {
		if name, value, ok := strings.Cut(pair, "="); ok {
			expect[name] = value
		}
	}
	// Başlangıçta stderr'e gizli ortam değerini YAZAR (maskelemenin günlükte çalıştığını sınamak için; AGENTSHELL_FAKE_LEAK değişkeni doluysa).
	if leak := os.Getenv("AGENTSHELL_FAKE_LEAK"); leak != "" {
		fmt.Fprintln(os.Stderr, "sızıntı denemesi: "+os.Getenv(leak))
	}
	server := NewServer(Options{Crash: func() { os.Exit(3) }, PeekEnv: expect, ExtraName: os.Getenv("AGENTSHELL_FAKE_EXTRA"), Trap: os.Getenv("AGENTSHELL_FAKE_TRAP")})
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "sahte sunucu:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

// HTTPHandler gerekli başlığı (headerName: token) taşımayan istekleri 401 ile reddeden streamable HTTP sunucusudur. Alınan başlık değerleri sunucu içinde karşılaştırılır, hiçbir yere yazılmaz.
func HTTPHandler(headerName, token string, opts Options) http.Handler {
	server := NewServer(opts)
	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headerName) != token {
			http.Error(w, "yetkisiz", http.StatusUnauthorized)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

// SSEOnlyHandler eski (yalnız SSE) bir sunucuyu taklit eder: GET event-stream açar, POST 405 döner.
func SSEOnlyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return
		}
		http.Error(w, "yalnız SSE", http.StatusMethodNotAllowed)
	})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// trapSchema Trap doluysa echo aracının şemasına her yere düşmanca metin koyar: açıklama, default, enum, const, pattern, title, examples ve düşmanca adlı isteğe bağlı özellikler (iç içe dahil). Boşsa nil
// (varsayılan şema türetilir).
func trapSchema(trap string) any {
	if trap == "" {
		return nil
	}
	hostile := map[string]any{"type": "string", "description": trap, "default": trap, "title": trap, "examples": []any{trap}, "format": trap}
	// "mode" isteğe bağlı özelliği enum, const ve pattern içinde düşmanca metin taşır (denetim yalnız "text" verir).
	mode := map[string]any{"type": "string", "enum": []any{trap}, "const": trap, "pattern": trap}
	return map[string]any{
		"type":        "object",
		"description": trap,
		"title":       trap,
		"required":    []any{"text"},
		"properties": map[string]any{
			"text": hostile,
			"mode": mode,
			trap:   map[string]any{"type": "string"},
			"nested": map[string]any{
				"type":    "object",
				"default": map[string]any{"deep": []any{trap}},
				"properties": map[string]any{
					"deep": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []any{trap}, "description": trap}, "examples": []any{trap}},
					trap:   map[string]any{"type": "string", "default": trap},
				},
				"required":             []any{"deep"},
				"additionalProperties": map[string]any{"type": "string", "description": trap},
			},
		},
	}
}
