package connectors

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/agentshell/agentshell/internal/domain"
)

// ProbeTool bir deneme bağlantısında bulunan araçtır (ad ve kısaltılmış açıklama).
type ProbeTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ProbeResult deneme bağlantısının sonucudur: bulunan araçlar ve araç listesi sınırlarının notları.
type ProbeResult struct {
	Tools []ProbeTool `json:"tools"`
	Notes []string    `json:"notes,omitempty"`
}

// Probe bir bağlayıcı kaydını TEK SEFERLİK dener (paket yazım aracının deneme çalıştırması): bağlanır, initialize ve tools/list yapar, bağlantıyı ve (stdio ise) süreci kapatır. Hiçbir kayıt, takma
// ad ya da izleme döngüsü oluşturmaz; araç çağırmaz. values gizli/parametre değerleridir (rec içindeki ${AD} başvuruları bunlarla çözülür). Süreç launcher ile başlatılır (daemon'da görünür bir
// Run olur). Süre sınırını çağıran ctx ile verir.
func Probe(ctx context.Context, launcher Launcher, rec domain.Connector, values map[string]string, limits Limits, version string) (ProbeResult, error) {
	limits = limits.withDefaults()
	if version == "" {
		version = "dev"
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "agentshell", Version: version}, nil)
	var (
		transport mcp.Transport
		proc      *StdioProc
	)
	stopProc := func() {
		if proc == nil {
			return
		}
		if proc.Stdin != nil {
			_ = proc.Stdin.Close()
		}
		if proc.Stdout != nil {
			_ = proc.Stdout.Close()
		}
		if proc.Stop != nil {
			stopCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			proc.Stop(stopCtx)
			cancel()
		}
	}
	switch rec.Transport {
	case "stdio":
		if launcher == nil {
			return ProbeResult{}, errors.New("süreç başlatıcı yok")
		}
		spec, err := probeStdioSpec(rec, values)
		if err != nil {
			return ProbeResult{}, err
		}
		if proc, err = launcher.StartStdio(ctx, spec); err != nil {
			return ProbeResult{}, fmt.Errorf("süreç başlatılamadı: %v", err)
		}
		transport = &mcp.IOTransport{Reader: &valueLimitReader{ReadCloser: proc.Stdout, max: limits.MessageBytes}, Writer: proc.Stdin}
	case "http":
		headers, err := resolveHeaders(rec.Headers, values)
		if err != nil {
			return ProbeResult{}, err
		}
		for name := range headers {
			if !validHeaderName(name) {
				return ProbeResult{}, fmt.Errorf("geçersiz başlık adı: %q", name)
			}
		}
		transport = &mcp.StreamableClientTransport{Endpoint: rec.URL, HTTPClient: newHTTPClient(headers, limits.MessageBytes)}
	default:
		return ProbeResult{}, fmt.Errorf("bilinmeyen taşıma: %q", rec.Transport)
	}
	sess, err := client.Connect(ctx, transport, nil)
	if err != nil {
		stopProc()
		return ProbeResult{}, fmt.Errorf("MCP oturumu açılamadı: %v", err)
	}
	e := &entry{m: &Manager{cfg: Config{Limits: limits}}, rec: rec}
	listed, err := e.listTools(ctx, sess)
	_ = sess.Close()
	stopProc()
	if err != nil {
		return ProbeResult{}, fmt.Errorf("araç listesi alınamadı: %v", err)
	}
	out := ProbeResult{Tools: make([]ProbeTool, 0, len(listed.tools)), Notes: listed.notes}
	for _, item := range listed.tools {
		out.Tools = append(out.Tools, ProbeTool{Name: item.Name, Description: item.Description})
	}
	return out, nil
}

// probeStdioSpec stdio kaydından süreç belirtimini üretir (bağlanma yolundaki stdioSpec ile aynı kurallar: ayrılmış komut bu ikiliye çözülür, gizli ortam ayrı verilir).
func probeStdioSpec(rec domain.Connector, values map[string]string) (StdioSpec, error) {
	e := &entry{rec: rec}
	return e.stdioSpec(values)
}
