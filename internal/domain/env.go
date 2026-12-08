package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	ReservedEnvironmentName = "custom"
	DefaultEnvironmentName  = "local"
	WorkspaceLibraryID      = "workspace"
)

var SeededEnvironmentNames = []string{DefaultEnvironmentName, "prod", "stage", "test"}

var (
	ErrInvalidEnvironment = errors.New("invalid environment")
	envNamePattern        = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	envKeyPattern         = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

type EnvironmentLibrary struct {
	Names      []string                     `json:"names"`
	Keys       []string                     `json:"keys"`
	SecretKeys []string                     `json:"secret_keys,omitempty"`
	Values     map[string]map[string]string `json:"values,omitempty"`
}

const RedactedSecret = "***"

func ValidEnvironmentName(name string) bool {
	return envNamePattern.MatchString(name) && name != ReservedEnvironmentName
}

func ValidEnvKey(key string) bool {
	return envKeyPattern.MatchString(key)
}

func DefaultEnvironmentNameIn(names []string) string {
	for _, name := range names {
		if name == DefaultEnvironmentName {
			return DefaultEnvironmentName
		}
	}
	if len(names) > 0 {
		return names[0]
	}
	return DefaultEnvironmentName
}

func EnsureSeededEnvironmentNames(names []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(names)+len(SeededEnvironmentNames))
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	for _, name := range SeededEnvironmentNames {
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return append([]string{}, SeededEnvironmentNames...)
	}
	return out
}

func NormalizeEnvironmentLibrary(lib EnvironmentLibrary) (EnvironmentLibrary, error) {
	seenNames := map[string]bool{}
	names := make([]string, 0, len(lib.Names))
	for _, raw := range lib.Names {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		if name == ReservedEnvironmentName {
			return EnvironmentLibrary{}, fmt.Errorf("%w: %q is reserved", ErrInvalidEnvironment, ReservedEnvironmentName)
		}
		if !ValidEnvironmentName(name) {
			return EnvironmentLibrary{}, fmt.Errorf("%w: invalid name %q", ErrInvalidEnvironment, raw)
		}
		if seenNames[name] {
			continue
		}
		seenNames[name] = true
		names = append(names, name)
	}
	if len(names) == 0 {
		return EnvironmentLibrary{}, fmt.Errorf("%w: at least one environment name is required", ErrInvalidEnvironment)
	}
	seenKeys := map[string]bool{}
	keys := make([]string, 0, len(lib.Keys))
	for _, raw := range lib.Keys {
		key := strings.TrimSpace(raw)
		if key == "" {
			continue
		}
		if !ValidEnvKey(key) {
			return EnvironmentLibrary{}, fmt.Errorf("%w: invalid key %q", ErrInvalidEnvironment, raw)
		}
		if seenKeys[key] {
			continue
		}
		seenKeys[key] = true
		keys = append(keys, key)
	}
	values := map[string]map[string]string{}
	for key, byEnv := range lib.Values {
		key = strings.TrimSpace(key)
		if !seenKeys[key] {
			continue
		}
		row := map[string]string{}
		for env, value := range byEnv {
			env = strings.ToLower(strings.TrimSpace(env))
			if !seenNames[env] {
				continue
			}
			row[env] = value
		}
		if len(row) > 0 {
			values[key] = row
		}
	}
	secretKeys := make([]string, 0, len(lib.SecretKeys))
	seenSecrets := map[string]bool{}
	for _, raw := range lib.SecretKeys {
		key := strings.TrimSpace(raw)
		if !seenKeys[key] || seenSecrets[key] {
			continue
		}
		seenSecrets[key] = true
		secretKeys = append(secretKeys, key)
	}
	return EnvironmentLibrary{Names: names, Keys: keys, SecretKeys: secretKeys, Values: values}, nil
}

func SecretKeySet(keys []string) map[string]bool {
	out := map[string]bool{}
	for _, key := range keys {
		out[key] = true
	}
	return out
}

