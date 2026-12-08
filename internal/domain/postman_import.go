package domain

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

type postmanWalk struct {
	auth                *postmanAuth
	requests            []HTTPRequestDocument
	droppedPre          int
	droppedTest         int
	droppedDescriptions int
	droppedVariables    int
	skippedFiles        int
	examples            int
	exampleBodies       int
	graphql             int
	basicPlaceholders   int
	unsupportedAuth     map[string]int
}

func (w *postmanWalk) noteVariables(n int) {
	if n > 0 {
		w.droppedVariables += n
	}
}

func (w *postmanWalk) noteEvents(events []postmanEvent) {
	for _, event := range events {
		if !postmanScriptPresent(event) {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(event.Listen)) {
		case "prerequest":
			w.droppedPre++
		case "test":
			w.droppedTest++
		}
	}
}

func postmanScriptPresent(event postmanEvent) bool {
	raw := bytes.TrimSpace(event.Script.Exec)
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "[]" || string(raw) == `""` {
		return false
	}
	return true
}

func (w *postmanWalk) items(items []postmanItem, path []string) {
	for _, item := range items {
		if item.Disabled {
			continue
		}
		w.noteVariables(len(item.Variable))
		w.noteEvents(item.Event)
		name := strings.TrimSpace(item.Name)
		next := path
		if name != "" {
			next = append(append([]string{}, path...), name)
		}
		inherited := w.auth
		if item.Auth != nil && strings.TrimSpace(item.Auth.Type) != "" {
			if strings.EqualFold(strings.TrimSpace(item.Auth.Type), "noauth") {
				inherited = nil
			} else {
				inherited = item.Auth
			}
		}
		if len(item.Item) > 0 {
			if postmanDescription(item.Description) != "" {
				w.droppedDescriptions++
			}
			previous := w.auth
			w.auth = inherited
			w.items(item.Item, next)
			w.auth = previous
			continue
		}
		if len(item.Request) == 0 || string(item.Request) == "null" {
			continue
		}
		if postmanDescription(item.Description) != "" {
			w.droppedDescriptions++
		}
		req, ok := w.request(item, strings.Join(next, " / "), inherited)
		if ok {
			w.requests = append(w.requests, req)
		}
	}
}

func (w *postmanWalk) request(item postmanItem, name string, inherited *postmanAuth) (HTTPRequestDocument, bool) {
	if name == "" {
		name = "Imported request"
	}
	if len(item.Request) > 0 && item.Request[0] == '"' {
		var rawURL string
		if err := json.Unmarshal(item.Request, &rawURL); err != nil {
			return HTTPRequestDocument{}, false
		}
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			return HTTPRequestDocument{}, false
		}
		headers := map[string]string{}
		rawURL = w.applyAuth(headers, rawURL, inherited)
		req := HTTPRequestDocument{Name: name, Method: "GET", URL: rawURL, Headers: emptyToNil(headers)}
		w.attachExamples(&req, item.Response)
		return req, true
	}
	var src postmanRequest
	if err := json.Unmarshal(item.Request, &src); err != nil {
		return HTTPRequestDocument{}, false
	}
	rawURL := postmanURLString(src.URL)
	if rawURL == "" {
		return HTTPRequestDocument{}, false
	}
	method, err := NormalizeHTTPMethod(src.Method)
	if err != nil {
		return HTTPRequestDocument{}, false
	}
	headers := map[string]string{}
	for _, header := range src.Header {
		if header.Disabled || strings.TrimSpace(header.Key) == "" {
			continue
		}
		headers[header.Key] = header.Value
	}
	body, contentType, skipped, graphql := postmanBodyParts(src.Body)
	w.skippedFiles += skipped
	if graphql {
		w.graphql++
	}
	if item.AgentShell == nil {
		setHeaderIfAbsent(headers, "Content-Type", contentType)
	}
	auth := inherited
	if src.Auth != nil && strings.TrimSpace(src.Auth.Type) != "" {
		if strings.EqualFold(strings.TrimSpace(src.Auth.Type), "noauth") {
			auth = nil
		} else {
			auth = src.Auth
		}
	}
	rawURL = w.applyAuth(headers, rawURL, auth)
	req := HTTPRequestDocument{
		Name:    name,
		Method:  method,
		URL:     rawURL,
		Headers: emptyToNil(headers),
		Body:    body,
	}
	if ext := item.AgentShell; ext != nil {
		// Example'lar Postman kullanıcısı için yazıldı; template'ler, scriptler ve timeout buradan gelir.
		req.TimeoutMS = ext.TimeoutMS
		req.PreScript = ext.PreScript
		req.PostScript = ext.PostScript
		req.ActiveBodyID = ext.ActiveBodyID
		req.BodyTemplates = cloneHTTPBodyTemplates(ext.BodyTemplates)
		return req, true
	}
	w.attachExamples(&req, item.Response)
	return req, true
}

