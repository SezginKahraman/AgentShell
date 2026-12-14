package marketplace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode"
)

// Ekip kayıt defteri git çağrılarının güvenliği. AgentShell, kullanıcının yapıştırdığı bir adrese karşı git çalıştırır; bu yüzden:
//   - adres yalnız https://, ssh:// ya da git@ana-makine:yol biçiminde olabilir (file://, yerel yol, ext::, git://, http:// ve "-" ile başlayan değerler reddedilir);
//   - git temiz bir ortamla çalışır: yalnız HOME, PATH, SSH_AUTH_SOCK (varsa) ve GIT_TERMINAL_PROMPT=0, GIT_ALLOW_PROTOCOL=https:ssh;
//   - dosya protokolü kapalı (-c protocol.file.allow=never), kanca yok (-c core.hooksPath=/dev/null), alt modül yok, soru sorma yok;
//   - adres ve ref her zaman "--" ayırıcısından SONRA ya da --branch=<ref> biçiminde verilir (seçenek enjeksiyonu olmaz).
//
// Yerel (file://) depolar yalnız TEST ikilisinde, TeamsConfig'in test alanıyla açılır: üretim yapılandırmasından (ortam, ayar, bayrak) ulaşılamaz.

const (
	maxRegistryURLLen = 2048
	maxRegistryRefLen = 200
	// registryFetchTimeout tek bir çekmenin süresidir.
	registryFetchTimeout = 60 * time.Second
	// registryStaleAfter aramadan önce arka planda yenilemeyi tetikleyen önbellek yaşıdır.
	registryStaleAfter = time.Hour
	// maxRegistries eklenebilecek ekip kayıt defteri sayısıdır.
	maxRegistries = 20
	// emptyTree git'in boş ağaç nesnesidir: GIT_ATTR_SOURCE olarak verilince hiçbir .gitattributes okunmaz (süzgeç sürücüleri çalışmaz).
	emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
)

// minGitVersion GIT_ATTR_SOURCE desteği için gereken en düşük git sürümüdür (2.40).
var minGitVersion = [2]int{2, 40}