func RedactEnvironmentLibrary(lib EnvironmentLibrary) EnvironmentLibrary {
	secrets := SecretKeySet(lib.SecretKeys)
	values := map[string]map[string]string{}
	for key, byEnv := range lib.Values {
		row := map[string]string{}
		for env, value := range byEnv {
			if secrets[key] && value != "" {
				row[env] = RedactedSecret
			} else {
				row[env] = value
			}
		}
		if len(row) > 0 {
			values[key] = row
		}
	}
	return EnvironmentLibrary{Names: append([]string{}, lib.Names...), Keys: append([]string{}, lib.Keys...), SecretKeys: append([]string{}, lib.SecretKeys...), Values: values}
}

func RestoreRedactedSecrets(stored, incoming EnvironmentLibrary) EnvironmentLibrary {
	secrets := SecretKeySet(incoming.SecretKeys)
	if len(secrets) == 0 {
		return incoming
	}
	values := map[string]map[string]string{}
	for key, byEnv := range incoming.Values {
		row := map[string]string{}
		for env, value := range byEnv {
			if secrets[key] && value == RedactedSecret {
				if storedRow := stored.Values[key]; storedRow != nil {
					if kept, ok := storedRow[env]; ok {
						row[env] = kept
						continue
					}
				}
			}
			row[env] = value
		}
		if len(row) > 0 {
			values[key] = row
		}
	}
	incoming.Values = values
	return incoming
}

func RedactSecretValues(text string, vars map[string]string, secretKeys []string) string {
	if text == "" || len(secretKeys) == 0 {
		return text
	}
	replacements := make([]string, 0, len(secretKeys))
	seen := map[string]bool{}
	for _, key := range secretKeys {
		value := vars[key]
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		replacements = append(replacements, value)
	}
	for i := 0; i < len(replacements); i++ {
		for j := i + 1; j < len(replacements); j++ {
			if len(replacements[j]) > len(replacements[i]) {
				replacements[i], replacements[j] = replacements[j], replacements[i]
			}
		}
	}
	out := text
	for _, value := range replacements {
		out = strings.ReplaceAll(out, value, RedactedSecret)
	}
	return out
}

func RedactHTTPResult(result *HTTPResult, vars map[string]string, secretKeys []string) {
	if result == nil || len(secretKeys) == 0 {
		return
	}
	result.URL = RedactSecretValues(result.URL, vars, secretKeys)
	result.Body = RedactSecretValues(result.Body, vars, secretKeys)
	result.Error = RedactSecretValues(result.Error, vars, secretKeys)
	result.ScriptLog = RedactSecretValues(result.ScriptLog, vars, secretKeys)
	if result.Headers == nil {
		return
	}
	headers := map[string]string{}
	for key, value := range result.Headers {
		headers[key] = RedactSecretValues(value, vars, secretKeys)
	}
	result.Headers = headers
}

// ApplyHTTPHookEnv copies changed hook env values into one environment profile.
// Existing secret_keys stay secret. New keys are stored in the clear.
func ApplyHTTPHookEnv(lib EnvironmentLibrary, envName string, before, after map[string]string) (EnvironmentLibrary, bool) {
	envName = strings.ToLower(strings.TrimSpace(envName))
	if !ValidEnvironmentName(envName) {
		return lib, false
	}
	writes := map[string]string{}
	for key, value := range after {
		key = strings.TrimSpace(key)
		if !ValidEnvKey(key) || before[key] == value {
			continue
		}
		writes[key] = value
	}
	if len(writes) == 0 {
		return lib, false
	}
	keys := append([]string{}, lib.Keys...)
	seen := map[string]bool{}
	for _, key := range keys {
		seen[key] = true
	}
	values := map[string]map[string]string{}
	for key, row := range lib.Values {
		copied := map[string]string{}
		for env, value := range row {
			copied[env] = value
		}
		values[key] = copied
	}
	for key, value := range writes {
		if !seen[key] {
			keys = append(keys, key)
			seen[key] = true
		}
		if values[key] == nil {
			values[key] = map[string]string{}
		}
		values[key][envName] = value
	}
	next := lib
	next.Names = append([]string{}, lib.Names...)
	next.Keys = keys
	next.SecretKeys = append([]string{}, lib.SecretKeys...)
	next.Values = values
	normalized, err := NormalizeEnvironmentLibrary(next)
	if err != nil {
		return lib, false
	}
	return normalized, true
}

