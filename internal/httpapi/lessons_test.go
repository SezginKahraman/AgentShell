package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/lessons"
)

func lessonFolder(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, lessons.SignatureFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("## Kasa kapalı\n- Hata: `vault is sealed`\n- Çözüm: Arayüzden aç.\n- Ders: vault.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "gateway")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	return work
}

func TestFailedRunCarriesItsKnownError(t *testing.T) {
	srv, m := testServer(t)
	work := lessonFolder(t)
	start := func(command string) string {
		run, err := m.Start(context.Background(), domain.StartSpec{Command: command, Cwd: work, Kind: "task"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = m.Wait(context.Background(), run.ID, "exit", 10*time.Second); err != nil {
			t.Log(err)
		}
		return run.ID
	}
	failed, passed := start("echo 'Vault is sealed'; exit 1"), start("echo 'Vault is sealed'")
	logs := func(id string) (out struct{ Lessons []lessons.Match }) {
		_, body := panelDo(t, srv, http.MethodGet, "/api/runs/"+id+"/logs?tail=1", nil, nil)
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := logs(failed).Lessons; len(got) != 1 || got[0].Title != "Kasa kapalı" || got[0].Line != "Vault is sealed" || !strings.HasSuffix(got[0].Doc, "/.claude/lessons/vault.md") {
		t.Fatalf("düşen run: %+v", got)
	}
	if got := logs(passed).Lessons; got != nil {
		t.Fatalf("başarılı run ders göstermemeli: %+v", got)
	}
	_, body := panelDo(t, srv, http.MethodGet, "/api/history", nil, nil)
	if n := strings.Count(string(body), `"known_error":"Kasa kapalı"`); n != 1 {
		t.Fatalf("geçmişte known_error %d kez: %s", n, body)
	}
}

func TestAgentGetsTheKnownFixWithItsError(t *testing.T) {
	srv, _ := testServer(t)
	work := lessonFolder(t)
	postFixture(t, srv.URL, "user_prompt_submit_track.json")
	fixture, err := os.ReadFile(filepath.Join("..", "agents", "testdata", "user_prompt_submit_track.json"))
	if err != nil {
		t.Fatal(err)
	}
	var tracked struct {
		SessionID string `json:"session_id"`
	}
	_ = json.Unmarshal(fixture, &tracked)
	send := func(session, agent, event, text string) string {
		raw, _ := json.Marshal(map[string]any{"session_id": session, "agent_id": agent, "hook_event_name": event, "cwd": work, "tool_name": "Bash", "tool_input": map[string]string{"command": "make run"}, "error": text})
		resp, err := http.Post(srv.URL+"/api/agent-events/claude-code", "application/json", strings.NewReader(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Output struct {
				Event   string `json:"hookEventName"`
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if out.Output.Context != "" && out.Output.Event != event {
			t.Fatalf("olay adı = %q", out.Output.Event)
		}
		return out.Output.Context
	}
	const text = "Exit code 1\nfatal: Vault is sealed"
	if note := send(tracked.SessionID, "", "PostToolUseFailure", text); !strings.Contains(note, "Arayüzden aç.") || !strings.Contains(note, "vault.md") {
		t.Fatalf("not = %q", note)
	}
	if note := send(tracked.SessionID, "", "PostToolUseFailure", text); note != "" {
		t.Fatalf("aynı ders yinelenmemeli: %q", note)
	}
	if note := send(tracked.SessionID, "sub-1", "PostToolUseFailure", text); note == "" {
		t.Fatal("alt ajan kendi hatasının çözümünü almalı")
	}
	if note := send(tracked.SessionID, "sub-2", "PostToolUseFailure", "Exit code 1\nbaşka hata"); note != "" {
		t.Fatalf("bilinmeyen hata: %q", note)
	}
	if note := send("takipsiz", "", "PostToolUseFailure", text); note != "" {
		t.Fatalf("takipsiz sohbet: %q", note)
	}
}
