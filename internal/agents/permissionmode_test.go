package agents

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadPermissionModeTakesTheUsersLastChoice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.jsonl")
	body := `{"type":"user","permissionMode":"default","cwd":"/a"}
{"type":"user","permissionMode":"auto"}
{"type":"user","toolUseResult":{"permissionMode":"bypassPermissions"}}
{"type":"assistant","permissionMode":"bypassPermissions"}
{"type":"user","message":{"content":"{\"permissionMode\":\"bypassPermissions\"}"}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ReadPermissionMode(path); got != "auto" {
		t.Fatalf("kip = %q", got)
	}
	if ReadPermissionMode(path+"yok") != "" || ReadStartDir(path) != "/a" {
		t.Fatal("olmayan dosya ya da başlangıç klasörü")
	}
}