var (
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	userPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	// scpLike git@ana-makine:yol biçimidir ("://" içermez).
	scpLike    = regexp.MustCompile(`^([^@/:\s]+)@([^@/:\s]+):(.+)$`)
	refPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/+-]*$`)
)

// registryCheckoutMax çekilen deponun (checkout) üst boyutudur (100 MiB); registryCheckoutMaxFiles dosya ve klasör girdisi sayısı üst sınırıdır (boş dosya bombası). Yalnız testler değiştirir.
var (
	registryCheckoutMax      int64 = 100 << 20
	registryCheckoutMaxFiles       = 10000
)

// ErrBadGitURL geçersiz ya da güvensiz bir git adresidir.
var ErrBadGitURL = errors.New("geçersiz git adresi")

// ErrBadGitRef geçersiz bir dal ya da etiket adıdır.
var ErrBadGitRef = errors.New("geçersiz ref")

func badURL(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadGitURL, fmt.Sprintf(format, args...))
}

// ValidateGitURL kullanıcının girdiği git adresini denetler ve temizlenmiş halini döner. İzinli biçimler: https://ana-makine/yol, ssh://[kullanıcı@]ana-makine[:port]/yol,
// kullanıcı@ana-makine:yol. Kimlik bilgisi (parola, token) adrese yazılamaz: kimlik doğrulama kullanıcının kendi git kimlik bilgileridir.
func ValidateGitURL(raw string) (string, error) { return validateGitURL(raw, false) }

func validateGitURL(raw string, allowLocal bool) (string, error) {
	text := strings.TrimSpace(raw)
	switch {
	case text == "":
		return "", badURL("adres boş")
	case len(text) > maxRegistryURLLen:
		return "", badURL("adres en çok %d karakter olabilir", maxRegistryURLLen)
	case strings.HasPrefix(text, "-"):
		return "", badURL("adres \"-\" ile başlayamaz (seçenek gibi görünüyor)")
	case strings.ContainsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == 0x7f }):
		return "", badURL("adres boşluk ya da denetim karakteri içeremez")
	case strings.Contains(text, "::"):
		return "", badURL("\"::\" içeren (ext:: gibi) taşıma yardımcıları kabul edilmez")
	case strings.ContainsAny(text, "\\`$;|&<>\"'"):
		return "", badURL("adres kabuk ya da kaçış karakteri içeremez")
	}
	if allowLocal && (filepath.IsAbs(text) || strings.HasPrefix(text, "file://")) {
		return text, nil // yalnız testler
	}
	if !strings.Contains(text, "://") {
		match := scpLike.FindStringSubmatch(text)
		if match == nil {
			return "", badURL("yalnız https://, ssh:// ya da kullanıcı@ana-makine:yol biçimleri kabul edilir (yerel yol ve file:// kabul edilmez)")
		}
		user, host, path := match[1], match[2], match[3]
		if !userPattern.MatchString(user) {
			return "", badURL("kullanıcı adı geçersiz")
		}
		if !hostPattern.MatchString(host) {
			return "", badURL("ana makine adı geçersiz")
		}
		if strings.HasPrefix(path, "-") || strings.Contains(path, "..") {
			return "", badURL("yol geçersiz")
		}
		return text, nil
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return "", badURL("adres okunamadı")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && scheme != "ssh" {
		return "", badURL("%q şeması kabul edilmez (yalnız https ve ssh)", parsed.Scheme)
	}
	if !hostPattern.MatchString(parsed.Hostname()) {
		return "", badURL("ana makine adı geçersiz")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || strings.Contains(text, "?") || strings.Contains(text, "#") {
		return "", badURL("adres sorgu ya da parça (? #) içeremez")
	}
	if parsed.Path == "" || parsed.Path == "/" {
		return "", badURL("depo yolu eksik")
	}
	if strings.Contains(parsed.Path, "..") {
		return "", badURL("yol \"..\" içeremez")
	}
	switch scheme {
	case "https":
		if parsed.User != nil {
			return "", badURL("https adresinde kullanıcı bilgisi olamaz: kimlik doğrulama kendi git kimlik bilgilerinle yapılır (credential helper)")
		}
	case "ssh":
		if parsed.User != nil {
			if _, hasPassword := parsed.User.Password(); hasPassword || !userPattern.MatchString(parsed.User.Username()) {
				return "", badURL("ssh adresinde parola olamaz; kullanıcı adı geçersiz olabilir")
			}
		}
	}
	return text, nil
}

// ValidateGitRef dal ya da etiket adını denetler (boş geçerlidir: uzak HEAD). "-" ile başlayan, ".." ya da kontrol karakteri içeren adlar reddedilir.
func ValidateGitRef(raw string) (string, error) {
	ref := strings.TrimSpace(raw)
	if ref == "" {
		return "", nil
	}
	switch {
	case len(ref) > maxRegistryRefLen:
		return "", fmt.Errorf("%w: en çok %d karakter olabilir", ErrBadGitRef, maxRegistryRefLen)
	case !refPattern.MatchString(ref):
		return "", fmt.Errorf("%w: yalnız harf, rakam, . _ / + - kullanılabilir ve \"-\" ile başlayamaz", ErrBadGitRef)
	case strings.Contains(ref, "..") || strings.Contains(ref, "//") || strings.HasSuffix(ref, "/") || strings.HasSuffix(ref, ".lock") || strings.HasPrefix(ref, ".") || strings.Contains(ref, "/."):
		return "", fmt.Errorf("%w: git ref kurallarına uymuyor", ErrBadGitRef)
	}
	return ref, nil
}

// gitConfigArgs her git çağrısının önüne konan güvenlik ayarlarıdır. helpers kullanıcının KENDİ yapılandırmasından okunan credential.helper değerleridir (https kimlik doğrulaması için; git'in
// genel ve sistem yapılandırması bu çağrıda hiç okunmaz).
func gitConfigArgs(allowLocal bool, helpers []string) []string {
	file := "never"
	if allowLocal {
		file = "always"
	}
	args := []string{
		"-c", "protocol.file.allow=" + file,
		"-c", "core.hooksPath=/dev/null",
		// ssh asla soru sormaz (ana makine anahtarı onayı, parola): ortamda GIT_SSH_COMMAND kullanılmaz, bu ayar sorusuz çalıştırır.
		"-c", "core.sshCommand=ssh -o BatchMode=yes",
		"-c", "submodule.recurse=false",
		// Süzgeç sürücüleri (git-lfs dahil) üç katmanla etkisizdir: GIT_ATTR_SOURCE (ortam), GIT_LFS_SKIP_SMUDGE (ortam) ve bu ayarlar.
		"-c", "filter.lfs.smudge=",
		"-c", "filter.lfs.process=",
		"-c", "filter.lfs.required=false",
	}
	for _, helper := range helpers {
		args = append(args, "-c", "credential.helper="+helper)
	}
	return args
}

// cloneArgs sığ klon komutunun bağımsız değişkenleridir. Adres ve hedef "--" ayırıcısından sonradır; ref --branch=<ref> biçimindedir.
func cloneArgs(allowLocal bool, helpers []string, rawURL, ref, dest string) []string {
	args := gitConfigArgs(allowLocal, helpers)
	args = append(args, "clone", "--depth", "1", "--no-tags", "--single-branch", "--no-recurse-submodules")
	if ref != "" {
		args = append(args, "--branch="+ref)
	}
	return append(args, "--", rawURL, dest)
}

// gitEnv git sürecinin ortamıdır: temiz ortam + HOME (ssh için ~/.ssh), PATH, SSH_AUTH_SOCK (varsa). Git'in kullanıcı ve sistem yapılandırması okunmaz (GIT_CONFIG_GLOBAL=/dev/null,
// GIT_CONFIG_NOSYSTEM=1), .gitattributes okunmaz (GIT_ATTR_SOURCE=boş ağaç), LFS indirmesi kapalı, depo keşfi ceiling'de durur. GIT_SSH_COMMAND, GIT_ASKPASS gibi her şey ayarsız kalır.
func gitEnv(allowLocal bool, ceiling string) []string {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/bin:/bin"
	}
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	protocols := "https:ssh"
	if allowLocal {
		protocols = "file:https:ssh"
	}
	env := []string{"PATH=" + path, "HOME=" + home}
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		env = append(env, "SSH_AUTH_SOCK="+sock)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL="+protocols, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_SOURCE="+emptyTree, "GIT_LFS_SKIP_SMUDGE=1")
	if ceiling != "" {
		env = append(env, "GIT_CEILING_DIRECTORIES="+ceiling)
	}
	return env
}

