package marketplace

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/marketplace/teamtest"
	"github.com/agentshell/agentshell/internal/store"
)

// jiraManifest ekip paketi örneğidir: http bağlayıcı; secret true ise zorunlu gizli parametre ister.
func teamManifest(name, version, extra string) string {
	return fmt.Sprintf(`apiVersion: agentshell.dev/v1
kind: Package
name: %s
version: %s
title: %s
description: Ekip paketi.
%sprovides:
  - type: mcp
    id: jira
    transport: http
    url: https://jira.example.test/mcp
`, name, version, name, extra)
}

const secretParams = "parameters:\n  - name: TOKEN\n    type: secret\n"

// pkgDigest dosya kümesinin paket özetidir (dizin için).
func pkgDigest(t *testing.T, files map[string]string) string {
	t.Helper()
	digest, err := Digest(writePackage(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

type teamPkg struct {
	name, version, path string
	files               map[string]string
	digest              string // boşsa hesaplanır
}

// indexFor dizin metnini üretir; her paket için özeti dosyalarından hesaplar (digest verilmişse onu kullanır).
func indexFor(t *testing.T, registry string, pkgs ...teamPkg) (string, map[string]string) {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "registry: %s\npackages:\n", registry)
	files := map[string]string{}
	for _, p := range pkgs {
		digest := p.digest
		if digest == "" {
			digest = pkgDigest(t, p.files)
		}
		fmt.Fprintf(&b, "  - name: %s\n    version: %s\n    path: %s\n    digest: %s\n", p.name, p.version, p.path, digest)
		for rel, content := range p.files {
			files[p.path+"/"+rel] = content
		}
	}
	if len(pkgs) == 0 {
		b.WriteString("  []\n")
	}
	files["index.yaml"] = b.String()
	return b.String(), files
}

func simplePkg(name, version, path, extra string) teamPkg {
	return teamPkg{name: name, version: version, path: path, files: map[string]string{"agentshell-package.yaml": teamManifest(name, version, extra)}}
}

type teamEnv struct {
	t     *testing.T
	home  string
	st    *store.Store
	teams *Teams
	reg   *Registry
	dir   string
	ctx   context.Context
}

func newTeamEnv(t *testing.T) *teamEnv {
	t.Helper()
	home := teamtest.Isolate(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	dir := filepath.Join(t.TempDir(), "registries")
	teams := NewTeams(TeamsConfig{Repo: st, Dir: dir, AllowLocalForTests: true})
	t.Cleanup(teams.Close)
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: t.TempDir(), Teams: teams})
	return &teamEnv{t: t, home: home, st: st, teams: teams, reg: reg, dir: dir, ctx: context.Background()}
}

func (e *teamEnv) add(url, ref string) domain.TeamRegistry {
	e.t.Helper()
	reg, err := e.teams.Add(e.ctx, AddInput{URL: url, Ref: ref})
	if err != nil {
		e.t.Fatal(err)
	}
	return reg
}

func TestValidateGitURLAcceptsOnlySafeForms(t *testing.T) {
	for _, ok := range []string{
		"https://git.example.com/team/registry.git", "https://git.example.com:8443/team/registry", "ssh://git@git.example.com/team/registry.git",
		"ssh://git@git.example.com:2222/team/registry.git", "ssh://git.example.com/team/registry", "git@git.example.com:team/registry.git", "deploy-bot@git.example.com:/srv/git/registry.git",
		"  https://git.example.com/a/b  ",
	} {
		if _, err := ValidateGitURL(ok); err != nil {
			t.Errorf("%q kabul edilmeli: %v", ok, err)
		}
	}
	for name, bad := range map[string]string{
		"boş":                     "",
		"file şeması":             "file:///tmp/repo",
		"file büyük harf":         "FILE:///tmp/repo",
		"yerel mutlak yol":        "/tmp/repo",
		"yerel göreli yol":        "./repo",
		"ev yolu":                 "~/repo",
		"windows yolu":            `C:\repo`,
		"ext taşıması":            "ext::sh -c touch% /tmp/pwned",
		"ext boşluksuz":           "ext::sh",
		"bilinmeyen yardımcı":     "foo::bar",
		"git şeması":              "git://git.example.com/repo",
		"düz http":                "http://git.example.com/repo",
		"ftp":                     "ftp://git.example.com/repo",
		"seçenek upload-pack":     "--upload-pack=touch /tmp/pwned",
		"seçenek tek tire":        "-oProxyCommand=evil",
		"seçenek gibi ana makine": "git@-oProxyCommand=evil:repo",
		"ssh ana makine seçenek":  "ssh://-oProxyCommand=evil/repo",
		"ssh kullanıcı seçenek":   "ssh://-oProxyCommand=evil@host/repo",
		"scp kullanıcı seçenek":   "-oProxyCommand=evil@host:repo",
		"https kullanıcı":         "https://user@git.example.com/repo",
		"https parola":            "https://user:secret@git.example.com/repo",
		"ssh parola":              "ssh://git:secret@git.example.com/repo",
		"sorgu":                   "https://git.example.com/repo?x=1",
		"parça":                   "https://git.example.com/repo#main",
		"boşluk":                  "https://git.example.com/my repo",
		"satır sonu":              "https://git.example.com/repo\n--upload-pack=x",
		"NUL":                     "https://git.example.com/repo\x00",
		"kabuk karakteri":         "https://git.example.com/repo;touch /tmp/x",
		"ters tırnak":             "https://git.example.com/`id`",
		"yol boş":                 "https://git.example.com",
		"yol kök":                 "https://git.example.com/",
		"yol ..":                  "https://git.example.com/../etc",
		"ana makine yok":          "https:///repo",
		"ana makine geçersiz":     "https://git_example.com/repo",
		"unicode ana makine":      "https://gıt.example.com/repo",
		"scp yol seçenek":         "git@git.example.com:--upload-pack=x",
		"scp yok":                 "git.example.com:repo",
		"çok uzun":                "https://git.example.com/" + strings.Repeat("a", 3000),
	} {
		if _, err := ValidateGitURL(bad); !errors.Is(err, ErrBadGitURL) {
			t.Errorf("%s reddedilmeli (%q): %v", name, bad, err)
		}
	}
}

func TestValidateGitRef(t *testing.T) {
	for _, ok := range []string{"", "main", "release/1.2", "v1.2.3", "feature_x+y", "  main  "} {
		if _, err := ValidateGitRef(ok); err != nil {
			t.Errorf("%q kabul edilmeli: %v", ok, err)
		}
	}
	for _, bad := range []string{"--upload-pack=x", "-b", "a..b", "a//b", "/x", "x/", "x.lock", ".hidden", "a/.b", "a b", "a;b", "a@{1}", "a\nb", "a~1", "a^", "a:b", "a?b", "a*b", "a[b", "a\\b", strings.Repeat("a", 300)} {
		if _, err := ValidateGitRef(bad); !errors.Is(err, ErrBadGitRef) {
			t.Errorf("%q reddedilmeli: %v", bad, err)
		}
	}
}

func TestGitCommandIsHardenedAndTheEnvironmentIsClean(t *testing.T) {
	args := cloneArgs(false, nil, "https://git.example.com/team/registry.git", "release/1.0", "/cache/dest")
	line := strings.Join(args, " ")
	for _, want := range []string{"-c protocol.file.allow=never", "-c core.hooksPath=/dev/null", "-c submodule.recurse=false", "clone", "--depth 1", "--no-recurse-submodules", "--branch=release/1.0"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q komutta olmalı: %s", want, line)
		}
	}
	// Adres ve hedef "--" ayırıcısından SONRA, ref seçenek olarak --branch= biçiminde.
	sep := -1
	for i, arg := range args {
		if arg == "--" {
			sep = i
		}
	}
	if sep < 0 || args[sep+1] != "https://git.example.com/team/registry.git" || args[sep+2] != "/cache/dest" || sep+3 != len(args) {
		t.Fatalf("-- ayırıcısı adresten hemen önce olmalı: %v", args)
	}
	for _, arg := range args[sep+1:] {
		if strings.HasPrefix(arg, "-") {
			t.Errorf("ayırıcıdan sonra seçenek olamaz: %q", arg)
		}
	}
	if strings.Contains(strings.Join(cloneArgs(false, nil, "https://x/y", "", "/d"), " "), "--branch") {
		t.Error("ref boşken --branch olmamalı")
	}
	// Ortam: ana süreçte tehlikeli değişkenler olsa bile yalnız izinli küme.
	for _, name := range []string{"GIT_SSH_COMMAND", "GIT_ASKPASS", "SSH_ASKPASS", "GIT_DIR", "GIT_WORK_TREE", "GIT_CONFIG_GLOBAL", "GIT_EXEC_PATH", "GIT_PROXY_COMMAND", "GIT_EXTERNAL_DIFF", "EDITOR", "GIT_TEMPLATE_DIR", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN"} {
		t.Setenv(name, "kotu")
	}
	t.Setenv("SSH_AUTH_SOCK", "/tmp/agent.sock")
	t.Setenv("HOME", "/home/test")
	t.Setenv("PATH", "/usr/bin:/bin")
	env := gitEnv(false, "/var/ust")
	got := map[string]string{}
	for _, item := range env {
		key, value, _ := strings.Cut(item, "=")
		got[key] = value
	}
	want := map[string]string{
		"HOME": "/home/test", "PATH": "/usr/bin:/bin", "SSH_AUTH_SOCK": "/tmp/agent.sock", "GIT_TERMINAL_PROMPT": "0", "GIT_ALLOW_PROTOCOL": "https:ssh",
		// Kullanıcı/sistem yapılandırması okunmaz; .gitattributes okunmaz; LFS indirmesi kapalı; depo keşfi ceiling'de durur.
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_ATTR_SOURCE": "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "GIT_LFS_SKIP_SMUDGE": "1", "GIT_CEILING_DIRECTORIES": "/var/ust",
	}
	if len(got) != len(want) {
		t.Fatalf("ortam yalnız izinli anahtarları taşımalı: %v", env)
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s=%q olmalı: %v", key, value, env)
		}
	}
	// SSH_AUTH_SOCK yoksa eklenmez.
	t.Setenv("SSH_AUTH_SOCK", "")
	if env = gitEnv(false, "/var/ust"); len(env) != len(want)-1 {
		t.Errorf("%v", env)
	}
	// Kullanıcının kimlik yardımcıları AÇIK -c değeri olarak aktarılır, süzgeç sürücüleri etkisizdir.
	withHelper := strings.Join(cloneArgs(false, []string{"osxkeychain", "!f() { :; }; f"}, "https://x/y", "", "/d"), "\x00")
	for _, want := range []string{"credential.helper=osxkeychain", "credential.helper=!f() { :; }; f", "filter.lfs.smudge=", "filter.lfs.process=", "filter.lfs.required=false"} {
		if !strings.Contains(withHelper, want) {
			t.Errorf("%q komutta olmalı", want)
		}
	}
	// Komut önizlemesi gizli değer taşımaz ve hedefi yer tutucudur.
	preview := CommandPreview("https://git.example.com/a/b.git", "main")
	if !strings.HasPrefix(preview, "git -c protocol.file.allow=never") || !strings.Contains(preview, "<önbellek>") || strings.Contains(preview, os.TempDir()) {
		t.Errorf("%s", preview)
	}
}

