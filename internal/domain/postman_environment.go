package domain

import (
	"fmt"
	"strings"
)

// postmanExportedByAgentShell dosyanın AgentShell'den çıktığını söyler; içe aktarırken değişken
// tipleri (default / secret) tahmin edilmez, olduğu gibi kullanılır.
const postmanExportedByAgentShell = "AgentShell"

// PostmanEnvironmentDocument Postman'in içe aktardığı environment dosyasıdır.
type PostmanEnvironmentDocument struct {
	Name          string                    `json:"name"`
	Values        []PostmanEnvironmentValue `json:"values"`
	Scope         string                    `json:"_postman_variable_scope"`
	ExportedUsing string                    `json:"_postman_exported_using"`
}

type PostmanEnvironmentValue struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
}

// ExportPostmanEnvironment kütüphanenin bir kolonunu (local, prod...) Postman environment'ı olarak yazar.
// Secret anahtarlar "secret" tipindedir; revealSecrets false ise değerleri boş bırakılır.
func ExportPostmanEnvironment(lib EnvironmentLibrary, column string, revealSecrets bool) (PostmanEnvironmentDocument, error) {
	column = strings.ToLower(strings.TrimSpace(column))
	if !stringListHas(lib.Names, column) {
		return PostmanEnvironmentDocument{}, fmt.Errorf("%w: unknown environment %q", ErrInvalidEnvironment, column)
	}
	doc := PostmanEnvironmentDocument{
		Name:          column,
		Values:        make([]PostmanEnvironmentValue, 0, len(lib.Keys)),
		Scope:         "environment",
		ExportedUsing: postmanExportedByAgentShell,
	}
	for _, key := range lib.Keys {
		value := PostmanEnvironmentValue{Key: key, Value: lib.Values[key][column], Type: "default", Enabled: true}
		if stringListHas(lib.SecretKeys, key) {
			value.Type = "secret"
			if !revealSecrets {
				value.Value = ""
			}
		}
		doc.Values = append(doc.Values, value)
	}
	return doc, nil
}
