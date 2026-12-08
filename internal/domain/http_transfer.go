package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const HTTPCollectionExportKind = "agentshell.http_collection"

var ErrHTTPCollectionImport = errors.New("invalid http collection import")

// HTTPCollectionDocument is a portable HTTP collection. It has no ids, stack bind, or last_result.
type HTTPCollectionDocument struct {
	Kind        string                `json:"kind,omitempty"`
	Name        string                `json:"name,omitempty"`
	Description string                `json:"description,omitempty"`
	Environment string                `json:"environment,omitempty"`
	Requests    []HTTPRequestDocument `json:"requests,omitempty"`
}

type HTTPRequestDocument struct {
	Name          string             `json:"name"`
	Method        string             `json:"method,omitempty"`
	URL           string             `json:"url"`
	Headers       map[string]string  `json:"headers,omitempty"`
	Body          string             `json:"body,omitempty"`
	BodyTemplates []HTTPBodyTemplate `json:"body_templates,omitempty"`
	ActiveBodyID  string             `json:"active_body_id,omitempty"`
	PreScript     string             `json:"pre_script,omitempty"`
	PostScript    string             `json:"post_script,omitempty"`
	TimeoutMS     int                `json:"timeout_ms,omitempty"`
}

func ExportHTTPCollection(collection HTTPCollection) HTTPCollectionDocument {
	out := HTTPCollectionDocument{
		Kind:        HTTPCollectionExportKind,
		Name:        strings.TrimSpace(collection.Name),
		Description: strings.TrimSpace(collection.Description),
		Environment: strings.TrimSpace(collection.Environment),
		Requests:    make([]HTTPRequestDocument, 0, len(collection.Requests)),
	}
	for _, request := range collection.Requests {
		out.Requests = append(out.Requests, HTTPRequestDocument{
			Name:          request.Name,
			Method:        request.Method,
			URL:           request.URL,
			Headers:       cloneHTTPHeaders(request.Headers),
			Body:          request.Body,
			BodyTemplates: cloneHTTPBodyTemplates(request.BodyTemplates),
			ActiveBodyID:  request.ActiveBodyID,
			PreScript:     request.PreScript,
			PostScript:    request.PostScript,
			TimeoutMS:     request.TimeoutMS,
		})
	}
	return out
}

func ExportHTTPCollectionFileName(name string) string {
	cleaned := strings.TrimSpace(name)
	if cleaned == "" {
		return "collection.json"
	}
	replacer := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "\n", " ", "\r", "")
	cleaned = strings.TrimSpace(replacer.Replace(cleaned))
	if cleaned == "" {
		return "collection.json"
	}
	return cleaned + ".json"
}

func ParseHTTPCollectionDocument(raw []byte) (HTTPCollectionDocument, error) {
	imported, err := ImportHTTPCollectionDocument(raw)
	if err != nil {
		return HTTPCollectionDocument{}, err
	}
	return imported.Document, nil
}

// HTTPCollectionImport is a parsed collection plus import notes that are not stored on the collection.
type HTTPCollectionImport struct {
	Document HTTPCollectionDocument
	Warnings []string
	Secrets  []HTTPImportSecret
}

// HTTPImportSecret is a literal credential found during import. The request text uses {{Key}}.
type HTTPImportSecret struct {
	Key   string
	Value string
}

func ImportHTTPCollectionDocument(raw []byte) (HTTPCollectionImport, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return HTTPCollectionImport{}, fmt.Errorf("%w: empty document", ErrHTTPCollectionImport)
	}
	var peek map[string]json.RawMessage
	if err := json.Unmarshal(raw, &peek); err != nil {
		return HTTPCollectionImport{}, fmt.Errorf("%w: %v", ErrHTTPCollectionImport, err)
	}
	if kind, ok := peek["kind"]; ok && string(kind) != "null" {
		var doc HTTPCollectionDocument
		if err := json.Unmarshal(raw, &doc); err != nil {
			return HTTPCollectionImport{}, fmt.Errorf("%w: %v", ErrHTTPCollectionImport, err)
		}
		if strings.TrimSpace(doc.Kind) != HTTPCollectionExportKind {
			return HTTPCollectionImport{}, fmt.Errorf("%w: unsupported kind", ErrHTTPCollectionImport)
		}
		if strings.TrimSpace(doc.Name) == "" {
			return HTTPCollectionImport{}, fmt.Errorf("%w: name is required", ErrHTTPCollectionImport)
		}
		return finalizeHTTPImport(doc, nil), nil
	}
	if info, ok := peek["info"]; ok && looksLikePostmanSchema(info, peek["item"]) {
		return parsePostmanCollection(raw)
	}
	return HTTPCollectionImport{}, fmt.Errorf("%w: expected an AgentShell or Postman collection", ErrHTTPCollectionImport)
}

func cloneHTTPHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneHTTPBodyTemplates(in []HTTPBodyTemplate) []HTTPBodyTemplate {
	if len(in) == 0 {
		return nil
	}
	out := make([]HTTPBodyTemplate, len(in))
	copy(out, in)
	return out
}