func (w *postmanWalk) applyAuth(headers map[string]string, rawURL string, auth *postmanAuth) string {
	next, note := applyPostmanAuth(headers, rawURL, auth)
	switch {
	case note == "basic-placeholder":
		w.basicPlaceholders++
	case strings.HasPrefix(note, "unsupported:"):
		kind := strings.TrimPrefix(note, "unsupported:")
		if w.unsupportedAuth == nil {
			w.unsupportedAuth = map[string]int{}
		}
		w.unsupportedAuth[kind]++
	}
	return next
}

func (w *postmanWalk) attachExamples(req *HTTPRequestDocument, examples []postmanExample) {
	if len(examples) == 0 {
		return
	}
	w.examples += len(examples)
	for _, example := range examples {
		body := exampleRequestBody(example.OriginalRequest)
		if strings.TrimSpace(body) == "" || body == req.Body {
			continue
		}
		if addBodyTemplate(req, exampleName(example.Name), body) {
			w.exampleBodies++
		}
	}
}

func (w *postmanWalk) warnings() []string {
	var out []string
	if w.droppedPre > 0 {
		out = append(out, fmt.Sprintf("dropped %d pre-request scripts; AgentShell hooks are Go, not Postman JavaScript", w.droppedPre))
	}
	if w.droppedTest > 0 {
		out = append(out, fmt.Sprintf("dropped %d test scripts", w.droppedTest))
	}
	if w.droppedDescriptions > 0 {
		out = append(out, fmt.Sprintf("dropped %d request descriptions", w.droppedDescriptions))
	}
	if w.droppedVariables > 0 {
		out = append(out, fmt.Sprintf("dropped %d collection or folder variables", w.droppedVariables))
	}
	if w.examples > 0 {
		out = append(out, fmt.Sprintf("dropped %d saved example responses; %d example request bodies were kept as body templates", w.examples, w.exampleBodies))
	}
	if w.skippedFiles > 0 {
		out = append(out, fmt.Sprintf("skipped %d file fields; form bodies were saved as application/x-www-form-urlencoded", w.skippedFiles))
	}
	if w.graphql > 0 {
		out = append(out, fmt.Sprintf("imported %d GraphQL requests as raw body text", w.graphql))
	}
	if w.basicPlaceholders > 0 {
		out = append(out, fmt.Sprintf("dropped %d basic auth entries that contain placeholders", w.basicPlaceholders))
	}
	if len(w.unsupportedAuth) > 0 {
		kinds := make([]string, 0, len(w.unsupportedAuth))
		for kind := range w.unsupportedAuth {
			kinds = append(kinds, kind)
		}
		sort.Strings(kinds)
		for _, kind := range kinds {
			out = append(out, fmt.Sprintf("dropped %d %s auth entries", w.unsupportedAuth[kind], kind))
		}
	}
	return out
}

