package domain

import "testing"

func TestValidateNickname(t *testing.T) {
	for _, nick := range []string{"HızlıMartı", "redis_kaptan", "abc", "Winner42"} {
		if err := ValidateNickname(nick); err != nil {
			t.Errorf("%q geçerli olmalı: %v", nick, err)
		}
	}
	for _, nick := range []string{"", "ab", "bu ad çok uzun oldu işte", "a b c", "<b>x</b>", "Sen", "KULLANICI", "AgentShell", "Kirpi\u0430"} {
		if ValidateNickname(nick) == nil {
			t.Errorf("%q reddedilmeli", nick)
		}
	}
}

func TestFoldNicknameIgnoresCaseAndTurkishLetters(t *testing.T) {
	if FoldNickname("HIZLIMARTI") != FoldNickname("hızlımartı") || FoldNickname("Şahin") != FoldNickname("sahin") {
		t.Fatal("katlama eşleşmedi")
	}
}

func TestGeneratedNicknameIsStableValidAndUnique(t *testing.T) {
	if GeneratedNickname("s1", 0) != GeneratedNickname("s1", 0) {
		t.Fatal("aynı oturum aynı adı almalı")
	}
	seen := map[string]bool{}
	for attempt := range 600 {
		nick := GeneratedNickname("s1", attempt)
		if err := ValidateNickname(nick); err != nil {
			t.Fatalf("%q: %v", nick, err)
		}
		if fold := FoldNickname(nick); seen[fold] {
			t.Fatalf("%q yinelendi", nick)
		} else {
			seen[fold] = true
		}
	}
}

func TestShortLoungeName(t *testing.T) {
	for title, want := range map[string]string{
		"VCC":                           "VCC",
		"HOT-41274 WhatsApp şablonları": "WhatsApp şablonları",
		"Region sıralama , landing HOT-40093 alt bölge vitrin sıralaması": "Region sıralama",
		"white label affiliate https://jira.example.com/browse/HOT-40480": "white label affiliate",
		"HOT-38017":                              "HOT-38017",
		"Üstü çizili fiyat stratejisi":           "Üstü çizili fiyat stratejisi",
		"çok uzun bir başlık yazıldı ve sürüyor": "çok uzun bir başlık yazıldı",
		"": "",
	} {
		if got := ShortLoungeName(title); got != want {
			t.Errorf("%q -> %q, beklenen %q", title, got, want)
		}
	}
}
