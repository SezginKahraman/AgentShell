package workitems

import (
	"encoding/json"
	"strconv"
	"strings"
)

// JiraStatus bir durumun adı ve ham durum kategorisinden (new, indeterminate, done) eşlenmiş kategorisidir (todo, in_progress, done).
type JiraStatus struct {
	Name     string
	Category string
}

// JiraParent bir issue'nun üst maddesidir (epik ya da alt görevin ebeveyni); Jira'nın ham REST biçiminden okunur.
type JiraParent struct {
	Key            string
	Summary        string
	Status         string
	StatusCategory string
	IssueType      string
}

// JiraIssue ajanın kendi jira_get_issue çağrısından okunan, tahtanın ihtiyaç duyduğu alanlardır. Başka hiçbir alan okunmaz:
// atanan, bildiren, oluşturan, izleyiciler, yorumlar ve görünürlük listeleri ayrıştırıcıya hiç girmez.
type JiraIssue struct {
	Key            string
	Summary        string
	Status         string
	StatusCategory string
	IssueType      string
	Parent         *JiraParent
}

// categoryOf Jira durum kategorisi anahtarını tahta kategorisine çevirir: new -> todo, indeterminate -> in_progress, done -> done.
func categoryOf(key string) string {
	switch key {
	case "new":
		return "todo"
	case "indeterminate":
		return "in_progress"
	case "done":
		return "done"
	}
	return ""
}

// jiraObject araç yanıtını bir JSON nesnesine açar. MCP yanıtı üç biçimde gelebilir (gerçek biçim canlı doğrulanana kadar hepsi kabul edilir):
// doğrudan nesne, JSON metni (string) ya da {"type":"text","text":...} blokları dizisi (isteğe bağlı {"content": [...]} sarmalayıcıyla).
// Metin JSON nesnesi değilse (düz metin, kesik JSON, hata cümlesi) nil döner.
func jiraObject(resp json.RawMessage) map[string]any {
	var v any
	if len(resp) == 0 || json.Unmarshal(resp, &v) != nil {
		return nil
	}
	return unwrap(v, 0)
}

func unwrap(v any, depth int) map[string]any {
	if depth > 3 {
		return nil
	}
	switch t := v.(type) {
	case map[string]any:
		if blocks, ok := t["content"].([]any); ok {
			return unwrap(blocks, depth+1)
		}
		return t
	case string:
		return objectFromText(t)
	case []any:
		for _, item := range t {
			if block, ok := item.(map[string]any); ok {
				if text, ok := block["text"].(string); ok {
					if obj := objectFromText(text); obj != nil {
						return obj
					}
				}
			}
		}
	}
	return nil
}

func objectFromText(text string) map[string]any {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "{") {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal([]byte(text), &obj) != nil {
		return nil
	}
	return obj
}

func text(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

// statusOf durumu hem düz metin ("Done") hem nesne ({"name", "statusCategory": {"key"}}) olarak okur.
func statusOf(v any) (name, category string) {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t), ""
	case map[string]any:
		if cat, ok := t["statusCategory"].(map[string]any); ok {
			category = categoryOf(text(cat, "key"))
		}
		return text(t, "name"), category
	}
	return "", ""
}

// typeOf issue türünü düz metin ya da {"name"} nesnesi olarak okur.
func typeOf(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case map[string]any:
		return text(t, "name")
	}
	return ""
}

// ParseJiraIssue bir jira_get_issue yanıtından anahtar, özet, durum, tür ve üst maddeyi okur; yanıt bir issue değilse (düz metin,
// kesik JSON, {"error": ...}, anahtarsız nesne) ok false döner ve hiçbir şey okunmaz.
func ParseJiraIssue(resp json.RawMessage) (JiraIssue, bool) {
	obj := jiraObject(resp)
	if obj == nil {
		return JiraIssue{}, false
	}
	if _, failed := obj["error"]; failed {
		return JiraIssue{}, false
	}
	key := text(obj, "key")
	if key == "" {
		return JiraIssue{}, false
	}
	issue := JiraIssue{Key: key}
	fields, _ := obj["fields"].(map[string]any)
	issue.Summary = text(fields, "summary")
	issue.Status, issue.StatusCategory = statusOf(fields["status"])
	issue.IssueType = typeOf(fields["issuetype"])
	if parent, ok := fields["parent"].(map[string]any); ok && text(parent, "key") != "" {
		p := &JiraParent{Key: text(parent, "key")}
		pf, _ := parent["fields"].(map[string]any)
		p.Summary = text(pf, "summary")
		p.Status, p.StatusCategory = statusOf(pf["status"])
		p.IssueType = typeOf(pf["issuetype"])
		issue.Parent = p
	}
	return issue, true
}

// ParseJiraSearchTypes bir jira_search yanıtındaki işlerin yalnız anahtarını ve türünü okur; tür istenmemiş ya da yanıt anlaşılmamışsa boş döner.
func ParseJiraSearchTypes(resp json.RawMessage) map[string]string {
	out := map[string]string{}
	list, _ := jiraObject(resp)["issues"].([]any)
	for _, item := range list {
		issue, _ := item.(map[string]any)
		fields, _ := issue["fields"].(map[string]any)
		issueType := typeOf(issue["issuetype"])
		if issueType == "" {
			issueType = typeOf(fields["issuetype"])
		}
		if key := text(issue, "key"); key != "" && issueType != "" {
			out[key] = issueType
		}
	}
	return out
}

// ParseJiraTransitions bir jira_get_transitions yanıtından geçiş kimliği -> hedef durum eşlemesini çıkarır; yanıt anlaşılmazsa boş eşleme.
func ParseJiraTransitions(resp json.RawMessage) map[string]JiraStatus {
	out := map[string]JiraStatus{}
	obj := jiraObject(resp)
	if obj == nil {
		return out
	}
	list, _ := obj["transitions"].([]any)
	for _, item := range list {
		t, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := ""
		switch v := t["id"].(type) {
		case string:
			id = strings.TrimSpace(v)
		case float64:
			id = strconv.FormatInt(int64(v), 10)
		}
		to, _ := t["to"].(map[string]any)
		if id == "" || text(to, "name") == "" {
			continue
		}
		_, category := statusOf(to)
		out[id] = JiraStatus{Name: text(to, "name"), Category: category}
	}
	return out
}