func MemberEnvironmentName(stackEnv, pin string) string {
	if name := strings.TrimSpace(pin); name != "" {
		return name
	}
	if name := strings.TrimSpace(stackEnv); name != "" {
		return name
	}
	return DefaultEnvironmentName
}

func StackResolvedEnvironment(stackEnv string, members []StackMember) string {
	base := MemberEnvironmentName(stackEnv, "")
	for _, member := range members {
		if MemberEnvironmentName(stackEnv, member.Environment) != base {
			return ReservedEnvironmentName
		}
	}
	return base
}

func LayerValues(values map[string]map[string]string, envName string) map[string]string {
	out := map[string]string{}
	if values == nil {
		return out
	}
	for key, byEnv := range values {
		if byEnv == nil {
			continue
		}
		if value, ok := byEnv[envName]; ok {
			out[key] = value
		}
	}
	return out
}

func ResolveStackMemberEnv(lib EnvironmentLibrary, stackEnv string, stackExtras map[string]map[string]string, member StackMember, commandEnv map[string]string) map[string]string {
	name := MemberEnvironmentName(stackEnv, member.Environment)
	out := map[string]string{}
	for key, value := range commandEnv {
		out[key] = value
	}
	for key, value := range LayerValues(lib.Values, name) {
		out[key] = value
	}
	for key, value := range LayerValues(stackExtras, name) {
		out[key] = value
	}
	for key, value := range member.Env {
		out[key] = value
	}
	return out
}

func ApplyStackEnvironment(stack *Stack, name string) {
	if stack == nil {
		return
	}
	stack.Environment = strings.TrimSpace(name)
	for i := range stack.Members {
		stack.Members[i].Environment = ""
	}
}

func RemapDeletedEnvironment(stack *Stack, deleted, fallback string) {
	if stack == nil {
		return
	}
	if stack.Environment == deleted {
		stack.Environment = fallback
	}
	for i := range stack.Members {
		if stack.Members[i].Environment == deleted {
			stack.Members[i].Environment = ""
		}
	}
}

func NormalizeStackExtras(extras map[string]map[string]string, names []string) (map[string]map[string]string, error) {
	allowed := map[string]bool{}
	for _, name := range names {
		allowed[name] = true
	}
	out := map[string]map[string]string{}
	for key, byEnv := range extras {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if !ValidEnvKey(key) {
			return nil, fmt.Errorf("%w: invalid key %q", ErrInvalidEnvironment, key)
		}
		row := map[string]string{}
		for env, value := range byEnv {
			env = strings.ToLower(strings.TrimSpace(env))
			if env == "" {
				continue
			}
			if !allowed[env] {
				return nil, fmt.Errorf("%w: unknown environment %q", ErrInvalidEnvironment, env)
			}
			row[env] = value
		}
		if len(row) > 0 {
			out[key] = row
		}
	}
	return out, nil
}

func RestrictExtrasToNames(extras map[string]map[string]string, names []string) map[string]map[string]string {
	allowed := map[string]bool{}
	for _, name := range names {
		allowed[name] = true
	}
	out := map[string]map[string]string{}
	for key, byEnv := range extras {
		row := map[string]string{}
		for env, value := range byEnv {
			if allowed[env] {
				row[env] = value
			}
		}
		if len(row) > 0 {
			out[key] = row
		}
	}
	return out
}

