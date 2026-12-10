package marketplace

import (
	"strings"
	"testing"
)

func TestParseRefAcceptsOnlyTheTwoForms(t *testing.T) {
	ref, err := ParseRef("DB_PASSWORD")
	if err != nil || ref.Port || ref.Name != "DB_PASSWORD" || ref.HasDefault {
		t.Fatalf("%+v %v", ref, err)
	}
	ref, err = ParseRef("NAME:-a:-b")
	if err != nil || !ref.HasDefault || ref.Default != "a:-b" {
		t.Fatalf("varsayılan: %+v %v", ref, err)
	}
	ref, _ = ParseRef("NAME:-")
	if !ref.HasDefault || ref.Default != "" {
		t.Fatalf("boş varsayılan: %+v", ref)
	}
	ref, err = ParseRef("port:db:5432")
	if err != nil || !ref.Port || ref.Service != "db" || ref.ContainerP != 5432 {
		t.Fatalf("port: %+v %v", ref, err)
	}
	for _, bad := range []string{"", "1ABC", "a b", "port:db", "port:DB:1", "port:db:x", "port:db:70000", "env:HOME", "A:+b", "a-b"} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
}

func TestExtractRefsListsRefsAndErrors(t *testing.T) {
	refs, errs := ExtractRefs("a ${A} b ${B:-x} c ${port:db:1} d ${bad one}")
	if len(refs) != 3 || len(errs) != 1 || refs[0].Name != "A" || refs[1].Default != "x" || !refs[2].Port {
		t.Fatalf("%+v %v", refs, errs)
	}
	if refs, errs = ExtractRefs("düz metin $HOME $$ {x}"); len(refs) != 0 || len(errs) != 0 {
		t.Fatalf("başvuru yok: %v %v", refs, errs)
	}
}

func TestRenderFillsParametersDefaultsAndPorts(t *testing.T) {
	ports := func(service string, port int) (int, bool) {
		if service == "db" && port == 5432 {
			return 49153, true
		}
		return 0, false
	}
	out, err := Render("postgres://app:${PASS}@127.0.0.1:${port:db:5432}/${NAME:-app}", map[string]string{"PASS": "s3"}, ports)
	if err != nil || out != "postgres://app:s3@127.0.0.1:49153/app" {
		t.Fatalf("%q %v", out, err)
	}
	// Boş değer varsayılanlı parametrede varsayılana düşer; varsayılansız boş değer boş kalır.
	if out, _ = Render("${A:-d}|${B}", map[string]string{"A": "", "B": ""}, nil); out != "d|" {
		t.Fatalf("boş değer: %q", out)
	}
	for name, tc := range map[string]string{"parametre yok": "${NOPE}", "port yok": "${port:web:80}", "geçersiz": "${a b}"} {
		if _, err := Render(tc, nil, ports); err == nil {
			t.Errorf("%s hata olmalı", name)
		}
	}
	if _, err := Render("${port:db:5432}", nil, nil); err == nil || !strings.Contains(err.Error(), "yayınlanmamış") {
		t.Errorf("çözücüsüz port: %v", err)
	}
}