func looksLikePostmanSchema(info json.RawMessage, items json.RawMessage) bool {
	var meta postmanInfo
	if err := json.Unmarshal(info, &meta); err != nil {
		return false
	}
	schema := strings.ToLower(meta.Schema)
	if strings.Contains(schema, "schema.getpostman.com") && strings.Contains(schema, "collection") {
		return true
	}
	return items != nil && strings.TrimSpace(meta.Name) != ""
}

type postmanCollection struct {
	Info     postmanInfo       `json:"info"`
	Auth     *postmanAuth      `json:"auth"`
	Item     []postmanItem     `json:"item"`
	Variable []postmanVariable `json:"variable"`
	Event    []postmanEvent    `json:"event"`
	// AgentShell'in kendi dışa aktarmasında bulunur; varsa koleksiyon birebir geri kurulur.
	AgentShell *AgentShellCollectionExt `json:"x-agentshell"`
}

type postmanInfo struct {
	Name        string          `json:"name"`
	Description json.RawMessage `json:"description"`
	Schema      string          `json:"schema"`
}

type postmanItem struct {
	Name        string                `json:"name"`
	Description json.RawMessage       `json:"description"`
	Disabled    bool                  `json:"disabled"`
	Request     json.RawMessage       `json:"request"`
	Response    []postmanExample      `json:"response"`
	Event       []postmanEvent        `json:"event"`
	Auth        *postmanAuth          `json:"auth"`
	Variable    []postmanVariable     `json:"variable"`
	Item        []postmanItem         `json:"item"`
	AgentShell  *AgentShellRequestExt `json:"x-agentshell"`
}

type postmanRequest struct {
	Method string          `json:"method"`
	Header []postmanHeader `json:"header"`
	Body   *postmanBody    `json:"body"`
	URL    json.RawMessage `json:"url"`
	Auth   *postmanAuth    `json:"auth"`
}

type postmanHeader struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
}

type postmanBody struct {
	Mode       string              `json:"mode"`
	Raw        string              `json:"raw"`
	URLEncoded []postmanFormField  `json:"urlencoded"`
	FormData   []postmanFormField  `json:"formdata"`
	Options    *postmanBodyOptions `json:"options"`
}

type postmanBodyOptions struct {
	Raw struct {
		Language string `json:"language"`
	} `json:"raw"`
}

type postmanFormField struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Type     string `json:"type"`
	Disabled bool   `json:"disabled"`
}

type postmanAuth struct {
	Type   string             `json:"type"`
	Bearer []postmanAuthEntry `json:"bearer"`
	Apikey []postmanAuthEntry `json:"apikey"`
	Oauth2 []postmanAuthEntry `json:"oauth2"`
	Basic  []postmanAuthEntry `json:"basic"`
}

type postmanEvent struct {
	Listen string `json:"listen"`
	Script struct {
		Exec json.RawMessage `json:"exec"`
	} `json:"script"`
}

type postmanExample struct {
	Name            string          `json:"name"`
	OriginalRequest json.RawMessage `json:"originalRequest"`
}

type postmanVariable struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type postmanAuthEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type postmanURL struct {
	Raw   string `json:"raw"`
	Query []struct {
		Key      string `json:"key"`
		Value    string `json:"value"`
		Disabled bool   `json:"disabled"`
	} `json:"query"`
}

func parsePostmanCollection(raw []byte) (HTTPCollectionImport, error) {
	var src postmanCollection
	if err := json.Unmarshal(raw, &src); err != nil {
		return HTTPCollectionImport{}, fmt.Errorf("%w: %v", ErrHTTPCollectionImport, err)
	}
	name := strings.TrimSpace(src.Info.Name)
	if name == "" {
		return HTTPCollectionImport{}, fmt.Errorf("%w: Postman collection name is required", ErrHTTPCollectionImport)
	}
	walk := &postmanWalk{auth: src.Auth}
	walk.noteVariables(len(src.Variable))
	walk.noteEvents(src.Event)
	walk.items(src.Item, nil)
	doc := HTTPCollectionDocument{
		Name:        name,
		Description: postmanDescription(src.Info.Description),
		Requests:    walk.requests,
	}
	if src.AgentShell != nil {
		// AgentShell'in kendi dosyası: istekler zaten ayrık, birleştirme yapılmaz.
		doc.Environment = strings.TrimSpace(src.AgentShell.Environment)
		return finalizeHTTPImportWithoutMerge(doc, walk.warnings()), nil
	}
	return finalizeHTTPImport(doc, walk.warnings()), nil
}

func postmanURLString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return ""
		}
		return strings.TrimSpace(value)
	}
	var parsed postmanURL
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ""
	}
	return strings.TrimSpace(parsed.Raw)
}

func postmanAuthValue(entries []postmanAuthEntry, key string) string {
	for _, entry := range entries {
		if strings.EqualFold(entry.Key, key) {
			return entry.Value
		}
	}
	return ""
}

func postmanDescription(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return ""
		}
		return strings.TrimSpace(value)
	}
	var obj struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	return strings.TrimSpace(obj.Content)
}

func emptyToNil(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	return in
}