func applyPostmanAuth(headers map[string]string, rawURL string, auth *postmanAuth) (string, string) {
	if auth == nil {
		return rawURL, ""
	}
	switch strings.ToLower(strings.TrimSpace(auth.Type)) {
	case "", "noauth":
		return rawURL, ""
	case "bearer":
		if token := postmanAuthValue(auth.Bearer, "token"); token != "" {
			headers["Authorization"] = "Bearer " + token
		}
	case "apikey":
		key := postmanAuthValue(auth.Apikey, "key")
		value := postmanAuthValue(auth.Apikey, "value")
		if key == "" || value == "" {
			return rawURL, ""
		}
		if strings.EqualFold(postmanAuthValue(auth.Apikey, "in"), "query") {
			return appendQueryToken(rawURL, key, value), ""
		}
		headers[key] = value
	case "basic":
		user := postmanAuthValue(auth.Basic, "username")
		pass := postmanAuthValue(auth.Basic, "password")
		if user == "" && pass == "" {
			return rawURL, ""
		}
		if strings.Contains(user, "{{") || strings.Contains(pass, "{{") {
			return rawURL, "basic-placeholder"
		}
		headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	case "oauth2":
		token := postmanAuthValue(auth.Oauth2, "accessToken")
		if token == "" {
			token = postmanAuthValue(auth.Oauth2, "access_token")
		}
		if token == "" {
			return rawURL, ""
		}
		if strings.EqualFold(postmanAuthValue(auth.Oauth2, "addTokenTo"), "query") {
			return appendQueryToken(rawURL, "access_token", token), ""
		}
		prefix := postmanAuthValue(auth.Oauth2, "headerPrefix")
		if strings.TrimSpace(prefix) == "" {
			prefix = "Bearer"
		}
		headers["Authorization"] = strings.TrimSpace(prefix + " " + token)
	default:
		return rawURL, "unsupported:" + strings.ToLower(strings.TrimSpace(auth.Type))
	}
	return rawURL, ""
}

func postmanBodyParts(body *postmanBody) (text, contentType string, skippedFiles int, graphql bool) {
	if body == nil {
		return "", "", 0, false
	}
	switch body.Mode {
	case "", "raw":
		if body.Options != nil && strings.EqualFold(strings.TrimSpace(body.Options.Raw.Language), "json") {
			return body.Raw, "application/json", 0, false
		}
		return body.Raw, "", 0, false
	case "urlencoded":
		text, skippedFiles = encodePostmanFields(body.URLEncoded, false)
		return text, "application/x-www-form-urlencoded", skippedFiles, false
	case "formdata":
		text, skippedFiles = encodePostmanFields(body.FormData, true)
		return text, "application/x-www-form-urlencoded", skippedFiles, false
	case "graphql":
		return body.Raw, "", 0, true
	default:
		return body.Raw, "", 0, false
	}
}

func encodePostmanFields(fields []postmanFormField, skipFiles bool) (string, int) {
	parts := make([]string, 0, len(fields))
	skipped := 0
	for _, field := range fields {
		if field.Disabled || strings.TrimSpace(field.Key) == "" {
			continue
		}
		if skipFiles && strings.EqualFold(field.Type, "file") {
			skipped++
			continue
		}
		parts = append(parts, queryToken(field.Key)+"="+queryToken(field.Value))
	}
	return strings.Join(parts, "&"), skipped
}

func queryToken(value string) string {
	if strings.Contains(value, "{{") {
		return value
	}
	return url.QueryEscape(value)
}

func appendQueryToken(rawURL, key, value string) string {
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return rawURL + sep + queryToken(key) + "=" + queryToken(value)
}

func setHeaderIfAbsent(headers map[string]string, name, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	for key := range headers {
		if strings.EqualFold(key, name) {
			return
		}
	}
	headers[name] = value
}

func exampleRequestBody(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var src postmanRequest
	if err := json.Unmarshal(raw, &src); err != nil {
		return ""
	}
	text, _, _, _ := postmanBodyParts(src.Body)
	return text
}

func exampleName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "Example"
	}
	return name
}

