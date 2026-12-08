package domain

import (
	"encoding/json"
	"sort"
	"strings"
)

// PostmanCollectionSchemaV21 Postman'in koleksiyon biçimini tanıdığı şema adresidir.
const PostmanCollectionSchemaV21 = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

// PostmanCollectionDocument Postman v2.1 koleksiyonudur. AgentShell'e özgü alanlar (Go scriptleri,
// timeout, template id'leri, ortam) x-agentshell altında taşınır; Postman bunları yok sayar,
// AgentShell geri alırken koleksiyonu birebir kurar.
type PostmanCollectionDocument struct {
	Info       PostmanExportInfo        `json:"info"`
	Item       []PostmanExportItem      `json:"item"`
	AgentShell *AgentShellCollectionExt `json:"x-agentshell,omitempty"`
}

type PostmanExportInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Schema      string `json:"schema"`
}

type PostmanExportItem struct {
	Name       string                `json:"name"`
	Request    PostmanExportRequest  `json:"request"`
	Response   []PostmanExample      `json:"response"`
	AgentShell *AgentShellRequestExt `json:"x-agentshell,omitempty"`
}

type PostmanExportRequest struct {
	Method string             `json:"method"`
	Header []PostmanHeader    `json:"header"`
	Body   *PostmanExportBody `json:"body,omitempty"`
	URL    PostmanExportURL   `json:"url"`
}

type PostmanHeader struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type PostmanExportURL struct {
	Raw string `json:"raw"`
}

type PostmanExportBody struct {
	Mode    string                    `json:"mode"`
	Raw     string                    `json:"raw"`
	Options *PostmanExportBodyOptions `json:"options,omitempty"`
}

type PostmanExportBodyOptions struct {
	Raw PostmanExportRawOptions `json:"raw"`
}

type PostmanExportRawOptions struct {
	Language string `json:"language"`
}

// PostmanExample bir body template'in Postman'deki karşılığıdır (kaydedilmiş örnek istek).
type PostmanExample struct {
	Name            string               `json:"name"`
	OriginalRequest PostmanExportRequest `json:"originalRequest"`
}

type AgentShellCollectionExt struct {
	Environment string `json:"environment,omitempty"`
}

type AgentShellRequestExt struct {
	TimeoutMS     int                `json:"timeout_ms,omitempty"`
	PreScript     string             `json:"pre_script,omitempty"`
	PostScript    string             `json:"post_script,omitempty"`
	ActiveBodyID  string             `json:"active_body_id,omitempty"`
	BodyTemplates []HTTPBodyTemplate `json:"body_templates,omitempty"`
}

// ExportPostmanCollection koleksiyonu Postman'in içe aktarabileceği v2.1 biçiminde yazar.
// ID, stack, workspace ve son yanıt gibi yerel durum dışarıda kalır.
func ExportPostmanCollection(collection HTTPCollection) PostmanCollectionDocument {
	doc := ExportHTTPCollection(collection)
	out := PostmanCollectionDocument{
		Info: PostmanExportInfo{Name: doc.Name, Description: doc.Description, Schema: PostmanCollectionSchemaV21},
		Item: make([]PostmanExportItem, 0, len(doc.Requests)),
		// Her zaman yazılır: içe aktarırken dosyanın AgentShell'den çıktığını bu alan söyler.
		AgentShell: &AgentShellCollectionExt{Environment: doc.Environment},
	}
	for _, req := range doc.Requests {
		item := PostmanExportItem{
			Name:     req.Name,
			Request:  postmanExportRequest(req, req.Body),
			Response: make([]PostmanExample, 0, len(req.BodyTemplates)),
			AgentShell: &AgentShellRequestExt{
				TimeoutMS:     req.TimeoutMS,
				PreScript:     req.PreScript,
				PostScript:    req.PostScript,
				ActiveBodyID:  req.ActiveBodyID,
				BodyTemplates: req.BodyTemplates,
			},
		}
		for _, template := range req.BodyTemplates {
			item.Response = append(item.Response, PostmanExample{Name: template.Name, OriginalRequest: postmanExportRequest(req, template.Body)})
		}
		out.Item = append(out.Item, item)
	}
	return out
}

func postmanExportRequest(req HTTPRequestDocument, body string) PostmanExportRequest {
	out := PostmanExportRequest{
		Method: req.Method,
		Header: make([]PostmanHeader, 0, len(req.Headers)),
		URL:    PostmanExportURL{Raw: req.URL},
	}
	keys := make([]string, 0, len(req.Headers))
	for key := range req.Headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		out.Header = append(out.Header, PostmanHeader{Key: key, Value: req.Headers[key]})
	}
	if body != "" {
		out.Body = &PostmanExportBody{Mode: "raw", Raw: body}
		if language := postmanRawLanguage(req.Headers, body); language != "" {
			out.Body.Options = &PostmanExportBodyOptions{Raw: PostmanExportRawOptions{Language: language}}
		}
	}
	return out
}

// postmanRawLanguage Postman'in gövde düzenleyicisinde hangi dili göstereceğini belirler.
func postmanRawLanguage(headers map[string]string, body string) string {
	for key, value := range headers {
		if !strings.EqualFold(key, "Content-Type") {
			continue
		}
		low := strings.ToLower(value)
		switch {
		case strings.Contains(low, "json"):
			return "json"
		case strings.Contains(low, "xml"):
			return "xml"
		}
		return "text"
	}
	if json.Valid([]byte(body)) {
		return "json"
	}
	return ""
}

// ExportPostmanCollectionFileName Postman'in kendi dışa aktarma adını izler: "<ad>.postman_collection.json".
func ExportPostmanCollectionFileName(name string) string {
	return strings.TrimSuffix(ExportHTTPCollectionFileName(name), ".json") + ".postman_collection.json"
}
