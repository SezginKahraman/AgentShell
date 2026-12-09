package agents

import (
	"strings"
	"testing"
)

func TestRedactSummary(t *testing.T) {
	cmd := `export GITLAB_TOKEN=glpat-abc123 && curl -H "Authorization: Bearer eyJabc.def" https://x`
	got := RedactSummary(cmd, nil)
	for _, leaked := range []string{"glpat-abc123", "eyJabc.def"} {
		if strings.Contains(got, leaked) {
			t.Errorf("%q sızdı: %s", leaked, got)
		}
	}
	if !strings.Contains(got, "https://x") {
		t.Errorf("gizli olmayan kısım korunmalı: %s", got)
	}

	cases := map[string]string{
		"mysql -psecret -u root":              "secret",
		"tool --password hunter2 run":         "hunter2",
		"tool --password=hunter2 run":         "hunter2",
		"curl -H 'Bearer abc.def-ghi' x":      "abc.def-ghi",
		`API_KEY="top value" run`:             "top value",
		"deploy MY_SECRET=s3cr3t go":          "s3cr3t",
		"x " + strings.Repeat("aB3", 20) + "": strings.Repeat("aB3", 20),
	}
	for in, leaked := range cases {
		if out := RedactSummary(in, nil); strings.Contains(out, leaked) {
			t.Errorf("%q: %q sızdı: %s", in, leaked, out)
		}
	}

	if out := RedactSummary("deploy with LIBRARYTOKEN7 to stage", []string{"LIBRARYTOKEN7", ""}); strings.Contains(out, "LIBRARYTOKEN7") || !strings.Contains(out, "***") {
		t.Errorf("kütüphane secret'ı maskelenmedi: %s", out)
	}
	// Düz yol ve kelime dizileri bozulmamalı.
	plain := "Read · /Users/dev/projects/hotel/src/internal/some/very/long/path/without/dots"
	if out := RedactSummary(plain, nil); out != plain {
		t.Errorf("yol bozuldu: %s", out)
	}

	long := RedactSummary(strings.Repeat("a ", 500), nil)
	if r := []rune(long); len(r) != 300 || r[299] != '…' {
		t.Errorf("uzunluk %d, son %q", len(r), string(r[len(r)-1]))
	}
	if short := "kısa özet"; RedactSummary(short, nil) != short {
		t.Error("kısa metin değişmemeli")
	}
}

func TestRedactSummaryPasswordFlagForms(t *testing.T) {
	for _, in := range []string{"tool --password=hunter2 run", "tool --password hunter2 run", `tool --password="two words" run`, "tool --PASSWORD=hunter2"} {
		out := RedactSummary(in, nil)
		if strings.Contains(out, "hunter2") || strings.Contains(out, "two words") {
			t.Errorf("%q sızdırdı: %s", in, out)
		}
		if !strings.Contains(out, "run") && !strings.Contains(out, "--") {
			t.Errorf("%q gereğinden fazla maskelendi: %s", in, out)
		}
	}
}

func TestRedactSummaryURLCredentials(t *testing.T) {
	cases := map[string]string{
		"git clone https://user:glpat-xyz@git.example.com/x.git": "glpat-xyz",
		"mysql --url mysql://root:secret@127.0.0.1:3306/db":      "secret",
		"redis-cli -u redis://:pw@host:6379":                     "pw@",
		"curl https://token123@api.example.com/v1":               "token123",
	}
	for in, leaked := range cases {
		out := RedactSummary(in, nil)
		if strings.Contains(out, leaked) || !strings.Contains(out, "://***@") {
			t.Errorf("%q: %s", in, out)
		}
	}
	// Kullanıcı bilgisi olmayan adresler ve e-posta benzeri metinler bozulmamalı.
	for _, plain := range []string{"curl https://git.example.com/a@b/x", "git clone git@github.com:org/x.git", "open http://127.0.0.1:8080/health"} {
		if out := RedactSummary(plain, nil); out != plain {
			t.Errorf("%q değişti: %s", plain, out)
		}
	}
}

func TestRedactSummaryJSONSecrets(t *testing.T) {
	in := `curl -d '{"password":"hunter2","api_token": "abc","user":"ali","Secret_Key" : "xyz"}' https://x/login`
	out := RedactSummary(in, nil)
	for _, leaked := range []string{"hunter2", `"abc"`, "xyz"} {
		if strings.Contains(out, leaked) {
			t.Errorf("%q sızdı: %s", leaked, out)
		}
	}
	if !strings.Contains(out, `"user":"ali"`) || !strings.Contains(out, `"password":"***"`) {
		t.Errorf("gizli olmayan alan korunmalı, gizli olan ***: %s", out)
	}
}

func TestRedactSummaryPasswordShortFlagOnlyForMySQLClients(t *testing.T) {
	for _, in := range []string{"go test -parallel 4 ./...", "docker run -p8080:80 nginx", "grep -piq foo bar", "psql -pfoo"} {
		if out := RedactSummary(in, nil); out != in {
			t.Errorf("%q değişmemeliydi: %s", in, out)
		}
	}
	for _, in := range []string{"mysql -psecret -u root", "mysql -u root -psecret db", "mysqldump -psecret db", "mariadb -h x -psecret", "mysqladmin -psecret ping", "cd /x && mysql -psecret"} {
		if out := RedactSummary(in, nil); strings.Contains(out, "secret") {
			t.Errorf("%q sızdırdı: %s", in, out)
		}
	}
}

func TestRedactSummaryExtraSecretShapes(t *testing.T) {
	cases := map[string]string{
		"curl -u admin:hunter2 https://x":        "hunter2",
		"curl --user admin:hunter2 https://x":    "hunter2",
		"curl --user=admin:hunter2 https://x":    "hunter2",
		"DB_PASS=abc ./migrate":                  "abc",
		"DB_PWD=abc ./migrate":                   "abc",
		"AWS_CREDENTIALS=abc run":                "abc",
		"X_AUTH=abc run":                         "abc",
		"SESSION_COOKIE=abc run":                 "abc",
		"sshpass -p secret ssh h":                "secret",
		"mongosh -u root -p secret db":           "secret",
		"mongo -p secret":                        "secret",
		`{"db_pass":"abc","session_cookie":"c"}`: "abc",
	}
	for in, leaked := range cases {
		if out := RedactSummary(in, nil); strings.Contains(out, leaked) {
			t.Errorf("%q: %q sızdı: %s", in, leaked, out)
		}
	}
	// Kullanıcı adı gibi iki noktasız -u ve komut dışındaki -p değişmez.
	for _, plain := range []string{"mysql -u root", "go test -parallel 4", "docker run -p 8080:80 nginx", "ssh -u me host"} {
		if out := RedactSummary(plain, nil); out != plain {
			t.Errorf("%q değişti: %s", plain, out)
		}
	}
}