// readEnv kullanıcının git yapılandırmasını OKUMAK için ortamdır (yalnız credential.helper sorgusu): temiz ortam + HOME, PATH; yapılandırma dosyaları normal çözülür.
func readEnv(ceiling string) []string {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/bin:/bin"
	}
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	env := []string{"PATH=" + path, "HOME=" + home}
	// Okuma çağrısı da bir deponun içinde çalışmaz: keşif önbellek kökünün üstünde durur.
	if ceiling != "" {
		env = append(env, "GIT_CEILING_DIRECTORIES="+ceiling)
	}
	return env
}

// userCredentialHelpers kullanıcının yapılandırmasındaki credential.helper değerlerini okur (https kimlik doğrulaması çalışsın diye klon komutuna AÇIKÇA aktarılır). Okunamazsa ya da yoksa boş döner.
func userCredentialHelpers(ctx context.Context, gitPath, workDir string) []string {
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(readCtx, gitPath, "config", "--get-all", "credential.helper")
	cmd.Env = readEnv(filepath.Dir(workDir))
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var helpers []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || len(line) > 500 || strings.ContainsFunc(line, unicode.IsControl) {
			continue
		}
		if contains(helpers, line) {
			continue // sistem ve kullanıcı yapılandırması aynı yardımcıyı verebilir
		}
		helpers = append(helpers, line)
		if len(helpers) == 8 {
			break
		}
	}
	return helpers
}

