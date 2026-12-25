package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPendingToolIsTheLastCallWithoutAResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	write := func(lines ...string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	use := func(id, name, input string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + input + `}]}}`
	}
	result := func(id string) string {
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `"}]}}`
	}
	write(`yarım satır"}`, use("a", "Read", `{"file_path":"/x"}`), result("a"), use("b", "Bash", `{"command":"make  up","description":"Servisi başlat"}`),
		`{"isSidechain":true,"message":{"content":[{"type":"tool_use","id":"c","name":"Grep","input":{}}]}}`, `{"type":"user","message":{"content":"düz metin"}}`)
	if name, detail := PendingTool(path); name != "Bash" || detail != "Servisi başlat" {
		t.Fatalf("%q %q", name, detail)
	}
	if name, detail := RunningTool(path); name != "Bash" || detail != "Servisi başlat" {
		t.Fatalf("çalışan araç %q %q", name, detail)
	}
	write(use("a", "Bash", `{"command":"ls"}`), result("a"))
	if name, detail := PendingTool(path); name != "" || detail != "" {
		t.Fatalf("bekleyen yokken %q %q", name, detail)
	}
	if name, _ := PendingTool(path + ".yok"); name != "" {
		t.Fatal("olmayan dosya")
	}
}
