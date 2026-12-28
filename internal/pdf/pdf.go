// Package pdf bir HTML belgesini makinedeki Chrome türü tarayıcıyla PDF dosyasına çevirir.
package pdf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrNoBrowser PDF'e çevirecek bir tarayıcı bulunamadığını söyler.
var ErrNoBrowser = errors.New("PDF için bu bilgisayarda Google Chrome, Microsoft Edge ya da Chromium kurulu olmalı")

const timeout = 30 * time.Second

var browsers = []string{
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
	"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	"google-chrome", "chromium", "chromium-browser", "microsoft-edge",
}

func findBrowser() (string, error) {
	for _, name := range browsers {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", ErrNoBrowser
}

// Print html'i out dosyasına PDF olarak yazar. Tarayıcı boş ve geçici bir profille açılır: kullanıcının oturumlarına dokunmaz, pencere göstermez.
func Print(ctx context.Context, html []byte, out string) error {
	browser, err := findBrowser()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "agentshell-pdf-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "page.html")
	if err = os.WriteFile(source, html, 0o600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, "--headless", "--disable-gpu", "--no-first-run", "--disable-extensions", "--disable-background-networking",
		"--use-mock-keychain", "--password-store=basic", "--user-data-dir="+filepath.Join(dir, "profile"), "--no-pdf-header-footer", "--print-to-pdf="+out, "file://"+source)
	cmd.WaitDelay = time.Second // alt süreçler çıktıyı açık tutarsa beklenmez
	output, runErr := cmd.CombinedOutput()
	if info, statErr := os.Stat(out); statErr == nil && info.Size() > 0 {
		return nil
	}
	return fmt.Errorf("PDF hazırlanamadı: %w", errors.Join(runErr, errors.New(lastLine(string(output)))))
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}