// NormalizeImportedEnvKey keeps a Postman name when it is already a valid key.
// Other names are rewritten to a valid key and reported.
func NormalizeImportedEnvKey(raw string) (string, bool, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", false, fmt.Errorf("%w: empty key", ErrInvalidEnvironment)
	}
	if ValidEnvKey(key) {
		return key, false, nil
	}
	var b strings.Builder
	underscore := false
	for _, r := range key {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
			underscore = false
			continue
		}
		if !underscore {
			b.WriteByte('_')
			underscore = true
		}
	}
	normalized := strings.Trim(b.String(), " _.")
	if normalized == "" {
		return "", false, fmt.Errorf("%w: invalid key %q", ErrInvalidEnvironment, raw)
	}
	if normalized[0] >= '0' && normalized[0] <= '9' {
		normalized = "_" + normalized
	}
	if !ValidEnvKey(normalized) {
		return "", false, fmt.Errorf("%w: invalid key %q", ErrInvalidEnvironment, raw)
	}
	return normalized, true, nil
}

// PostmanEnvironmentColumn maps a Postman environment name onto a library column.
// LOCAL, PROD, STAGE, and TEST match those columns. A trailing -LOCAL, _PROD,
// or similar suffix does too, so HOT-CORE-LOCAL lands in local.
func PostmanEnvironmentColumn(name string) (string, string, error) {
	return resolvePostmanEnvironmentColumn(name, "")
}