func addBodyTemplate(req *HTTPRequestDocument, name, body string) bool {
	if strings.TrimSpace(body) == "" || body == req.Body {
		return false
	}
	for _, item := range req.BodyTemplates {
		if item.Body == body {
			return false
		}
	}
	if len(req.BodyTemplates) == 0 {
		leaf := requestLeaf(req.Name)
		req.BodyTemplates = []HTTPBodyTemplate{{ID: DefaultHTTPBodyTemplateID, Name: leaf, Body: req.Body}}
		req.ActiveBodyID = DefaultHTTPBodyTemplateID
	}
	if len(req.BodyTemplates) >= MaxHTTPBodyTemplates {
		return false
	}
	req.BodyTemplates = append(req.BodyTemplates, HTTPBodyTemplate{
		ID:   nextTemplateID(req.BodyTemplates, slug(name)),
		Name: name,
		Body: body,
	})
	return true
}

func finalizeHTTPImport(doc HTTPCollectionDocument, warnings []string) HTTPCollectionImport {
	out := finalizeHTTPImportWithoutMerge(doc, warnings)
	requests, notes := mergeBodyVariants(out.Document.Requests)
	out.Document.Requests = requests
	out.Warnings = append(out.Warnings, notes...)
	return out
}

func finalizeHTTPImportWithoutMerge(doc HTTPCollectionDocument, warnings []string) HTTPCollectionImport {
	var secrets []HTTPImportSecret
	for i := range doc.Requests {
		liftRequestSecrets(&doc.Requests[i], &secrets)
	}
	return HTTPCollectionImport{Document: doc, Warnings: append([]string{}, warnings...), Secrets: secrets}
}

func liftRequestSecrets(req *HTTPRequestDocument, secrets *[]HTTPImportSecret) {
	for key, value := range req.Headers {
		if !isAPIKeyHeader(key) || !literalSecret(value) {
			continue
		}
		envKey := rememberSecret(secrets, "API_KEY", value)
		if envKey != "" {
			req.Headers[key] = "{{" + envKey + "}}"
		}
	}
	req.Body = liftBodySecrets(req.Body, secrets)
	for i := range req.BodyTemplates {
		req.BodyTemplates[i].Body = liftBodySecrets(req.BodyTemplates[i].Body, secrets)
	}
	if req.ActiveBodyID == "" {
		return
	}
	for _, item := range req.BodyTemplates {
		if item.ID == req.ActiveBodyID {
			req.Body = item.Body
			return
		}
	}
}

func isAPIKeyHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "apikey", "api_key", "api-key", "x-api-key", "x-apikey":
		return true
	default:
		return false
	}
}

func literalSecret(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && !strings.Contains(value, "{{")
}

func rememberSecret(secrets *[]HTTPImportSecret, key, value string) string {
	if !ValidEnvKey(key) {
		return ""
	}
	for n := 0; n < 20; n++ {
		candidate := key
		if n > 0 {
			candidate = fmt.Sprintf("%s_%d", key, n+1)
		}
		seen := false
		for _, item := range *secrets {
			if item.Key != candidate {
				continue
			}
			seen = true
			if item.Value == value {
				return candidate
			}
			break
		}
		if !seen {
			*secrets = append(*secrets, HTTPImportSecret{Key: candidate, Value: value})
			return candidate
		}
	}
	return ""
}

func liftBodySecrets(body string, secrets *[]HTTPImportSecret) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return body
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return liftJSONSecrets(body, secrets)
	}
	return liftFormSecrets(body, secrets)
}

func liftJSONSecrets(body string, secrets *[]HTTPImportSecret) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return body
	}
	var parsed any
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		return body
	}
	if !rewriteSecretFields(&parsed, secrets) {
		return body
	}
	encoded, err := json.Marshal(parsed)
	if err != nil {
		return body
	}
	return string(encoded)
}

