package agents

import (
	"errors"
	"testing"
	"time"
)

func TestCommitMessageComesFromTheCommitItself(t *testing.T) {
	script := "python3 - <<'PY'\nimport json,sys,os\nprint(1)\nPY\n"
	cases := []struct{ name, command, output, want string }{
		{"betikten sonra -F", script + "git add a && git commit -q -F /tmp/m.txt", "", ""},
		{"betikten sonra -m", script + "git commit -q -m 'HOT-1: konu'", "", "HOT-1: konu"},
		{"betikten sonra çıktı", script + "git commit -F /tmp/m.txt", "[main a1b2c3d] HOT-1: konu\n", "HOT-1: konu"},
		{"dosyaya yazılan mesaj", "cat > /tmp/m.txt <<'EOF'\n## Başlık\nEOF\ngit commit -q -F /tmp/m.txt", "", ""},
		{"stdin", script + "git commit -q -F - <<'EOF'\nHOT-5 baslik\n\ngovde\nEOF", "", "HOT-5 baslik"},
		{"stdin, sonra push", "git commit --file=- <<EOF && git push\nHOT-6 baslik\nEOF", "", "HOT-6 baslik"},
		{"alt kabukta heredoc", "git commit -m \"$(cat <<'EOF'\nHOT-7 baslik\n\ngovde\nEOF\n)\"", "", "HOT-7 baslik"},
		{"-am", `git commit -am "HOT-8 konu"`, "", "HOT-8 konu"},
		{"başka komutun -m'i", "python3 -m json.tool a.json; git commit -q -F m", "", ""},
		{"iki commit", "git commit -F a; git commit -F b", "[x a1b2c3d] ilk\n[x b1b2c3d] ikinci\n", "ikinci"},
		{"satır devamı", "git add a; \\\ngit commit -m konu", "", "konu"},
		{"npx ile", "npx --yes -p yarn@1.22.22 -- git commit -m 'HOT-9 konu'", "", "HOT-9 konu"},
	}
	for _, c := range cases {
		got := Classify(bash(t, c.command, c.output))
		if msg, _ := got.Refs["message"].(string); got.Kind != "commit" || msg != c.want {
			t.Errorf("%s: %s %q, beklenen %q", c.name, got.Kind, msg, c.want)
		}
	}
	if got := Classify(bash(t, "git commit -q -F m", "")); got.Summary != "Commit" {
		t.Errorf("mesajı bilinmeyen commit: %q", got.Summary)
	}
	for _, text := range []string{`pgrep -f "git commit -F"`, "cat > a.md <<'EOF'\ngit commit -m x\nEOF", "git commit-tree abc -m sim"} {
		if got := Classify(bash(t, text, "")); got.Kind == "commit" {
			t.Errorf("%q commit sayılmamalı", text)
		}
	}
}

func TestCommitDir(t *testing.T) {
	cases := []struct{ command, want string }{
		{"git commit -m x", "/w"},
		{"cd /repo && git commit -m x", "/repo"},
		{"cd /repo 2>/dev/null; cd web && git commit -m x", "/repo/web"},
		{"cd /repo && git commit -m x && cd /other", "/repo"},
		{`git -C "/my repo" commit -m x`, "/my repo"},
		{"W=/wt; R=$W/hotel\ncd \"$R\" && git commit -m x", "/wt/hotel"},
		{"S=/wt; for r in a b; do d=${S}/$r; git -C $d commit -m x; done", "/wt/b"},
		{"W=$(mktemp -d); cd $W && git commit -m x", ""},
		{"cd $W && git -C /repo commit -m x", "/repo"},
		{"cd /repo; go test ./...", ""},
	}
	for _, c := range cases {
		if got := CommitDir(c.command, "/w"); got != c.want {
			t.Errorf("%q: %q, beklenen %q", c.command, got, c.want)
		}
	}
}

func TestCommitSubjectOnlyWhenTheCommitIsFresh(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	out, failure := "1800000000 HOT-1: konu satırı", error(nil)
	r := NewGitResolver(func(string, ...string) (string, error) { return out, failure }, time.Minute)
	if got := r.CommitSubject("/repo", at); got != "HOT-1: konu satırı" {
		t.Errorf("taze commit: %q", got)
	}
	if got := r.CommitSubject("/repo", at.Add(time.Second)); got != "" {
		t.Errorf("önceki commit bu komutun sayılmamalı: %q", got)
	}
	if got := r.CommitSubject("", at); got != "" {
		t.Errorf("dizin bilinmiyor: %q", got)
	}
	failure = errors.New("depo değil")
	if got := r.CommitSubject("/repo", at); got != "" {
		t.Errorf("git hatası: %q", got)
	}
}

func TestGitCallsInsideTextAreNotCalls(t *testing.T) {
	for _, text := range []string{`grep -rn "git push" docs`, "python3 - <<'PY'\n# git push origin main\nPY", "cat > a.md <<'EOF'\ngit push\nEOF"} {
		if got := Classify(bash(t, text, "")); got.Kind == "push" || IsGitWriteCommand(text) {
			t.Errorf("%q push sayılmamalı", text)
		}
	}
	if got := Classify(bash(t, `git -c a=b -C "/my repo" push -q origin HEAD:main 2>&1 | tail -3`, "")); got.Summary != "Push: main" {
		t.Errorf("seçenekli push: %q", got.Summary)
	}
	if !IsGitWriteCommand("if true; then git commit -m x; fi") {
		t.Error("koşul içindeki commit yazmadır")
	}
}

func TestToolDirsPutsTheWrittenRepoFirst(t *testing.T) {
	h := bash(t, "cd /a && ls; R=/b; cd $R && git commit -q -F m", "")
	h.Cwd = "/w"
	if got := ToolDirs(h); len(got) != 2 || got[0] != "/b" || got[1] != "/a" {
		t.Errorf("dizinler: %v", got)
	}
}
