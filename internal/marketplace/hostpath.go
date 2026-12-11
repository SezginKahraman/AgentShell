package marketplace

import (
	"os"
	"path/filepath"
	"strings"
)

// Ana makine yolu denetimi (permissions.filesystem girdileri ve compose bağlama kaynakları). Karşılaştırma büyük/küçük harfe duyarsızdır (macOS varsayılan dosya sistemi),
// var olan yollar sembolik bağlardan arındırılır ve macOS takma adları (/private/etc, /private/var/run) yasaktır. Yasak olan: kökün kendisi, /etc, /var/run ve /run ile bunların
// altı, ev klasörünün kendisi ve bunların HERHANGİ BİR ÜST KLASÖRÜ (/Users, /var, /private...: üst klasör bağlanırsa yasak yol da içinde kalır).

// deniedBases yasak yolların tabanıdır; çözülmüş (EvalSymlinks) karşılıkları da eklenir. Ayrıca Docker soketini ve kimlik bilgilerini taşıyan dizinler (/var/lib/docker, /proc, /dev, /sys
// ve ev klasöründeki deniedHomeDirs) aynı biçimde yasaktır: izin satırı olsa da bağlanamaz.
var deniedBases = []string{"/etc", "/var/run", "/run", "/private/etc", "/private/var/run", "/var/lib/docker", "/private/var/lib/docker", "/proc", "/dev", "/sys"}

// deniedHomeDirs ev klasörüne göreli yasak dizinlerdir (Docker/OrbStack/Colima/Rancher soketleri ve kimlik bilgileri).
var deniedHomeDirs = []string{".orbstack", ".docker", ".colima", ".rd", ".ssh", ".aws", ".kube", ".gnupg", "Library/Keychains"}

// canonicalHostPath bir yolu temizler, "~" açar ve varsa sembolik bağlarını çözer (olmayan yolda en derin var olan üst klasör çözülür).
func canonicalHostPath(p, home string) string {
	if home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		return p
	}
	existing, rest := p, ""
	for existing != "/" && existing != "." {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = filepath.Dir(existing)
	}
	if real, err := filepath.EvalSymlinks(existing); err == nil {
		existing = real
	}
	return filepath.Join(existing, rest)
}

func lower(p string) string { return strings.ToLower(p) }

// hostUnder p yolunun root'un kendisi ya da altında olup olmadığını (büyük/küçük harfe duyarsız) söyler.
func hostUnder(p, root string) bool {
	p, root = lower(p), lower(root)
	if root == "/" {
		return true
	}
	return p == root || strings.HasPrefix(p, root+"/")
}

// hasParentSegment yolda ".." öğesi olup olmadığını söyler: sembolik bağdan sonraki ".." sözdizimsel olarak temizlenince başka bir yere işaret eder, bu yüzden yasaktır.
func hasParentSegment(p string) bool {
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// deniedHostPath bir yolun yasak olup olmadığını ve nedenini söyler. home boş olabilir (bilinmiyorsa ev denetimi atlanır). Hem yazıldığı hâliyle (sözdizimsel) hem sembolik bağları
// çözülmüş hâliyle denetlenir; "$" içeren ya da ".." öğeli yol reddedilir (çözülmüş değeri ne olacağı belli değildir).
func deniedHostPath(p, home string) (bool, string) {
	if strings.Contains(p, "$") {
		return true, "yol değişken ($) içeremez: gerçek değeri denetlenemez"
	}
	if hasParentSegment(p) {
		return true, "yol '..' içeremez"
	}
	expanded := p
	if home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
		expanded = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	candidates := []string{filepath.Clean(expanded), canonicalHostPath(p, home)}
	for _, candidate := range candidates {
		if denied, why := deniedCanonical(candidate, home); denied {
			return true, why
		}
	}
	return false, ""
}

func deniedCanonical(canonical, home string) (bool, string) {
	if lower(canonical) == "/" {
		return true, "kök klasör"
	}
	denied := append([]string(nil), deniedBases...)
	for _, base := range deniedBases {
		denied = append(denied, canonicalHostPath(base, ""))
	}
	realHome := ""
	if home != "" {
		realHome = canonicalHostPath(home, "")
		denied = append(denied, home, realHome)
		for _, sub := range deniedHomeDirs {
			denied = append(denied, filepath.Join(home, sub), filepath.Join(realHome, sub))
		}
	}
	for _, base := range denied {
		if hostUnder(canonical, base) && !isHome(base, home, realHome) {
			return true, "yasak klasör (" + base + ") ya da altı"
		}
	}
	if home != "" && (lower(canonical) == lower(home) || lower(canonical) == lower(realHome)) {
		return true, "ev klasörünün kendisi"
	}
	// Üst klasör: yasak bir yolu (ya da ev klasörünü) içeriyorsa bağlanınca o da içeri girer.
	for _, base := range denied {
		if hostUnder(base, canonical) {
			return true, "yasak bir klasörü içeriyor (" + base + ")"
		}
	}
	return false, ""
}

func isHome(base, home, realHome string) bool {
	return home != "" && (lower(base) == lower(home) || lower(base) == lower(realHome))
}