func liftFormSecrets(body string, secrets *[]HTTPImportSecret) string {
	if !strings.Contains(body, "=") {
		return body
	}
	parts := strings.Split(body, "&")
	changed := false
	for i, part := range parts {
		rawKey, rawValue, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key, err := url.QueryUnescape(rawKey)
		if err != nil {
			continue
		}
		value, err := url.QueryUnescape(rawValue)
		if err != nil {
			continue
		}
		envKey, lift := secretFieldKey(key, value)
		if !lift {
			continue
		}
		assigned := rememberSecret(secrets, envKey, value)
		if assigned == "" {
			continue
		}
		parts[i] = queryToken(key) + "={{" + assigned + "}}"
		changed = true
	}
	if !changed {
		return body
	}
	return strings.Join(parts, "&")
}

func rewriteSecretFields(node *any, secrets *[]HTTPImportSecret) bool {
	changed := false
	switch value := (*node).(type) {
	case map[string]any:
		for key, child := range value {
			if text, ok := child.(string); ok {
				if envKey, lift := secretFieldKey(key, text); lift {
					assigned := rememberSecret(secrets, envKey, text)
					if assigned != "" {
						value[key] = "{{" + assigned + "}}"
						changed = true
					}
					continue
				}
			}
			next := child
			if rewriteSecretFields(&next, secrets) {
				value[key] = next
				changed = true
			}
		}
	case []any:
		for i := range value {
			next := value[i]
			if rewriteSecretFields(&next, secrets) {
				value[i] = next
				changed = true
			}
		}
	}
	return changed
}

func secretFieldKey(key, value string) (string, bool) {
	if !literalSecret(value) {
		return "", false
	}
	switch compactSecretField(key) {
	case "password":
		return "PASSWORD", true
	case "clientsecret":
		return "CLIENT_SECRET", true
	case "apikey":
		return "API_KEY", true
	case "username":
		if looksLikeEmail(value) {
			return "USERNAME", true
		}
	case "email", "useremail", "mail":
		if looksLikeEmail(value) {
			return "EMAIL", true
		}
	}
	return "", false
}

func compactSecretField(key string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.TrimSpace(key)))
}

func looksLikeEmail(value string) bool {
	at := strings.IndexByte(value, '@')
	if at <= 0 || at != strings.LastIndexByte(value, '@') {
		return false
	}
	domain := value[at+1:]
	return domain != "" && strings.Contains(domain, ".") && !strings.ContainsAny(value, " \t\r\n")
}

func mergeBodyVariants(reqs []HTTPRequestDocument) ([]HTTPRequestDocument, []string) {
	type variantGroup struct {
		req   HTTPRequestDocument
		names []string
	}
	var order []*variantGroup
	index := map[string]*variantGroup{}
	merged := 0
	var warnings []string
	for _, req := range reqs {
		key := variantKey(req)
		group := index[key]
		if group == nil {
			group = &variantGroup{req: req, names: []string{req.Name}}
			index[key] = group
			order = append(order, group)
			continue
		}
		if containsBody(group.req, req.Body) {
			warnings = append(warnings, fmt.Sprintf("skipped duplicate request %q", req.Name))
			continue
		}
		if len(group.req.BodyTemplates) == 0 {
			ensurePrimaryTemplate(&group.req)
		}
		if len(group.req.BodyTemplates) >= MaxHTTPBodyTemplates {
			warnings = append(warnings, fmt.Sprintf("kept %q separate because a matching request already has %d body templates", req.Name, MaxHTTPBodyTemplates))
			copied := req
			order = append(order, &variantGroup{req: copied, names: []string{req.Name}})
			continue
		}
		leaf := requestLeaf(req.Name)
		group.req.BodyTemplates = append(group.req.BodyTemplates, HTTPBodyTemplate{
			ID:   nextTemplateID(group.req.BodyTemplates, slug(leaf)),
			Name: leaf,
			Body: req.Body,
		})
		group.names = append(group.names, req.Name)
		merged++
	}
	if merged > 0 {
		warnings = append(warnings, fmt.Sprintf("merged %d requests that differ only by body into body templates", merged))
	}
	out := make([]HTTPRequestDocument, 0, len(order))
	for _, group := range order {
		if len(group.names) > 1 {
			if prefix, _, ok := sharedRequestPrefix(group.names); ok {
				group.req.Name = prefix
			}
		}
		out = append(out, group.req)
	}
	return out, warnings
}