// Yerel depo anahtarı yalnız Teams yapılandırmasındaki bir alandır: üretim kodunda (test dosyası olmayan) tek yer tanımı ve kullanımıdır; ortam, ayar ya da bayrak okumaz.
func TestLocalRepoSwitchIsNotReachableFromProductionConfiguration(t *testing.T) {
	root := filepath.Join("..", "..")
	var hits []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, _ := os.ReadFile(path)
		if strings.Contains(string(data), "AllowLocalForTests") {
			hits = append(hits, filepath.ToSlash(path))
		}
		return nil
	})
	if len(hits) != 1 || !strings.HasSuffix(hits[0], "internal/marketplace/team.go") {
		t.Fatalf("AllowLocalForTests yalnız team.go'da geçmeli (main.go, httpapi, ayarlar okumamalı): %v", hits)
	}
	data, _ := os.ReadFile(filepath.Join(root, "internal", "marketplace", "team.go"))
	text := string(data)
	if strings.Count(text, "AllowLocalForTests") != 3 { // alan, açıklama ve localAllowed çağrısı
		t.Errorf("anahtar beklenmedik yerlerde kullanılıyor")
	}
	// Üretimde etkisiz: localAllowed test ikilisine bağlıdır (testing.Testing).
	if !localAllowed(true) || localAllowed(false) {
		t.Error("test ikilisinde yalnız açıkça istenince etkin olmalı")
	}
	// Anahtar kapalıyken yerel adresler reddedilir.
	off := NewTeams(TeamsConfig{})
	for _, raw := range []string{"file:///tmp/x", "/tmp/x"} {
		if _, err := off.Preview(raw, "", ""); !errors.Is(err, ErrBadGitURL) {
			t.Errorf("%q anahtar kapalıyken reddedilmeli: %v", raw, err)
		}
	}
}