// checkGitVersion git'in en az minGitVersion olduğunu denetler.
func checkGitVersion(ctx context.Context, gitPath string) error {
	cmd := exec.CommandContext(ctx, gitPath, "--version")
	cmd.Env = readEnv("")
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git sürümü okunamadı: %v", err)
	}
	match := regexp.MustCompile(`(\d+)\.(\d+)`).FindStringSubmatch(string(out))
	if match == nil {
		return fmt.Errorf("git sürümü anlaşılamadı: %q", strings.TrimSpace(string(out)))
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < minGitVersion[0] || (major == minGitVersion[0] && minor < minGitVersion[1]) {
		return fmt.Errorf("%w: git %d.%d ya da üstü gerekli (bulunan: %d.%d); ekip kayıt defterleri bu sürümde kapalı", ErrGitUnusable, minGitVersion[0], minGitVersion[1], major, minor)
	}
	return nil
}

// ErrGitUnusable git'in bulunamadığını ya da gereken en düşük sürümün altında olduğunu söyler.
var ErrGitUnusable = errors.New("git kullanılamıyor")

// CommandPreview kullanıcıya gösterilen git komutudur (hiçbir gizli değer içermez; hedef klasör yer tutucudur).
func CommandPreview(rawURL, ref string) string {
	args := cloneArgs(false, nil, rawURL, ref, "<önbellek>")
	return "git " + strings.Join(args, " ")
}

// localAllowed yerel depo anahtarının fiilen açık olup olmadığıdır: yalnız test ikilisinde ve yalnız yapılandırma alanı açıksa. Üretim ikilisinde testing.Testing() yanlıştır, alan
// kod ile bile açılsa etkisizdir.
func localAllowed(flag bool) bool { return flag && testing.Testing() }

// runGit git'i temiz ortamla, sorusuz ve süreç grubuyla çalıştırır; ctx bitince tüm grup öldürülür. Çıktı sınırlıdır.
func runGit(ctx context.Context, gitPath, workDir string, args []string, allowLocal bool, watch func() error) (string, error) {
	var out limitedBuffer
	cmd := exec.CommandContext(ctx, gitPath, args...)
	cmd.Env = gitEnv(allowLocal, filepath.Dir(workDir))
	// Çalışma klasörü kayıt defteri önbellek kökü: git bir deponun içinde çalışmaz (cwd'deki bir deponun yapılandırması klonu etkileyemez).
	cmd.Dir = workDir
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan struct{})
	var (
		watchMu  sync.Mutex
		watchErr error
	)
	if watch != nil {
		go func() {
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					if err := watch(); err != nil {
						watchMu.Lock()
						watchErr = limitError{err.Error()}
						watchMu.Unlock()
						if cmd.Process != nil {
							_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
						}
						return
					}
				}
			}
		}()
	}
	err := cmd.Wait()
	close(done)
	watchMu.Lock()
	defer watchMu.Unlock()
	if watchErr != nil {
		return out.String(), watchErr
	}
	return out.String(), err
}

// limitedBuffer en çok 32 KiB tutar (sonrası atılır).
type limitedBuffer struct{ buf bytes.Buffer }

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := 32<<10 - l.buf.Len(); room > 0 {
		l.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return l.buf.String() }

// dirStats bir klasörün toplam dosya boyutunu ve girdi (dosya + klasör) sayısını verir (sembolik bağ izlenmez). limit aşılınca yürüme erken biter.
func dirStats(root string, maxEntries int) (size int64, entries int) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // klon sürerken kaybolan dosya
		}
		entries++
		if d.Type().IsRegular() {
			if info, infoErr := d.Info(); infoErr == nil {
				size += info.Size()
			}
		}
		if entries > maxEntries {
			return filepath.SkipAll
		}
		return nil
	})
	return size, entries
}
