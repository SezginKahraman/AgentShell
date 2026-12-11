package connectors

import "testing"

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