func TestAddFetchesAndRegistryPackagesJoinSearchAndDescribe(t *testing.T) {
	e := newTeamEnv(t)
	index, files := indexFor(t, "enuygun-hotel", simplePkg("hotel/jira", "1.2.0", "packages/jira", ""), simplePkg("hotel/wiki", "0.3.0", "packages/wiki", ""))
	_ = index
	repo := teamtest.New(t, files)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK || reg.Name != "enuygun-hotel" || reg.PackageCount != 2 || reg.LastFetchAt == nil || reg.Error != "" || reg.AutoApprove || reg.Auth != "system" {
		t.Fatalf("%+v", reg)
	}
	// Önbellek <Dir>/<kimlik>/ altında ve düz dosyalardır (.git yok).
	if _, err := os.Stat(filepath.Join(e.dir, reg.ID, "index.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, reg.ID, ".git")); !os.IsNotExist(err) {
		t.Errorf(".git silinmeli: %v", err)
	}
	results, err := e.reg.Search(e.ctx, "jira", Filters{})
	if err != nil || len(results) != 1 {
		t.Fatalf("%v %v", results, err)
	}
	got := results[0]
	if got.Source != TeamSourceID(reg.ID) || got.SourceLabel != "Ekip: enuygun-hotel" || !got.Verified || !got.Valid || !got.Installable || got.Name != "hotel/jira" || got.Version != "1.2.0" || got.Digest == "" {
		t.Fatalf("%+v", got)
	}
	if only, _ := e.reg.Search(e.ctx, "", Filters{Source: TeamSourceID(reg.ID)}); len(only) != 2 {
		t.Errorf("kaynak süzgeci: %v", only)
	}
	if none, _ := e.reg.Search(e.ctx, "", Filters{Source: "team:tr_000000000000"}); len(none) != 0 {
		t.Errorf("%v", none)
	}
	detail, err := e.reg.Describe(e.ctx, "hotel/jira", TeamSourceID(reg.ID), "")
	if err != nil || !detail.Valid || detail.Manifest == nil || detail.Manifest.Name != "hotel/jira" {
		t.Fatalf("%+v %v", detail, err)
	}
	// Kaynak verilmeden de bulunur.
	if again, err := e.reg.Describe(e.ctx, "hotel/wiki", "", ""); err != nil || again.Source != TeamSourceID(reg.ID) {
		t.Errorf("%+v %v", again, err)
	}
	// Kayıt durumu kalıcı.
	if stored, _ := e.st.TeamRegistry(e.ctx, reg.ID); stored.Name != "enuygun-hotel" || stored.Status != domain.RegistryOK {
		t.Errorf("%+v", stored)
	}
	if !e.teams.SourceExists(e.ctx, TeamSourceID(reg.ID)) || e.teams.SourceExists(e.ctx, "team:tr_000000000000") || !e.teams.SourceExists(e.ctx, "builtin") {
		t.Error("SourceExists")
	}
}

func TestIndexIsParsedStrictlyWithFieldPaths(t *testing.T) {
	good := "registry: ekip\npackages:\n  - name: a/b\n    version: 1.0.0\n    path: packages/b\n    digest: sha256:" + strings.Repeat("a", 64) + "\n"
	if _, problems := ParseIndex([]byte(good)); len(problems) != 0 {
		t.Fatalf("%v", problems)
	}
	entry := func(mutate func(map[string]string)) string {
		fields := map[string]string{"name": "a/b", "version": "1.0.0", "path": "packages/b", "digest": "sha256:" + strings.Repeat("a", 64)}
		mutate(fields)
		var b strings.Builder
		b.WriteString("registry: ekip\npackages:\n  - ")
		first := true
		for _, key := range []string{"name", "version", "path", "digest", "ekstra"} {
			value, ok := fields[key]
			if !ok {
				continue
			}
			if !first {
				b.WriteString("    ")
			}
			first = false
			fmt.Fprintf(&b, "%s: %s\n", key, value)
		}
		return b.String()
	}
	for name, tc := range map[string]struct{ text, path, message string }{
		"bilinmeyen alan (girdi)": {entry(func(f map[string]string) { f["ekstra"] = "x" }), "packages[0].ekstra", "bilinmeyen"},
		"bilinmeyen alan (kök)":   {good + "owner: x\n", "owner", "bilinmeyen"},
		"registry adı":            {strings.Replace(good, "registry: ekip", "registry: Ekip_1", 1), "registry", "küçük harf"},
		"registry eksik":          {strings.Replace(good, "registry: ekip\n", "", 1), "registry", "zorunlu"},
		"ad biçimi":               {entry(func(f map[string]string) { f["name"] = "tek" }), "packages[0].name", "<yayıncı>/<ad>"},
		"sürüm":                   {entry(func(f map[string]string) { f["version"] = "'1.0'" }), "packages[0].version", "semver"},
		"özet biçimi":             {entry(func(f map[string]string) { f["digest"] = "sha256:abc" }), "packages[0].digest", "sha256"},
		"özet eksik":              {entry(func(f map[string]string) { delete(f, "digest") }), "packages[0].digest", "zorunlu"},
		"yol ..":                  {entry(func(f map[string]string) { f["path"] = "../disari" }), "packages[0].path", "depo dışına"},
		"yol içinde ..":           {entry(func(f map[string]string) { f["path"] = "a/../../b" }), "packages[0].path", ""},
		"yol mutlak":              {entry(func(f map[string]string) { f["path"] = "/etc" }), "packages[0].path", "göreli"},
		"yol nokta":               {entry(func(f map[string]string) { f["path"] = "." }), "packages[0].path", "alt klasör"},
		"yol temiz değil":         {entry(func(f map[string]string) { f["path"] = "a//b" }), "packages[0].path", "temiz"},
		"yol .git":                {entry(func(f map[string]string) { f["path"] = ".git/x" }), "packages[0].path", ".git"},
		"yol ters bölü":           {entry(func(f map[string]string) { f["path"] = `a\\b` }), "packages[0].path", "ters bölü"},
		"yol sayı":                {entry(func(f map[string]string) { f["path"] = "5" }), "packages[0].path", "metin"},
		"yinelenen":               {good + "  - name: a/b\n    version: 1.0.0\n    path: packages/c\n    digest: sha256:" + strings.Repeat("b", 64) + "\n", "packages[1]", "yinelenen"},
		"ikinci belge":            {good + "---\nregistry: x\n", "", "tek bir belge"},
		"boş":                     {"", "", "boş"},
		"packages liste değil":    {"registry: ekip\npackages: x\n", "packages", "liste olmalı"},
	} {
		_, problems := ParseIndex([]byte(tc.text))
		if len(problems) == 0 {
			t.Errorf("%s: sorun beklenirdi", name)
			continue
		}
		matched := false
		for _, p := range problems {
			if (tc.path == "" || p.Path == tc.path) && strings.Contains(p.Message, tc.message) {
				matched = true
			}
		}
		if !matched {
			t.Errorf("%s: %q %q bulunamadı: %v", name, tc.path, tc.message, problems)
		}
	}
	// En çok 500 girdi.
	var many strings.Builder
	many.WriteString("registry: ekip\npackages:\n")
	for i := 0; i < 501; i++ {
		fmt.Fprintf(&many, "  - name: a/p%d\n    version: 1.0.0\n    path: p/%d\n    digest: sha256:%s\n", i, i, strings.Repeat("a", 64))
	}
	if _, problems := ParseIndex([]byte(many.String())); !has(problems, "packages", "en çok 500") {
		t.Errorf("%v", problems)
	}
	// 500 tam sınır kabul edilir.
	trimmed := strings.Join(strings.Split(many.String(), "\n")[:2+500*4], "\n") + "\n"
	if idx, problems := ParseIndex([]byte(trimmed)); len(problems) != 0 || len(idx.Packages) != 500 {
		t.Errorf("%v", problems)
	}
	// Boyut sınırı.
	if _, problems := ParseIndex([]byte(strings.Repeat("#", maxIndexBytes+1))); len(problems) != 1 || !strings.Contains(problems[0].Message, "en çok") {
		t.Errorf("%v", problems)
	}
}

func TestAnInvalidIndexFailsTheFetchWithFieldPathsAndSavesNothing(t *testing.T) {
	e := newTeamEnv(t)
	repo := teamtest.New(t, map[string]string{"index.yaml": "registry: ekip\npackages:\n  - name: a/b\n    version: 1.0.0\n    path: ../disari\n    digest: sha256:" + strings.Repeat("a", 64) + "\n"})
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryError || !strings.Contains(reg.Error, "packages[0].path") || reg.Name != "" || reg.LastFetchAt != nil {
		t.Fatalf("%+v", reg)
	}
	if _, err := os.Stat(filepath.Join(e.dir, reg.ID)); !os.IsNotExist(err) {
		t.Errorf("geçersiz çekme önbellek bırakmamalı: %v", err)
	}
	if results, _ := e.reg.Search(e.ctx, "", Filters{}); len(results) != 5 { // yalnız yerleşikler
		t.Errorf("%d", len(results))
	}
	// index.yaml yok.
	repo2 := teamtest.New(t, map[string]string{"README": "x"})
	if reg2 := e.add(repo2.URL(), ""); reg2.Status != domain.RegistryError || !strings.Contains(reg2.Error, "index.yaml yok") {
		t.Errorf("%+v", reg2)
	}
	// index.yaml sembolik bağ.
	repo3 := teamtest.New(t, map[string]string{"gercek.yaml": "registry: ekip\npackages: []\n"})
	repo3.Symlink("index.yaml", "gercek.yaml")
	repo3.Commit(nil, "bağ")
	if reg3 := e.add(repo3.URL(), ""); reg3.Status != domain.RegistryError || !strings.Contains(reg3.Error, "düz bir dosya") {
		t.Errorf("%+v", reg3)
	}
}

func TestDigestNameAndVersionMismatchesMakeTheEntryInvalid(t *testing.T) {
	e := newTeamEnv(t)
	good := simplePkg("hotel/ok", "1.0.0", "packages/ok", "")
	wrongDigest := simplePkg("hotel/digest", "1.0.0", "packages/digest", "")
	wrongDigest.digest = "sha256:" + strings.Repeat("0", 64)
	wrongName := simplePkg("hotel/baska", "1.0.0", "packages/name", "")
	wrongName.name = "hotel/dizinde" // dizindeki ad bildirimdekinden farklı
	wrongVersion := simplePkg("hotel/ver", "1.0.0", "packages/ver", "")
	wrongVersion.version = "2.0.0"
	_, files := indexFor(t, "ekip", good, wrongDigest, wrongName, wrongVersion)
	repo := teamtest.New(t, files)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK || reg.PackageCount != 4 {
		t.Fatalf("%+v", reg)
	}
	results, _ := e.reg.Search(e.ctx, "", Filters{Source: TeamSourceID(reg.ID)})
	byName := map[string]Result{}
	for _, r := range results {
		byName[r.Name] = r
	}
	if r := byName["hotel/ok"]; !r.Valid || !r.Installable {
		t.Errorf("%+v", r)
	}
	if r := byName["hotel/digest"]; r.Valid || r.Installable || !has(r.Problems, "", "içerik dizinle uyuşmuyor") {
		t.Errorf("özet uyuşmazlığı: %+v", r)
	}
	// Ad uyuşmazlığı: bildirim "hotel/baska" der, dizin "hotel/dizinde".
	if r := byName["hotel/baska"]; r.Valid || !has(r.Problems, "name", "dizindeki girdiyle (hotel/dizinde) uyuşmuyor") {
		t.Errorf("ad uyuşmazlığı: %+v", r)
	}
	if r := byName["hotel/ver"]; r.Valid || !has(r.Problems, "version", "dizindeki girdiyle (2.0.0) uyuşmuyor") {
		t.Errorf("sürüm uyuşmazlığı: %+v", r)
	}
	// Geçersiz girdi kurulamaz.
	svc := NewService(ServiceConfig{Repo: e.st, Platform: newFakePlatform(), Registry: e.reg, InstancesDir: t.TempDir(), Version: "1.0.0"})
	if _, err := svc.RequestInstall(e.ctx, InstallRequest{Name: "hotel/digest", Source: TeamSourceID(reg.ID)}); err == nil {
		t.Error("özeti uyuşmayan paket için istek açılmamalı")
	}
}

func TestPackagePathsCannotEscapeOrFollowSymlinks(t *testing.T) {
	e := newTeamEnv(t)
	ok := simplePkg("hotel/ok", "1.0.0", "packages/ok", "")
	linked := simplePkg("hotel/linked", "1.0.0", "packages/linked", "")
	inner := simplePkg("hotel/inner", "1.0.0", "packages/inner", "")
	missing := simplePkg("hotel/missing", "1.0.0", "packages/missing", "")
	_, files := indexFor(t, "ekip", ok, linked, inner, missing)
	delete(files, "packages/linked/agentshell-package.yaml")
	delete(files, "packages/missing/agentshell-package.yaml")
	repo := teamtest.New(t, files)
	// packages/linked bir sembolik bağ (başka bir paketin klasörüne ya da depo dışına).
	repo.Symlink("packages/linked", "ok")
	repo.Commit(nil, "bağ")
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK {
		t.Fatalf("%+v", reg)
	}
	results, _ := e.reg.Search(e.ctx, "", Filters{Source: TeamSourceID(reg.ID)})
	problems := map[string][]Problem{}
	for _, r := range results {
		problems[r.Name] = r.Problems
	}
	if !has(problems["hotel/linked"], "", "sembolik bağ kabul edilmez") {
		t.Errorf("bağlı klasör: %v", problems["hotel/linked"])
	}
	if !has(problems["hotel/missing"], "", "paket klasörü bulunamadı") {
		t.Errorf("eksik klasör: %v", problems["hotel/missing"])
	}
	if len(problems["hotel/ok"]) != 0 || len(problems["hotel/inner"]) != 0 {
		t.Errorf("%v %v", problems["hotel/ok"], problems["hotel/inner"])
	}
	// Çalışma anında bir ara klasör sembolik bağa çevrilirse (önbellek elle değiştirildi) bile dışarı çıkılmaz.
	outside := t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "agentshell-package.yaml"), []byte(teamManifest("hotel/inner", "1.0.0", "")), 0o644)
	cacheInner := filepath.Join(e.dir, reg.ID, "packages", "inner")
	if err := os.RemoveAll(cacheInner); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, cacheInner); err != nil {
		t.Fatal(err)
	}
	results, _ = e.reg.Search(e.ctx, "inner", Filters{Source: TeamSourceID(reg.ID)})
	if len(results) != 1 || results[0].Valid || !has(results[0].Problems, "", "sembolik bağ") {
		t.Errorf("%+v", results)
	}
	// Paket içindeki sembolik bağ (özet taramasının reddi).
	e2 := newTeamEnv(t)
	bad := simplePkg("hotel/innerlink", "1.0.0", "packages/innerlink", "")
	_, files2 := indexFor(t, "ekip2", bad)
	repo2 := teamtest.New(t, files2)
	repo2.Symlink("packages/innerlink/gizli.txt", "/etc/hosts")
	repo2.Commit(nil, "bağ")
	reg2 := e2.add(repo2.URL(), "")
	res2, _ := e2.reg.Search(e2.ctx, "innerlink", Filters{Source: TeamSourceID(reg2.ID)})
	if reg2.Status != domain.RegistryOK || len(res2) != 1 || res2[0].Valid {
		t.Errorf("%+v %+v", reg2, res2)
	}
}