func variantKey(req HTTPRequestDocument) string {
	var b strings.Builder
	b.WriteString(strings.ToUpper(strings.TrimSpace(req.Method)))
	b.WriteByte('\n')
	b.WriteString(strings.TrimSpace(req.URL))
	b.WriteByte('\n')
	keys := make([]string, 0, len(req.Headers))
	folded := map[string]string{}
	for key, value := range req.Headers {
		low := strings.ToLower(strings.TrimSpace(key))
		keys = append(keys, low)
		folded[low] = value
	}
	sort.Strings(keys)
	for _, key := range keys {
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(folded[key])
		b.WriteByte('\n')
	}
	return b.String()
}

func containsBody(req HTTPRequestDocument, body string) bool {
	if req.Body == body {
		return true
	}
	for _, item := range req.BodyTemplates {
		if item.Body == body {
			return true
		}
	}
	return false
}

func ensurePrimaryTemplate(req *HTTPRequestDocument) {
	if len(req.BodyTemplates) > 0 {
		return
	}
	req.BodyTemplates = []HTTPBodyTemplate{{
		ID:   DefaultHTTPBodyTemplateID,
		Name: requestLeaf(req.Name),
		Body: req.Body,
	}}
	req.ActiveBodyID = DefaultHTTPBodyTemplateID
}

func requestLeaf(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, " / "); i >= 0 {
		leaf := strings.TrimSpace(name[i+3:])
		if leaf != "" {
			return leaf
		}
	}
	if name == "" {
		return DefaultHTTPBodyTemplateName
	}
	return name
}

func sharedRequestPrefix(names []string) (string, []string, bool) {
	parts := make([][]string, len(names))
	for i, name := range names {
		parts[i] = strings.Split(name, " / ")
		if len(parts[i]) < 2 {
			return "", nil, false
		}
	}
	prefix := parts[0][:len(parts[0])-1]
	for _, item := range parts[1:] {
		if len(item) != len(parts[0]) {
			return "", nil, false
		}
		for i := range prefix {
			if item[i] != prefix[i] {
				return "", nil, false
			}
		}
	}
	leaves := make([]string, len(parts))
	for i, item := range parts {
		leaves[i] = item[len(item)-1]
	}
	return strings.Join(prefix, " / "), leaves, true
}

func slug(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	dash := false
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "body"
	}
	return out
}

func nextTemplateID(templates []HTTPBodyTemplate, base string) string {
	used := map[string]bool{}
	for _, item := range templates {
		used[item.ID] = true
	}
	if base == "" || base == DefaultHTTPBodyTemplateID {
		base = "body"
	}
	if !used[base] {
		return base
	}
	for n := 2; ; n++ {
		id := fmt.Sprintf("%s-%d", base, n)
		if !used[id] {
			return id
		}
	}
}

// RewriteImportPlaceholders retargets {{KEY}} after a secret name collision.
func RewriteImportPlaceholders(doc *HTTPCollectionDocument, rename map[string]string) {
	if doc == nil || len(rename) == 0 {
		return
	}
	for i := range doc.Requests {
		req := &doc.Requests[i]
		req.URL = rewritePlaceholders(req.URL, rename)
		req.Body = rewritePlaceholders(req.Body, rename)
		for key, value := range req.Headers {
			req.Headers[key] = rewritePlaceholders(value, rename)
		}
		for j := range req.BodyTemplates {
			req.BodyTemplates[j].Body = rewritePlaceholders(req.BodyTemplates[j].Body, rename)
		}
	}
}

func rewritePlaceholders(value string, rename map[string]string) string {
	return httpPlaceholderPattern.ReplaceAllStringFunc(value, func(match string) string {
		sub := httpPlaceholderPattern.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		if next, ok := rename[sub[1]]; ok {
			return "{{" + next + "}}"
		}
		return match
	})
}
