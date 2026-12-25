package chat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeBinary(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolveCLIPrecedence(t *testing.T) {
	home := t.TempDir()
	ext := filepath.Join(home, ".vscode", "extensions")
	old := writeBinary(t, filepath.Join(ext, "anthropic.claude-code-2.1.9-darwin-arm64", "resources", "native-binary", "claude"))
	newest := writeBinary(t, filepath.Join(ext, "anthropic.claude-code-2.1.340-darwin-arm64", "resources", "native-binary", "claude"))
	writeBinary(t, filepath.Join(ext, "anthropic.claude-code-2.1.1000-darwin-arm64", "resources", "native-binary", "not-claude"))
	onPath := "/usr/local/bin/claude"
	lookPath := func(string) (string, error) { return onPath, nil }
	setting := writeBinary(t, filepath.Join(t.TempDir(), "my-claude"))

	// Ayar her şeyin önünde gelir.
	if path, source, err := ResolveCLI(setting, home, lookPath); err != nil || path != setting || source != SourceSetting {
		t.Errorf("ayar: %q %q %v", path, source, err)
	}
	// Ayar yoksa en yeni VS Code uzantısı (sürüm sayısal karşılaştırılır: 2.1.340 > 2.1.9), PATH'ten önce.
	if path, source, err := ResolveCLI("", home, lookPath); err != nil || path != newest || source != SourceVSCode || path == old {
		t.Errorf("vscode: %q %q %v", path, source, err)
	}
	// Uzantı yoksa PATH.
	if path, source, err := ResolveCLI("", t.TempDir(), lookPath); err != nil || path != onPath || source != SourcePath {
		t.Errorf("path: %q %q %v", path, source, err)
	}
	// PATH'te de yoksa Claude Desktop'ın indirdiği en yeni ikili (araya özet klasörü giren ve girmeyen düzen).
	desktopHome := t.TempDir()
	root := filepath.Join(desktopHome, "Library", "Application Support", "Claude", "claude-code")
	writeBinary(t, filepath.Join(root, "2.1.99", "claude.app", "Contents", "MacOS", "claude"))
	desktop := writeBinary(t, filepath.Join(root, "2.1.358", "2e91923ba1d1", "claude.app", "Contents", "MacOS", "claude"))
	missing := func(string) (string, error) { return "", errors.New("yok") }
	if path, source, err := ResolveCLI("", desktopHome, missing); err != nil || path != desktop || source != SourceDesktop {
		t.Errorf("desktop: %q %q %v", path, source, err)
	}
	if DefaultApp(desktopHome) != "desktop" || DefaultApp(home) != "vscode" || DefaultApp(t.TempDir()) != "vscode" {
		t.Error("varsayılan uygulama yanlış")
	}
	// Hiçbiri yoksa hata.
	none := func(string) (string, error) { return "", errors.New("yok") }
	if _, _, err := ResolveCLI("", t.TempDir(), none); !errors.Is(err, ErrCLINotFound) {
		t.Errorf("bulunamadı: %v", err)
	}
	// Ayar mutlak bir yol olmalı.
	if _, _, err := ResolveCLI("claude", home, lookPath); !errors.Is(err, ErrCLINotFound) {
		t.Errorf("göreli ayar: %v", err)
	}
	// Ayarlı yol çalıştırılabilir değilse sessizce başka ikiliye düşülmez: hata verir.
	if _, source, err := ResolveCLI(filepath.Join(t.TempDir(), "yok"), home, lookPath); !errors.Is(err, ErrCLINotFound) || source != SourceSetting {
		t.Errorf("geçersiz ayar: %v %q", err, source)
	}
}

func TestCLIInfoReportsVersion(t *testing.T) {
	h := newHarness(t, nil)
	info := h.runner.CLIInfo(context.Background())
	if info.Version != "2.1.340 (Claude Code)" || info.Source != SourceSetting || info.Error != "" || filepath.Base(info.Path) != "fake-claude.sh" {
		t.Errorf("info = %+v", info)
	}
	missing := newHarness(t, func(c *Config) {
		c.CLI = func(context.Context) (string, string, error) { return "", SourcePath, ErrCLINotFound }
	})
	if info = missing.runner.CLIInfo(context.Background()); info.Error == "" || info.Version != "" {
		t.Errorf("bulunamayan ikili hata göstermeli: %+v", info)
	}
}