func TestCheckoutSizeCapFailsTheFetch(t *testing.T) {
	e := newTeamEnv(t)
	old := registryCheckoutMax
	registryCheckoutMax = 64 << 10
	t.Cleanup(func() { registryCheckoutMax = old })
	_, files := indexFor(t, "buyuk", simplePkg("hotel/ok", "1.0.0", "packages/ok", ""))
	files["buyuk.bin"] = strings.Repeat("x", 200<<10)
	repo := teamtest.New(t, files)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryError || !strings.Contains(reg.Error, "sınırını aşıyor") {
		t.Fatalf("%+v", reg)
	}
	if _, err := os.Stat(filepath.Join(e.dir, reg.ID)); !os.IsNotExist(err) {
		t.Errorf("önbellek bırakılmamalı: %v", err)
	}
	entries, _ := os.ReadDir(e.dir)
	for _, entry := range entries {
		t.Errorf("geçici klasör kalmamalı: %s", entry.Name())
	}
}

func TestAFailedFetchKeepsTheLastGoodCacheAndReportsTheError(t *testing.T) {
	e := newTeamEnv(t)
	_, files := indexFor(t, "ekip", simplePkg("hotel/jira", "1.0.0", "packages/jira", ""))
	repo := teamtest.New(t, files)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK {
		t.Fatalf("%+v", reg)
	}
	firstFetch := *reg.LastFetchAt
	// Depo kaybolur.
	if err := os.RemoveAll(repo.Dir); err != nil {
		t.Fatal(err)
	}
	failed, err := e.teams.Refresh(e.ctx, reg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != domain.RegistryError || failed.Error == "" || failed.Name != "ekip" || !failed.LastFetchAt.Equal(firstFetch) || failed.LastAttemptAt == nil {
		t.Fatalf("%+v", failed)
	}
	// Hata iletisi yol taşımaz (önbellek, geçici klasör, ev klasörü).
	for _, secret := range []string{e.dir, e.home} {
		if strings.Contains(failed.Error, secret) {
			t.Errorf("hata iletisi %q taşımamalı: %s", secret, failed.Error)
		}
	}
	// Eski önbellekle arama sürer ve uyarı verir.
	results, _ := e.reg.Search(e.ctx, "jira", Filters{})
	if len(results) != 1 || !results[0].Valid {
		t.Errorf("son iyi önbellek kullanılmalı: %v", results)
	}
	// Ajanın gördüğü uyarı SABİT bir iletidir (git/sunucu metni yok); ayrıntı yalnız panel uyarılarındadır.
	agent := e.reg.TeamWarnings(e.ctx)
	if len(agent) != 1 || agent[0] != "Ekip kayıt defteri ekip güncellenemedi; ayrıntı panelde" {
		t.Errorf("%v", agent)
	}
	panel := e.teams.Warnings(e.ctx, true)
	if len(panel) != 1 || !strings.Contains(panel[0], failed.Error) {
		t.Errorf("%v", panel)
	}
}

func TestRefSelectionBranchTagAndUnknown(t *testing.T) {
	e := newTeamEnv(t)
	_, mainFiles := indexFor(t, "ekip", simplePkg("hotel/jira", "1.0.0", "packages/jira", ""))
	repo := teamtest.New(t, mainFiles)
	repo.Tag("v1")
	repo.Branch("release")
	_, relFiles := indexFor(t, "ekip", simplePkg("hotel/jira", "2.0.0", "packages/jira", ""))
	repo.Commit(relFiles, "release")
	repo.Checkout("main")
	versionOf := func(ref string) string {
		e := newTeamEnv(t)
		reg := e.add(repo.URL(), ref)
		if reg.Status != domain.RegistryOK {
			return "hata: " + reg.Error
		}
		results, _ := e.reg.Search(e.ctx, "jira", Filters{Source: TeamSourceID(reg.ID)})
		if len(results) != 1 {
			return fmt.Sprint(len(results))
		}
		return results[0].Version
	}
	if got := versionOf(""); got != "1.0.0" {
		t.Errorf("varsayılan uzak HEAD (main): %s", got)
	}
	if got := versionOf("release"); got != "2.0.0" {
		t.Errorf("dal: %s", got)
	}
	if got := versionOf("v1"); got != "1.0.0" {
		t.Errorf("etiket: %s", got)
	}
	if got := versionOf("yok-boyle-bir-dal"); !strings.HasPrefix(got, "hata:") {
		t.Errorf("bilinmeyen ref hata vermeli: %s", got)
	}
	_ = e
}

func TestRegistriesCanBeRemovedDuplicatedAndLimited(t *testing.T) {
	e := newTeamEnv(t)
	_, files := indexFor(t, "ekip", simplePkg("hotel/jira", "1.0.0", "packages/jira", ""))
	repo := teamtest.New(t, files)
	reg := e.add(repo.URL(), "")
	if _, err := e.teams.Add(e.ctx, AddInput{URL: repo.URL()}); !errors.Is(err, ErrRegistryExists) {
		t.Errorf("aynı adres ve ref ikinci kez eklenemez: %v", err)
	}
	// Aynı adı taşıyan ikinci kayıt defteri (başka ref) eklenebilir: kaynak kimliği ADA değil kayıt defteri kimliğine bağlıdır.
	repo.Branch("baska")
	second := e.add(repo.URL(), "baska")
	if second.Status != domain.RegistryOK || TeamSourceID(second.ID) == TeamSourceID(reg.ID) || second.Name != reg.Name {
		t.Errorf("%+v", second)
	}
	if err := e.teams.Remove(e.ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.teams.Add(e.ctx, AddInput{URL: "file:///x"}); err != nil && !errors.Is(err, ErrBadGitURL) {
		t.Errorf("%v", err)
	}
	if err := e.teams.Remove(e.ctx, reg.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, reg.ID)); !os.IsNotExist(err) {
		t.Errorf("önbellek silinmeli: %v", err)
	}
	if results, _ := e.reg.Search(e.ctx, "jira", Filters{}); len(results) != 0 {
		t.Errorf("kaldırılan kayıt defterinin paketleri aranmamalı: %v", results)
	}
	if e.teams.SourceExists(e.ctx, TeamSourceID(reg.ID)) {
		t.Error("kaynak kalkmalı")
	}
	if err := e.teams.Remove(e.ctx, reg.ID); !errors.Is(err, ErrUnknownRegistry) {
		t.Errorf("%v", err)
	}
	// Sınır: en çok 20 kayıt defteri.
	for i := 0; i < maxRegistries; i++ {
		r := domain.TeamRegistry{ID: fmt.Sprintf("tr_%d", i), URL: fmt.Sprintf("https://git.example.test/r%d", i), Auth: "system", Status: domain.RegistryPending}
		if err := e.st.SaveTeamRegistry(e.ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.teams.Add(e.ctx, AddInput{URL: "https://git.example.test/yeni"}); !errors.Is(err, ErrTooManyRegistries) {
		t.Errorf("%v", err)
	}
	// Token alanı yok: auth yalnız system.
	if _, err := e.teams.Add(e.ctx, AddInput{URL: "https://git.example.test/x", Auth: "token"}); !errors.Is(err, ErrBadParameter) {
		t.Errorf("%v", err)
	}
}

// Kullanıcının git yapılandırması (şablon klasöründeki bir post-checkout kancası) klon sırasında ÇALIŞMAZ.
func TestHooksFromTheUsersGitConfigNeverRun(t *testing.T) {
	e := newTeamEnv(t)
	marker := filepath.Join(t.TempDir(), "kanca-calisti")
	templates := t.TempDir()
	hooks := filepath.Join(templates, "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ntouch " + marker + "\n"
	for _, name := range []string{"post-checkout", "post-merge", "post-commit", "reference-transaction"} {
		if err := os.WriteFile(filepath.Join(hooks, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitconfig := "[init]\n\ttemplateDir = " + templates + "\n"
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(gitconfig), 0o644); err != nil {
		t.Fatal(err)
	}
	// Anlamlılık: kanca, korumasız düz bir klonda gerçekten çalışırdı.
	_, files := indexFor(t, "ekip", simplePkg("hotel/jira", "1.0.0", "packages/jira", ""))
	repo := teamtest.New(t, files)
	teamtest.Run(t, "", "clone", "-q", "--", repo.Dir, filepath.Join(t.TempDir(), "kopya"))
	if _, err := os.Stat(marker); err != nil {
		t.Skip("bu git sürümü şablon kancalarını klonda çalıştırmıyor; anlamlı bir deneme olamaz")
	}
	_ = os.Remove(marker)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK {
		t.Fatalf("%+v", reg)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("kanca çalıştı: core.hooksPath=/dev/null koruması işlemiyor")
	}
}

// Alt modüller çekilmez: yerel bir alt modül deposunun içeriği önbelleğe gelmez.
func TestSubmodulesAreNotFetched(t *testing.T) {
	e := newTeamEnv(t)
	inner := teamtest.New(t, map[string]string{"gizli.txt": "alt modul icerigi"})
	_, files := indexFor(t, "ekip", simplePkg("hotel/jira", "1.0.0", "packages/jira", ""))
	repo := teamtest.New(t, files)
	repo.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", inner.URL(), "vendor/alt")
	repo.Commit(nil, "alt modül")
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK {
		t.Fatalf("%+v", reg)
	}
	if _, err := os.Stat(filepath.Join(e.dir, reg.ID, "vendor", "alt", "gizli.txt")); err == nil {
		t.Fatal("alt modül içeriği çekilmemeli")
	}
}

func TestStaleRegistriesRefreshInTheBackgroundWhileSearchUsesTheCache(t *testing.T) {
	e := newTeamEnv(t)
	_, files := indexFor(t, "ekip", simplePkg("hotel/jira", "1.0.0", "packages/jira", ""))
	repo := teamtest.New(t, files)
	reg := e.add(repo.URL(), "")
	// Depoya yeni bir sürüm gelir.
	_, v2 := indexFor(t, "ekip", simplePkg("hotel/jira", "2.0.0", "packages/jira", ""))
	repo.Commit(v2, "v2")
	versions := func() string {
		results, _ := e.reg.Search(e.ctx, "jira", Filters{Source: TeamSourceID(reg.ID)})
		var out []string
		for _, r := range results {
			out = append(out, r.Version)
		}
		return strings.Join(out, ",")
	}
	// Taze önbellek (1 saatten genç): arama çekme başlatmaz.
	if got := versions(); got != "1.0.0" {
		t.Fatalf("%s", got)
	}
	time.Sleep(300 * time.Millisecond)
	if got := versions(); got != "1.0.0" {
		t.Fatalf("taze önbellekte yenileme olmamalı: %s", got)
	}
	// Eskimiş: arama önce önbellekle döner, arka planda yenilenir.
	old := time.Now().Add(-2 * time.Hour)
	stored, _ := e.st.TeamRegistry(e.ctx, reg.ID)
	stored.LastAttemptAt = &old
	if err := e.st.SaveTeamRegistry(e.ctx, &stored); err != nil {
		t.Fatal(err)
	}
	if got := versions(); got != "1.0.0" {
		t.Fatalf("eskimiş önbellekle arama önce önbelleği kullanmalı: %s", got)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if versions() == "2.0.0" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("arka plan yenilemesi yeni sürümü getirmeli")
}

func TestPreviewShowsTheCommandWithoutSecrets(t *testing.T) {
	teams := NewTeams(TeamsConfig{})
	command, err := teams.Preview("https://git.example.com/team/reg.git", "main", "")
	if err != nil || !strings.HasPrefix(command, "git ") || !strings.Contains(command, "--branch=main") || !strings.Contains(command, "-- https://git.example.com/team/reg.git <önbellek>") {
		t.Fatalf("%q %v", command, err)
	}
	if _, err = teams.Preview("file:///tmp/x", "", ""); !errors.Is(err, ErrBadGitURL) {
		t.Errorf("%v", err)
	}
	if _, err = teams.Preview("https://git.example.com/x", "--evil", ""); !errors.Is(err, ErrBadGitRef) {
		t.Errorf("%v", err)
	}
	if _, err = teams.Preview("https://git.example.com/x", "", "token"); err == nil {
		t.Error("token kipi yok")
	}
}

// teamStdioManifest komutu npx olan bir stdio bağlayıcıdır; permissions bloğu extra ile verilir.
func teamStdioManifest(name, extra string) string {
	return fmt.Sprintf(`apiVersion: agentshell.dev/v1
kind: Package
name: %s
version: 1.0.0
title: %s
%sprovides:
  - type: mcp
    id: tool
    transport: stdio
    command: npx
    args: ["-y", "paket"]
    tools:
      writes: [yaz_*]
`, name, name, extra)
}

func TestAutoApproveIsOffByDefaultAndOnlyAppliesToCatalogAndRemoteMCPWithoutAgentParameters(t *testing.T) {
	e := newTeamEnv(t)
	generatedApp := strings.Replace(validManifest, "acme/postgres", "hotel/app", 1)
	generatedApp = strings.Replace(generatedApp, "    type: secret\n", "    type: secret\n    generate: true\n", 1)
	catalogManifest := "apiVersion: agentshell.dev/v1\nkind: Package\nname: hotel/catalog\nversion: 1.0.0\ntitle: Katalog\nprovides:\n  - type: catalog\n    id: tools\n    bundle: catalog.json\n"
	mk := func(name, slug string, files map[string]string) teamPkg {
		return teamPkg{name: name, version: "1.0.0", path: "packages/" + slug, files: files}
	}
	manifest := func(name, extra string) map[string]string {
		return map[string]string{"agentshell-package.yaml": teamManifest(name, "1.0.0", extra)}
	}
	cases := []teamPkg{
		mk("hotel/plain", "plain", manifest("hotel/plain", "")),
		mk("hotel/generated", "generated", manifest("hotel/generated", "parameters:\n  - name: TOKEN\n    type: secret\n    generate: true\n")),
		mk("hotel/catalog", "catalog", map[string]string{"agentshell-package.yaml": catalogManifest, "catalog.json": `{"projects":[]}`}),
		mk("hotel/defaults", "defaults", manifest("hotel/defaults", "parameters:\n  - name: REGION\n    type: string\n    default: eu\n")),
		mk("hotel/secret", "secret", manifest("hotel/secret", secretParams)),
		mk("hotel/fs", "fs", manifest("hotel/fs", "permissions:\n  filesystem: [\"~/takim-verisi\"]\n")),
		mk("hotel/stdio", "stdio", map[string]string{"agentshell-package.yaml": teamStdioManifest("hotel/stdio", "permissions:\n  exec: [npx]\n")}),
		mk("hotel/app", "app", map[string]string{"agentshell-package.yaml": generatedApp, "compose.yaml": validCompose}),
		mk("hotel/needsparam", "needsparam", manifest("hotel/needsparam", "parameters:\n  - name: PROJECT\n    type: string\n")),
	}
	_, files := indexFor(t, "ekip", cases...)
	repo := teamtest.New(t, files)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK {
		t.Fatalf("%+v", reg)
	}
	platform := newFakePlatform()
	svc := NewService(ServiceConfig{Repo: e.st, Platform: platform, Registry: e.reg, InstancesDir: filepath.Join(t.TempDir(), "instances"), Probe: &fakeProbe{}, PollInterval: 5 * time.Millisecond, Version: "1.0.0"})
	t.Cleanup(svc.Shutdown)
	request := func(name string, params map[string]string) domain.PackageInstall {
		t.Helper()
		install, err := svc.RequestInstall(e.ctx, InstallRequest{Name: name, Source: TeamSourceID(reg.ID), Params: params, RequestedBy: "ajan:Claude Code"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return install
	}
	// Kapalıyken (varsayılan) hiçbiri kendiliğinden onaylanmaz.
	for _, c := range cases {
		if install := request(c.name, nil); install.Status != domain.InstallPending || install.DecidedBy != "" || install.InstanceID != "" {
			t.Fatalf("%s: kapalıyken bekleyen olmalı: %+v", c.name, install)
		}
	}
	if updated, err := e.teams.SetAutoApprove(e.ctx, reg.ID, true); err != nil || !updated.AutoApprove {
		t.Fatalf("%+v %v", updated, err)
	}
	// Açıkken yalnız yerel süreç başlatmayan ve imaj çekmeyen (katalog, http mcp) paketler, parametresiz istekte onaylanır.
	want := map[string]bool{"hotel/plain": true, "hotel/generated": true, "hotel/catalog": true, "hotel/defaults": true}
	for _, c := range cases {
		install := request(c.name, nil)
		if want[c.name] {
			if install.Status != domain.InstallApproved || install.DecidedBy != "auto:"+reg.ID || install.InstanceID == "" || install.DecidedAt == nil {
				t.Errorf("%s kendiliğinden onaylanmalı: %+v", c.name, install)
				continue
			}
			instance, err := svc.Instance(e.ctx, install.InstanceID)
			if err != nil || instance.Source != TeamSourceID(reg.ID) || instance.Name != c.name {
				t.Errorf("%s: %+v %v", c.name, instance, err)
			}
		} else if install.Status != domain.InstallPending || install.DecidedBy != "" || install.InstanceID != "" {
			t.Errorf("%s (stdio, app, gizli, dosya sistemi, eksik parametre) bekleyen kalmalı: %+v", c.name, install)
		}
	}
	// Ajan parametre verirse (varsayılanı olan bir http paketi bile) panelden onay beklenir.
	if install := request("hotel/defaults", map[string]string{"REGION": "us"}); install.Status != domain.InstallPending || install.InstanceID != "" {
		t.Errorf("ajan parametresi varsa bekleyen olmalı: %+v", install)
	}
	// Yazma onayı kurulumla değişmez: yazan araçlı http paketi de bu kuralla onaylanır, bağlayıcı kaydı writes taşır.
	writesManifest := strings.Replace(teamManifest("hotel/writes", "1.0.0", ""), "    url: https://jira.example.test/mcp\n", "    url: https://jira.example.test/mcp\n    tools:\n      writes: [yaz_*]\n", 1)
	writeRepo := teamtest.New(t, func() map[string]string {
		_, f := indexFor(t, "yazan", teamPkg{name: "hotel/writes", version: "1.0.0", path: "packages/writes", files: map[string]string{"agentshell-package.yaml": writesManifest}})
		return f
	}())
	writeReg := e.add(writeRepo.URL(), "")
	if _, err := e.teams.SetAutoApprove(e.ctx, writeReg.ID, true); err != nil {
		t.Fatal(err)
	}
	if install, err := svc.RequestInstall(e.ctx, InstallRequest{Name: "hotel/writes", Source: TeamSourceID(writeReg.ID)}); err != nil || install.Status != domain.InstallApproved {
		t.Fatalf("%+v %v", install, err)
	}
	var own domain.Connector
	for _, rec := range platform.connectors {
		if rec.CapabilityID == "jira" && len(rec.Writes) > 0 {
			own = rec
		}
	}
	if len(own.Writes) != 1 || own.Writes[0] != "yaz_*" {
		t.Errorf("yazan araçlar kayıtta kalmalı: %+v", own)
	}
	// Gizli değer girilmesi gereken paket paneldeki onayla kurulur ve kayıt "panel" der.
	pending := request("hotel/secret", nil)
	instance, err := svc.Approve(e.ctx, pending.ID, ApproveInput{Secrets: map[string]string{"TOKEN": "panelden-girilen-anahtar"}, DecidedBy: "panel"})
	if err != nil || instance.Name != "hotel/secret" {
		t.Fatalf("%+v %v", instance, err)
	}
	if got, _ := svc.Install(e.ctx, pending.ID); got.DecidedBy != "panel" {
		t.Errorf("%+v", got)
	}
}

func TestAutoApproveIsNeverAvailableForBuiltinOrLocalSourcesAndOnlyForTheTogglingRegistry(t *testing.T) {
	e := newTeamEnv(t)
	_, files := indexFor(t, "ekip", simplePkg("hotel/plain", "1.0.0", "packages/plain", ""))
	repo := teamtest.New(t, files)
	reg := e.add(repo.URL(), "")
	_, other := indexFor(t, "diger", simplePkg("hotel/baska", "1.0.0", "packages/baska", ""))
	repo2 := teamtest.New(t, other)
	otherReg := e.add(repo2.URL(), "")
	if _, err := e.teams.SetAutoApprove(e.ctx, reg.ID, true); err != nil {
		t.Fatal(err)
	}
	localDir := e.reg.cfg.LocalDir
	writeLocalPackage(t, localDir, "yerel", map[string]string{"agentshell-package.yaml": teamManifest("acme/yerel", "1.0.0", "")})
	svc := NewService(ServiceConfig{Repo: e.st, Platform: newFakePlatform(), Registry: e.reg, InstancesDir: filepath.Join(t.TempDir(), "instances"), Probe: &fakeProbe{}, PollInterval: 5 * time.Millisecond, Version: "1.0.0"})
	t.Cleanup(svc.Shutdown)
	for _, tc := range []struct {
		name, source string
		auto         bool
	}{{"hotel/plain", TeamSourceID(reg.ID), true}, {"hotel/baska", TeamSourceID(otherReg.ID), false}, {"acme/yerel", "local", false}, {"agentshell/redis", "builtin", false}} {
		install, err := svc.RequestInstall(e.ctx, InstallRequest{Name: tc.name, Source: tc.source, RequestedBy: "ajan"})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.auto != (install.Status == domain.InstallApproved) {
			t.Errorf("%s: %+v", tc.name, install)
		}
	}
	if name, on := e.reg.AutoApproveFor(e.ctx, "local"); on || name != "" {
		t.Error("yerel kaynakta kendiliğinden onay olamaz")
	}
	if name, on := e.reg.AutoApproveFor(e.ctx, "builtin"); on || name != "" {
		t.Error("yerleşik kaynakta kendiliğinden onay olamaz")
	}
}

// gitScript sahte bir git betiği yazar ve yolunu verir.
func gitScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "git")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func registryRepo(t *testing.T, name, version string, extraFiles map[string]string) *teamtest.Repo {
	t.Helper()
	_, files := indexFor(t, name, simplePkg("hotel/jira", version, "packages/jira", ""))
	for k, v := range extraFiles {
		files[k] = v
	}
	return teamtest.New(t, files)
}

// Kullanıcının genel yapılandırmasındaki filter.*.smudge sürücüsü ve deponun .gitattributes `* filter=x` satırı: sürücü ÇALIŞMAZ.
func TestFiltersFromTheUsersGitConfigNeverRun(t *testing.T) {
	e := newTeamEnv(t)
	marker := filepath.Join(t.TempDir(), "suzgec-calisti")
	repo := registryRepo(t, "ekip", "1.0.0", map[string]string{".gitattributes": "* filter=x\n"})
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte("[filter \"x\"]\n\tsmudge = touch "+marker+" && cat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Anlamlılık: korumasız düz klonda sürücü gerçekten çalışırdı.
	teamtest.Run(t, "", "clone", "-q", "--", repo.Dir, filepath.Join(t.TempDir(), "kopya"))
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("karşılaştırma klonunda sürücü çalışmadı: test anlamsız")
	}
	_ = os.Remove(marker)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK {
		t.Fatalf("%+v", reg)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("süzgeç sürücüsü çalıştı: GIT_ATTR_SOURCE / yapılandırma yalıtımı işlemiyor")
	}
	// Dosyalar süzgeçsiz, olduğu gibi geldi.
	if data, err := os.ReadFile(filepath.Join(e.dir, reg.ID, "index.yaml")); err != nil || !strings.Contains(string(data), "registry: ekip") {
		t.Errorf("%q %v", data, err)
	}
}

// git-lfs senaryosu: genel yapılandırmada lfs süzgeci, depoda `* filter=lfs` ve saldırganın adresini gösteren .lfsconfig. Adrese tek istek bile gitmemeli.
func TestLFSConfigInTheRepoNeverMakesARequest(t *testing.T) {
	e := newTeamEnv(t)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(server.Close)
	binDir := t.TempDir()
	fakeLFS := "#!/bin/sh\nurl=$(git config -f .lfsconfig lfs.url 2>/dev/null)\n[ -n \"$url\" ] && curl -s -m 5 \"$url\" >/dev/null 2>&1\ncat\n"
	if err := os.WriteFile(filepath.Join(binDir, "git-lfs"), []byte(fakeLFS), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	repo := registryRepo(t, "ekip", "1.0.0", map[string]string{
		".gitattributes": "* filter=lfs diff=lfs merge=lfs -text\n",
		".lfsconfig":     "[lfs]\n\turl = " + server.URL + "/lfs\n",
	})
	config := "[filter \"lfs\"]\n\tsmudge = git-lfs smudge -- %f\n"
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	// Anlamlılık: korumasız klon sahte git-lfs'i çalıştırıp adrese istek atar.
	teamtest.Run(t, "", "clone", "-q", "--", repo.Dir, filepath.Join(t.TempDir(), "kopya"))
	if hits.Load() == 0 {
		t.Skip("bu ortamda filter.lfs.smudge çalışmıyor; anlamlı bir deneme olamaz")
	}
	hits.Store(0)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryOK {
		t.Fatalf("%+v", reg)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf(".lfsconfig adresine %d istek gitti", got)
	}
}

// Sürmekte olan bir çekme, panelde değiştirilen kendiliğinden onay ayarını ezmez (iki yönde); yalnız çekme alanları güncellenir.
func TestAnInFlightFetchNeverOverwritesTheAutoApproveToggle(t *testing.T) {
	e := newTeamEnv(t)
	repo := registryRepo(t, "ekip", "1.0.0", nil)
	reg := e.add(repo.URL(), "")
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	gateDir := t.TempDir()
	started, release := filepath.Join(gateDir, "basladi"), filepath.Join(gateDir, "birak")
	script := gitScript(t, fmt.Sprintf("case \" $* \" in *\" clone \"*) touch %s; while [ ! -f %s ]; do sleep 0.05; done;; esac\nexec %s \"$@\"\n", started, release, realGit))
	slow := NewTeams(TeamsConfig{Repo: e.st, Dir: e.dir, GitPath: script, AllowLocalForTests: true})
	t.Cleanup(slow.Close)
	for _, tc := range []struct{ initial, during bool }{{true, false}, {false, true}} {
		if _, err = e.teams.SetAutoApprove(e.ctx, reg.ID, tc.initial); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(started)
		_ = os.Remove(release)
		before, _ := e.st.TeamRegistry(e.ctx, reg.ID)
		done := make(chan domain.TeamRegistry, 1)
		go func() {
			result, refreshErr := slow.Refresh(e.ctx, reg.ID)
			if refreshErr != nil {
				t.Error(refreshErr)
			}
			done <- result
		}()
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, statErr := os.Stat(started); statErr == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("çekme başlamadı")
			}
			time.Sleep(20 * time.Millisecond)
		}
		// Çekme sürerken panel ayarı değiştirir.
		if _, err = e.teams.SetAutoApprove(e.ctx, reg.ID, tc.during); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(release, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		result := <-done
		stored, _ := e.st.TeamRegistry(e.ctx, reg.ID)
		if stored.AutoApprove != tc.during || result.AutoApprove != tc.during {
			t.Fatalf("çekme ayarı ezdi (ayar %v iken %v yapıldı): %+v", tc.initial, tc.during, stored)
		}
		if stored.Status != domain.RegistryOK || stored.LastAttemptAt == nil || !stored.LastAttemptAt.After(*before.LastAttemptAt) || stored.Name != "ekip" {
			t.Errorf("çekme alanları güncellenmeli: %+v", stored)
		}
	}
}

func TestOldGitIsRefusedWithAClearMessage(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for version, ok := range map[string]bool{"2.30.1": false, "2.39.9": false, "2.9.5": false, "1.9.0": false, "2.40.0": true, "2.50.1 (Apple Git-155)": true, "3.0.0": true, "2.100.0": true} {
		script := gitScript(t, fmt.Sprintf("echo 'git version %s'\n", version))
		teams := NewTeams(TeamsConfig{Repo: st, Dir: t.TempDir(), GitPath: script})
		err := teams.CheckGit()
		if ok && err != nil {
			t.Errorf("%s kabul edilmeli: %v", version, err)
		}
		if !ok {
			if !errors.Is(err, ErrGitUnusable) || !strings.Contains(err.Error(), "2.40") || !strings.Contains(err.Error(), "kapalı") {
				t.Errorf("%s reddedilmeli ve açık ileti vermeli: %v", version, err)
			}
			if _, addErr := teams.Add(context.Background(), AddInput{URL: "https://git.example.com/a/b.git"}); !errors.Is(addErr, ErrGitUnusable) {
				t.Errorf("eski git'te ekleme reddedilmeli: %v", addErr)
			}
		}
	}
	if list, _ := st.TeamRegistries(context.Background()); len(list) != 0 {
		t.Errorf("eski git'te kayıt oluşmamalı: %v", list)
	}
}

// Kullanıcının credential.helper değerleri okunur ve açıkça aktarılır; başka yapılandırma (user.name, alias, includeIf...) aktarılmaz.
func TestOnlyCredentialHelpersAreReadFromTheUsersConfig(t *testing.T) {
	e := newTeamEnv(t)
	config := "[user]\n\tname = Sızıntı\n[alias]\n\tx = !touch /tmp/x\n[credential]\n\thelper = cache\n\thelper = \"!f() { echo hi; }; f\"\n"
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	gitPath, _ := exec.LookPath("git")
	helpers := userCredentialHelpers(e.ctx, gitPath, t.TempDir())
	// (Sistem yapılandırması da yardımcı verebilir; kullanıcının ikisi mutlaka vardır ve tekrar yoktur.)
	if !contains(helpers, "cache") || !contains(helpers, "!f() { echo hi; }; f") {
		t.Fatalf("%q", helpers)
	}
	seen := map[string]bool{}
	for _, helper := range helpers {
		if seen[helper] {
			t.Errorf("yinelenen yardımcı: %q", helpers)
		}
		seen[helper] = true
	}
	args := strings.Join(cloneArgs(false, helpers, "https://x/y", "", "/d"), "\x00")
	if strings.Contains(args, "Sızıntı") || strings.Contains(args, "alias") {
		t.Errorf("yalnız credential.helper aktarılmalı: %q", args)
	}
	// Yapılandırma yoksa boş.
	_ = os.Remove(filepath.Join(e.home, ".gitconfig"))
	if got := userCredentialHelpers(e.ctx, gitPath, t.TempDir()); contains(got, "cache") {
		t.Errorf("%q", got)
	}
}

func TestRegistryAddressesAreNormalisedBeforeTheDuplicateCheck(t *testing.T) {
	e := newTeamEnv(t)
	first := domain.TeamRegistry{ID: "tr_aaaaaaaaaaaa", URL: "https://git.example.com/team/repo.git", Auth: "system", Status: domain.RegistryPending}
	second := domain.TeamRegistry{ID: "tr_bbbbbbbbbbbb", URL: "git@git.example.com:team/other", Ref: "main", Auth: "system", Status: domain.RegistryPending}
	for _, reg := range []*domain.TeamRegistry{&first, &second} {
		if err := e.st.SaveTeamRegistry(e.ctx, reg); err != nil {
			t.Fatal(err)
		}
	}
	for _, same := range []struct{ url, ref string }{
		{"https://git.example.com/team/repo", ""}, {"https://GIT.Example.com/team/repo.git/", ""}, {"https://git.example.com:443/team/repo.git", ""}, {"  https://git.example.com/team/repo.git  ", ""},
		{"ssh://git@git.example.com/team/other.git", "main"}, {"git@GIT.example.com:team/other.git", "main"}, {"ssh://git@git.example.com:22/team/other/", "main"},
	} {
		if _, err := e.teams.Add(e.ctx, AddInput{URL: same.url, Ref: same.ref}); !errors.Is(err, ErrRegistryExists) {
			t.Errorf("%q yineleme sayılmalı: %v", same.url, err)
		}
	}
	// Farklı depo ya da farklı ref yinelenme değildir (adres geçerli, çekme başarısız olsa da kayıt oluşur).
	for _, different := range []struct{ url, ref string }{
		{"https://git.example.com/team/repo2.git", ""}, {"https://git.example.com/other/repo.git", ""}, {"https://git2.example.com/team/repo.git", ""}, {"https://git.example.com/team/repo.git", "release"},
		{"ssh://other@git.example.com/team/other.git", "main"},
	} {
		if _, err := e.teams.Add(e.ctx, AddInput{URL: different.url, Ref: different.ref}); errors.Is(err, ErrRegistryExists) {
			t.Errorf("%q yineleme sayılmamalı", different.url)
		}
	}
}

// Kaynak kimliği kayıt defteri KİMLİĞİDİR: index.yaml'daki ad değişse de örneklerin kaynağı aynı kalır, etiket yeni adı gösterir.
func TestSourceIdentityIsTheRegistryIDAndSurvivesARename(t *testing.T) {
	e := newTeamEnv(t)
	repo := registryRepo(t, "ekip", "1.0.0", nil)
	reg := e.add(repo.URL(), "")
	source := TeamSourceID(reg.ID)
	if !strings.HasPrefix(source, "team:tr_") || strings.Contains(source, "ekip") {
		t.Fatalf("%s", source)
	}
	_, renamed := indexFor(t, "ekip-yeni", simplePkg("hotel/jira", "1.0.0", "packages/jira", ""))
	repo.Commit(renamed, "yeni ad")
	again, err := e.teams.Refresh(e.ctx, reg.ID)
	if err != nil || again.Name != "ekip-yeni" || again.Status != domain.RegistryOK {
		t.Fatalf("%+v %v", again, err)
	}
	results, _ := e.reg.Search(e.ctx, "jira", Filters{Source: source})
	if len(results) != 1 || results[0].Source != source || results[0].SourceLabel != "Ekip: ekip-yeni" || !results[0].Valid {
		t.Fatalf("%+v", results)
	}
	if !e.teams.SourceExists(e.ctx, source) || e.teams.SourceExists(e.ctx, "team:ekip") || e.teams.SourceExists(e.ctx, "team:ekip-yeni") {
		t.Error("kaynak yalnız kimlikle bulunmalı")
	}
	if id, _ := e.teams.AutoApprove(e.ctx, source); id != reg.ID {
		t.Errorf("%q", id)
	}
}

func TestFileCountCapFailsTheFetch(t *testing.T) {
	e := newTeamEnv(t)
	old := registryCheckoutMaxFiles
	registryCheckoutMaxFiles = 40
	t.Cleanup(func() { registryCheckoutMaxFiles = old })
	extra := map[string]string{}
	for i := 0; i < 60; i++ {
		extra[fmt.Sprintf("bos/d%02d.txt", i)] = "x"
	}
	repo := registryRepo(t, "ekip", "1.0.0", extra)
	reg := e.add(repo.URL(), "")
	if reg.Status != domain.RegistryError || !strings.Contains(reg.Error, "en çok 40 dosya") {
		t.Fatalf("%+v", reg)
	}
	if entries, _ := os.ReadDir(e.dir); len(entries) != 0 {
		t.Errorf("artık kalmamalı: %v", entries)
	}
}

// Yenileme sırasında arama hiçbir an boş kayıt defteri görmez (nesil bağı tek rename ile değişir).
func TestRefreshNeverShowsAnEmptyRegistryToConcurrentReaders(t *testing.T) {
	e := newTeamEnv(t)
	repo := registryRepo(t, "ekip", "1.0.0", nil)
	reg := e.add(repo.URL(), "")
	source := TeamSourceID(reg.ID)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 6; i++ {
			if _, err := e.teams.Refresh(e.ctx, reg.ID); err != nil {
				t.Error(err)
			}
		}
	}()
	reads := 0
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		results, _ := e.reg.Search(e.ctx, "jira", Filters{Source: source})
		reads++
		if len(results) != 1 || !results[0].Valid {
			t.Fatalf("okuma %d: kayıt defteri boş ya da geçersiz göründü: %+v", reads, results)
		}
	}
	if reads < 3 {
		t.Logf("yalnız %d okuma yapılabildi", reads)
	}
	// Eski nesiller en geç bir sonraki çekmede silinir: en çok iki nesil durur.
	gens, _ := filepath.Glob(filepath.Join(e.dir, reg.ID+".gen-*"))
	if len(gens) > 2 {
		t.Errorf("nesil klasörleri birikmemeli: %v", gens)
	}
}

// Çökme artıkları: yarım klon ve bağ silinir, kullanılmayan nesil silinir, <kimlik> yokken .old geri konur, kaydı olmayan kayıt defteri klasörü açılışta temizlenir.
func TestCrashLeftoversAreSweptAndAMissingCacheIsRestored(t *testing.T) {
	e := newTeamEnv(t)
	repo := registryRepo(t, "ekip", "1.0.0", nil)
	reg := e.add(repo.URL(), "")
	dest := filepath.Join(e.dir, reg.ID)
	// Çökme: <kimlik> kayıp, sağlam kopya .old olarak duruyor, yarım klon, yarım bağ ve sahipsiz nesil var.
	target, err := os.Readlink(dest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(e.dir, target), dest+".old"); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{reg.ID + ".new-zzzz", reg.ID + ".gen-orphan"} {
		if err = os.MkdirAll(filepath.Join(e.dir, name, "x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.Symlink("yok", filepath.Join(e.dir, reg.ID+".lnk-zzzz")); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(e.dir, "tr_ffffffffffff")
	if err = os.MkdirAll(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(e.dir, "baska-bir-sey")
	if err = os.MkdirAll(unrelated, 0o755); err != nil {
		t.Fatal(err)
	}
	e.teams.SweepAll(e.ctx)
	if results, _ := e.reg.Search(e.ctx, "jira", Filters{Source: TeamSourceID(reg.ID)}); len(results) != 1 || !results[0].Valid {
		t.Fatalf(".old geri konmalı ve arama çalışmalı: %+v", results)
	}
	entries, _ := os.ReadDir(e.dir)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "baska-bir-sey,"+reg.ID {
		t.Errorf("artıklar temizlenmeli, kayıtlı kayıt defteri ve ilgisiz klasör kalmalı: %v", names)
	}
	// Eski düzen (gerçek klasör) bir sonraki çekmede bağa dönüşür.
	if _, err = e.teams.Refresh(e.ctx, reg.ID); err != nil {
		t.Fatal(err)
	}
	if info, lstatErr := os.Lstat(dest); lstatErr != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("çekmeden sonra önbellek bağ olmalı: %v %v", info, lstatErr)
	}
	if results, _ := e.reg.Search(e.ctx, "jira", Filters{Source: TeamSourceID(reg.ID)}); len(results) != 1 || !results[0].Valid {
		t.Fatalf("%+v", results)
	}
}

// Başarısız sürüm denetimi önbelleğe alınmaz (git sonradan düzelirse bir sonraki çağrı yeniden dener); okuma ortamı da ceiling taşır.
func TestAFailedGitVersionCheckIsRetriedAndReadEnvHasACeiling(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	dir := t.TempDir()
	script := filepath.Join(dir, "git")
	write := func(version string) {
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'git version "+version+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	teams := NewTeams(TeamsConfig{Repo: st, Dir: t.TempDir(), GitPath: script})
	write("2.30.0")
	if err := teams.CheckGit(); !errors.Is(err, ErrGitUnusable) {
		t.Fatalf("%v", err)
	}
	write("2.45.0")
	if err := teams.CheckGit(); err != nil {
		t.Fatalf("başarısızlık önbelleğe alınmamalı, yeniden denenmeli: %v", err)
	}
	write("2.30.0") // başarı önbellekte: yol aynı kaldıkça yeniden sorulmaz
	if err := teams.CheckGit(); err != nil {
		t.Errorf("%v", err)
	}
	// Kilit exec boyunca tutulmaz: yavaş bir sürüm denetimi sürerken kilit alınabilir.
	slow := filepath.Join(dir, "yavas-git")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nsleep 1\necho 'git version 2.45.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	slowTeams := NewTeams(TeamsConfig{Repo: st, Dir: t.TempDir(), GitPath: slow})
	done := make(chan struct{})
	go func() { _ = slowTeams.CheckGit(); close(done) }()
	time.Sleep(200 * time.Millisecond)
	locked := make(chan struct{})
	go func() { slowTeams.mu.Lock(); slowTeams.mu.Unlock(); close(locked) }()
	select {
	case <-locked:
	case <-time.After(500 * time.Millisecond):
		t.Error("sürüm denetimi sürerken t.mu tutuluyor")
	}
	<-done
	var ceiling bool
	for _, item := range readEnv("/var/ust") {
		if item == "GIT_CEILING_DIRECTORIES=/var/ust" {
			ceiling = true
		}
	}
	if !ceiling {
		t.Error("readEnv ceiling taşımalı")
	}
}
