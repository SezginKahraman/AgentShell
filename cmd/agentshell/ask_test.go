package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestAskPrintsOnlyTheResultAndReportsUsage(t *testing.T) {
	dir := t.TempDir()
	reports := []domain.UsageReport{}
	status := http.StatusNoContent
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var report domain.UsageReport
		_ = json.NewDecoder(r.Body).Decode(&report)
		reports = append(reports, report)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	t.Setenv("AGENTSHELL_URL", srv.URL)
	reply := func(result string) {
		script := "#!/bin/sh\ncat > /dev/null\ncat <<'EOF'\n" + result + "\nEOF\n"
		if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	schema := filepath.Join(dir, "schema.json")
	_ = os.WriteFile(schema, []byte("{}"), 0o600)
	ask := func(args ...string) (string, error) {
		r, w, _ := os.Pipe()
		in, _ := os.Open(schema)
		oldOut, oldIn := os.Stdout, os.Stdin
		os.Stdout, os.Stdin = w, in
		err := askCommand(append([]string{"-schema", schema}, args...))
		os.Stdout, os.Stdin = oldOut, oldIn
		_ = w.Close()
		out, _ := io.ReadAll(r)
		return string(out), err
	}
	usage := `"modelUsage":{"claude-haiku-5-5":{"inputTokens":1,"outputTokens":2,"costUSD":0.5}}`

	reply(`{"type":"result","structured_output":{"ok":true},` + usage + `}`)
	out, err := ask("-flow", "ozet", "-step", "bak")
	if err != nil || out != "{\"ok\":true}\n" {
		t.Fatalf("%q %v", out, err)
	}
	if len(reports) != 1 || reports[0].Flow != "ozet" || reports[0].Step != "bak" || reports[0].Account != dir || reports[0].Models["claude-haiku-5-5"].Cost != 0.5 {
		t.Fatalf("bildirim = %+v", reports)
	}
	status = http.StatusInternalServerError
	if out, err = ask("-title", "Nöbet"); err != nil || out != "{\"ok\":true}\n" || reports[1].Flow != "Nöbet" {
		t.Fatalf("bildirilemeyen ask bozuldu: %q %v %+v", out, err, reports)
	}
	reply(`{"type":"result","is_error":true,"result":"You've hit your session limit · resets 2:20pm",` + usage + `}`)
	out, err = ask()
	if err == nil || out != "" || !strings.Contains(err.Error(), "hit your session limit · resets 2:20pm") || len(reports) != 3 {
		t.Fatalf("limit = %q %v %d", out, err, len(reports))
	}
}
