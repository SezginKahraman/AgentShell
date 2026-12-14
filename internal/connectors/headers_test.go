package connectors

import (
	"os"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

// Başlık şablonu "${AUTH_SCHEME} ${TOKEN}" şema boşken baştaki boşlukla çözülür; bağlantıda kırpılır.
func TestResolveHeadersTrimsWhitespaceAroundValues(t *testing.T) {
	values := map[string]string{"AUTH_SCHEME": "", "TOKEN": "abc-123", "OTHER": "Bearer"}
	got, err := resolveHeaders(map[string]string{"Authorization": " ${TOKEN}", "X-Two": "${OTHER} ${TOKEN}", "X-Pad": "  ${TOKEN}  "}, values)
	if err != nil {
		t.Fatal(err)
	}
	if got["Authorization"] != "abc-123" || got["X-Two"] != "Bearer abc-123" || got["X-Pad"] != "abc-123" {
		t.Errorf("%v", got)
	}
}

// Ayrılmış komut her bağlantıda bu ikilinin yoluna çözülür; izinsiz argüman ya da ortam değişkeniyle çalışmaz.
func TestSelfCommandResolvesAtConnectTimeAndRefusesAnythingElse(t *testing.T) {
	self, _ := os.Executable()
	e := &entry{rec: domain.Connector{Alias: "notes", Command: domain.SelfCommand, Args: []string{"connector-notes"}, Dir: "/x"}}
	spec, err := e.stdioSpec(map[string]string{})
	if err != nil || spec.Command != self || len(spec.Args) != 1 || spec.Args[0] != "connector-notes" {
		t.Fatalf("%+v %v", spec, err)
	}
	for name, rec := range map[string]domain.Connector{
		"başka alt komut": {Command: domain.SelfCommand, Args: []string{"server"}},
		"argümansız":      {Command: domain.SelfCommand},
		"ek argüman":      {Command: domain.SelfCommand, Args: []string{"connector-notes", "-x"}},
		"ortam değişkeni": {Command: domain.SelfCommand, Args: []string{"connector-notes"}, Env: map[string]string{"A": "1"}},
	} {
		if _, err := (&entry{rec: rec}).stdioSpec(map[string]string{}); err == nil {
			t.Errorf("%s reddedilmeli", name)
		}
	}
	// Başka komutlar olduğu gibi kalır.
	other := &entry{rec: domain.Connector{Command: "npx", Args: []string{"-y", "x"}}}
	if spec, err := other.stdioSpec(map[string]string{}); err != nil || spec.Command != "npx" {
		t.Errorf("%+v %v", spec, err)
	}
}
