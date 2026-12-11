package domain

import (
	"strings"
	"testing"
)

func TestNormalizePackageEnvIDs(t *testing.T) {
	got, err := NormalizePackageEnvIDs([]string{" pk_1 ", "pk_2"})
	if err != nil || len(got) != 2 || got[0] != "pk_1" {
		t.Fatalf("%v %v", got, err)
	}
	if got, err = NormalizePackageEnvIDs(nil); err != nil || len(got) != 0 {
		t.Errorf("boş liste geçerli: %v %v", got, err)
	}
	if _, err = NormalizePackageEnvIDs(make([]string, MaxPackageEnvIDs+1)); err == nil || !strings.Contains(err.Error(), "en çok") {
		t.Errorf("sayı sınırı: %v", err)
	}
	for _, bad := range [][]string{{""}, {"  "}, {strings.Repeat("x", 65)}} {
		if _, err = NormalizePackageEnvIDs(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
}