func resolvePostmanEnvironmentColumn(name, override string) (string, string, error) {
	raw := strings.TrimSpace(name)
	if column := strings.ToLower(strings.TrimSpace(override)); column != "" {
		if !ValidEnvironmentName(column) {
			return "", "", fmt.Errorf("%w: column %q", ErrInvalidEnvironment, override)
		}
		note := ""
		if raw != "" && !strings.EqualFold(raw, column) {
			note = fmt.Sprintf("imported environment %q into column %q", raw, column)
		}
		return column, note, nil
	}
	if raw == "" {
		return "", "", fmt.Errorf("%w: environment name is required", ErrInvalidEnvironment)
	}
	if column, ok := environmentSuffixColumn(raw); ok {
		note := ""
		if !strings.EqualFold(raw, column) {
			note = fmt.Sprintf("mapped environment %q to column %q", raw, column)
		}
		return column, note, nil
	}
	column := strings.ToLower(raw)
	if ValidEnvironmentName(column) {
		return column, "", nil
	}
	var b strings.Builder
	dash := false
	for _, r := range column {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-':
			b.WriteRune(r)
			dash = false
		case r == ' ':
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	cleaned := strings.Trim(b.String(), "-_")
	if cleaned != "" && cleaned[0] >= '0' && cleaned[0] <= '9' {
		cleaned = "env-" + cleaned
	}
	if len(cleaned) > 32 {
		cleaned = strings.Trim(cleaned[:32], "-_")
	}
	if !ValidEnvironmentName(cleaned) {
		return "", "", fmt.Errorf("%w: environment name %q", ErrInvalidEnvironment, raw)
	}
	return cleaned, fmt.Sprintf("renamed environment %q to %q", raw, cleaned), nil
}

func environmentSuffixColumn(name string) (string, bool) {
	known := map[string]struct{}{"local": {}, "prod": {}, "stage": {}, "test": {}}
	if _, ok := known[strings.ToLower(strings.TrimSpace(name))]; ok {
		return strings.ToLower(strings.TrimSpace(name)), true
	}
	parts := strings.FieldsFunc(name, func(r rune) bool {
		return r == '-' || r == '_' || r == ' ' || r == '.'
	})
	if len(parts) < 2 {
		return "", false
	}
	last := strings.ToLower(parts[len(parts)-1])
	if _, ok := known[last]; ok {
		return last, true
	}
	return "", false
}

// ImportPostmanEnvironment merges one Postman environment file into a library column.
// LOCAL becomes local and PROD becomes prod. A name ending in -LOCAL, -PROD, -STAGE,
// or -TEST uses that column; column overrides the name. type=secret values, and names
// containing token, key, secret, or password, are marked secret_keys. Other columns stay.
func ImportPostmanEnvironment(lib EnvironmentLibrary, raw []byte, column string) (EnvironmentLibrary, []string, error) {
	var src struct {
		Name   string `json:"name"`
		Values []struct {
			Key     string `json:"key"`
			Value   string `json:"value"`
			Type    string `json:"type"`
			Enabled *bool  `json:"enabled"`
		} `json:"values"`
		ExportedUsing string `json:"_postman_exported_using"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &src); err != nil {
		return EnvironmentLibrary{}, nil, fmt.Errorf("%w: %v", ErrInvalidEnvironment, err)
	}
	column, renameNote, err := resolvePostmanEnvironmentColumn(src.Name, column)
	if err != nil {
		return EnvironmentLibrary{}, nil, err
	}
	var warnings []string
	if renameNote != "" {
		warnings = append(warnings, renameNote)
	}
	names := append([]string{}, lib.Names...)
	if !stringListHas(names, column) {
		names = append(names, column)
	}
	keys := append([]string{}, lib.Keys...)
	secretKeys := append([]string{}, lib.SecretKeys...)
	values := cloneEnvironmentValues(lib.Values)
	disabled := 0
	for _, item := range src.Values {
		if item.Enabled != nil && !*item.Enabled {
			disabled++
			continue
		}
		key, renamed, keyErr := NormalizeImportedEnvKey(item.Key)
		if keyErr != nil {
			warnings = append(warnings, fmt.Sprintf("skipped environment value %q", strings.TrimSpace(item.Key)))
			continue
		}
		if renamed {
			warnings = append(warnings, fmt.Sprintf("renamed environment key %q to %q", strings.TrimSpace(item.Key), key))
		}
		if !stringListHas(keys, key) {
			keys = append(keys, key)
		}
		trustType := src.ExportedUsing == postmanExportedByAgentShell
		if postmanValueIsSecret(item.Type, key, trustType) && !stringListHas(secretKeys, key) {
			secretKeys = append(secretKeys, key)
		}
		row := values[key]
		if row == nil {
			row = map[string]string{}
		}
		row[column] = item.Value
		values[key] = row
	}
	if disabled > 0 {
		warnings = append(warnings, fmt.Sprintf("skipped %d disabled environment values", disabled))
	}
	next, err := NormalizeEnvironmentLibrary(EnvironmentLibrary{Names: names, Keys: keys, SecretKeys: secretKeys, Values: values})
	if err != nil {
		return EnvironmentLibrary{}, warnings, err
	}
	return next, warnings, nil
}

func postmanValueIsSecret(kind, key string, trustType bool) bool {
	if strings.EqualFold(strings.TrimSpace(kind), "secret") {
		return true
	}
	if trustType {
		// AgentShell'in kendi dosyası: secret olmayanı adından tahmin etme.
		return false
	}
	name := strings.ToLower(key)
	return strings.Contains(name, "token") || strings.Contains(name, "key") || strings.Contains(name, "secret") || strings.Contains(name, "password")
}

// StoreImportedSecrets writes import-time credentials into one library column.
// A column that already holds a different value keeps it; the returned rename map
// tells the caller which {{KEY}} placeholders to retarget.
func StoreImportedSecrets(lib EnvironmentLibrary, profile string, secrets []HTTPImportSecret) (EnvironmentLibrary, map[string]string, []string, error) {
	profile = strings.ToLower(strings.TrimSpace(profile))
	if !ValidEnvironmentName(profile) {
		profile = DefaultEnvironmentName
	}
	if len(secrets) == 0 {
		return lib, nil, nil, nil
	}
	names := append([]string{}, lib.Names...)
	if !stringListHas(names, profile) {
		names = append(names, profile)
	}
	keys := append([]string{}, lib.Keys...)
	secretKeys := append([]string{}, lib.SecretKeys...)
	values := cloneEnvironmentValues(lib.Values)
	renames := map[string]string{}
	var warnings []string
	for _, secret := range secrets {
		target := secret.Key
		reused := false
		if existingKey := reuseSecretKey(values, keys, profile, secret.Key, secret.Value); existingKey != "" && existingKey != secret.Key {
			target = existingKey
			reused = true
			renames[secret.Key] = target
			warnings = append(warnings, fmt.Sprintf("reused %s for imported %s", target, secret.Key))
		}
		row := values[target]
		existing := ""
		if row != nil {
			existing = row[profile]
		}
		if existing != "" && existing != secret.Value {
			target = nextEnvironmentKey(keys, target)
			renames[secret.Key] = target
			warnings = append(warnings, fmt.Sprintf("stored imported %s as %s because %s already has a different value in %s", secret.Key, target, secret.Key, profile))
			row = values[target]
		} else if existing != secret.Value && !reused {
			warnings = append(warnings, fmt.Sprintf("stored %s as a secret in %s", target, profile))
		}
		if !stringListHas(keys, target) {
			keys = append(keys, target)
		}
		if !stringListHas(secretKeys, target) {
			secretKeys = append(secretKeys, target)
		}
		if row == nil {
			row = map[string]string{}
		}
		row[profile] = secret.Value
		values[target] = row
	}
	next, err := NormalizeEnvironmentLibrary(EnvironmentLibrary{Names: names, Keys: keys, SecretKeys: secretKeys, Values: values})
	if err != nil {
		return EnvironmentLibrary{}, nil, warnings, err
	}
	if len(renames) == 0 {
		renames = nil
	}
	return next, renames, warnings, nil
}

func reuseSecretKey(values map[string]map[string]string, order []string, profile, proposed, value string) string {
	if value == "" {
		return ""
	}
	seen := map[string]bool{}
	var keys []string
	for _, key := range order {
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	for key := range values {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	var matches []string
	for _, key := range keys {
		row := values[key]
		if row == nil {
			continue
		}
		cell := row[profile]
		if cell == value {
			matches = append(matches, key)
			continue
		}
		if cell != "" {
			continue
		}
		for _, other := range row {
			if other == value {
				matches = append(matches, key)
				break
			}
		}
	}
	for _, key := range matches {
		if key == proposed {
			return key
		}
	}
	proposedCompact := strings.ToLower(strings.ReplaceAll(proposed, "_", ""))
	best := ""
	for _, key := range matches {
		compact := strings.ToLower(strings.ReplaceAll(key, "_", ""))
		if compact != proposedCompact && !strings.Contains(compact, proposedCompact) && !strings.Contains(proposedCompact, compact) {
			continue
		}
		if best == "" || len(compact) > len(strings.ToLower(strings.ReplaceAll(best, "_", ""))) {
			best = key
		}
	}
	if best != "" {
		return best
	}
	if len(matches) == 1 {
		return matches[0]
	}
	return ""
}

func nextEnvironmentKey(keys []string, base string) string {
	for n := 2; n < 100; n++ {
		candidate := fmt.Sprintf("%s_%d", base, n)
		if !stringListHas(keys, candidate) {
			return candidate
		}
	}
	return base + "_IMPORT"
}

func cloneEnvironmentValues(in map[string]map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(in))
	for key, row := range in {
		copied := make(map[string]string, len(row))
		for name, value := range row {
			copied[name] = value
		}
		out[key] = copied
	}
	return out
}

func stringListHas(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func NormalizeStackEnvironment(name string, names []string) (string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return DefaultEnvironmentNameIn(names), nil
	}
	if name == ReservedEnvironmentName {
		return "", fmt.Errorf("%w: %q is reserved", ErrInvalidEnvironment, ReservedEnvironmentName)
	}
	for _, allowed := range names {
		if allowed == name {
			return name, nil
		}
	}
	return "", fmt.Errorf("%w: unknown environment %q", ErrInvalidEnvironment, name)
}
