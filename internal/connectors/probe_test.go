package connectors

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/connectors/connectortest"
	"github.com/agentshell/agentshell/internal/domain"
)

func probeNames(result ProbeResult) string {
	names := make([]string, len(result.Tools))
	for i, tool := range result.Tools {
		names[i] = tool.Name
	}
	return strings.Join(names, ",")
}

func TestProbeStdioListsToolsAndStopsTheProcess(t *testing.T) {
	launcher := &execLauncher{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rec := domain.Connector{Transport: "stdio", Command: "fake", Env: map[string]string{connectortest.EnvMode: "stdio"}}
	result, err := Probe(ctx, launcher, rec, nil, Limits{}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(probeNames(result), "echo") || !strings.Contains(probeNames(result), "add") {
		t.Fatalf("araçlar bulunmalı: %s", probeNames(result))
	}
	if launcher.started.Load() != 1 {
		t.Errorf("tek süreç başlamalı: %d", launcher.started.Load())
	}
	// Süreç deneme bitince durur.
	deadline := time.Now().Add(5 * time.Second)
	for launcher.running.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if launcher.running.Load() != 0 {
		t.Errorf("süreç durmalı: %d", launcher.running.Load())
	}
}

func TestProbeHTTPResolvesHeadersAndListsTools(t *testing.T) {
	srv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "sirli-anahtar-5", connectortest.Options{}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rec := domain.Connector{Transport: "http", URL: srv.URL, Headers: map[string]string{"X-Token": "${TOKEN}"}}
	result, err := Probe(ctx, nil, rec, map[string]string{"TOKEN": "sirli-anahtar-5"}, Limits{}, "test")
	if err != nil || !strings.Contains(probeNames(result), "echo") {
		t.Fatalf("%v %s", err, probeNames(result))
	}
	if _, err = Probe(ctx, nil, rec, map[string]string{"TOKEN": "yanlis"}, Limits{}, "test"); err == nil {
		t.Error("yanlış anahtarla bağlanılmamalı")
	}
}

func TestProbeFailsFastOnABadCommandAndCapsOnTheContext(t *testing.T) {
	launcher := &execLauncher{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := Probe(ctx, launcher, domain.Connector{Transport: "stdio", Command: "/yok/boyle/bir/komut"}, nil, Limits{}, "test"); err == nil || !strings.Contains(err.Error(), "süreç başlatılamadı") {
		t.Errorf("%v", err)
	}
	if _, err := Probe(ctx, launcher, domain.Connector{Transport: "ftp"}, nil, Limits{}, "test"); err == nil {
		t.Error("bilinmeyen taşıma reddedilmeli")
	}
	// Hiç yanıt vermeyen sunucu süre sınırında kesilir.
	short, stop := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer stop()
	started := time.Now()
	if _, err := Probe(short, launcher, domain.Connector{Transport: "stdio", Command: "fake", Env: map[string]string{connectortest.EnvMode: "silent"}}, nil, Limits{}, "test"); err == nil || time.Since(started) > 5*time.Second {
		t.Errorf("süre sınırı uygulanmalı: %v %v", err, time.Since(started))
	}
}
