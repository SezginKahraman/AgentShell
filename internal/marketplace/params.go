package marketplace

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maxParamValueLen = 4096

const secretAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// generateSecret URL ve kabuk için güvenli (yalnız harf ve rakam) rastgele bir gizli değer üretir.
func generateSecret(length int) (string, error) {
	out := make([]byte, length)
	limit := big.NewInt(int64(len(secretAlphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", err
		}
		out[i] = secretAlphabet[n.Int64()]
	}
	return string(out), nil
}

// compilePattern bir parametre desenini tüm değere uygulanacak biçimde derler.
func compilePattern(pattern string) (*regexp.Regexp, error) {
	return regexp.Compile("^(?:" + pattern + ")$")
}

// validateParamValue bir parametre değerini türüne göre denetler.
func validateParamValue(p Parameter, value string) error {
	if len(value) > maxParamValueLen {
		return fmt.Errorf("%w: %s en çok %d karakter olabilir", ErrBadParameter, p.Name, maxParamValueLen)
	}
	if strings.Contains(value, "\x00") || (!p.Multiline && strings.ContainsAny(value, "\n\r")) {
		return fmt.Errorf("%w: %s satır sonu ya da NUL içeremez", ErrBadParameter, p.Name)
	}
	if p.Pattern != "" && (p.Type == ParamString || p.Type == ParamPath) {
		if compiled, err := compilePattern(p.Pattern); err == nil && !compiled.MatchString(value) {
			return fmt.Errorf("%w: %s beklenen biçime uymuyor (desen: %s)", ErrBadParameter, p.Name, p.Pattern)
		}
	}
	switch p.Type {
	case ParamInt:
		if _, err := strconv.Atoi(value); err != nil {
			return fmt.Errorf("%w: %s tam sayı olmalı", ErrBadParameter, p.Name)
		}
	case ParamBool:
		if value != "true" && value != "false" {
			return fmt.Errorf("%w: %s true ya da false olmalı", ErrBadParameter, p.Name)
		}
	case ParamChoice:
		if !contains(p.Choices, value) {
			return fmt.Errorf("%w: %s şunlardan biri olmalı: %s", ErrBadParameter, p.Name, strings.Join(p.Choices, ", "))
		}
	case ParamPath:
		if !filepath.IsAbs(value) {
			return fmt.Errorf("%w: %s mutlak bir yol olmalı", ErrBadParameter, p.Name)
		}
	}
	return nil
}

func defaultText(v any) string {
	switch value := v.(type) {
	case nil:
		return ""
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// ResolvedParams çözülmüş parametre değerleridir: Values hepsini (gizliler dahil), Public gizli olmayanları, SecretNames gizlilerin adlarını taşır.
type ResolvedParams struct {
	Values      map[string]string
	Public      map[string]string
	SecretNames []string
}

// resolveParams istekteki (gizli olmayan) ve onaydaki (gizli) değerleri varsayılanlar, üretilen gizliler ve zorunluluklarla birleştirir. existing doluysa (parametre
// güncelleme) verilmeyen değerler oradan korunur ve üretim yapılmaz.
func resolveParams(pkg *Package, given, secrets, existing map[string]string) (ResolvedParams, error) {
	declared := map[string]Parameter{}
	for _, p := range pkg.Parameters {
		declared[p.Name] = p
	}
	for _, name := range sortedMapKeys(given) {
		p, ok := declared[name]
		switch {
		case !ok:
			return ResolvedParams{}, fmt.Errorf("%w: %q", ErrUnknownParameter, name)
		case p.Type == ParamSecret:
			return ResolvedParams{}, fmt.Errorf("%w: %s (gizli değer yalnız panelde girilir; istekte gönderme)", ErrSecretParameter, name)
		}
	}
	for _, name := range sortedMapKeys(secrets) {
		p, ok := declared[name]
		switch {
		case !ok:
			return ResolvedParams{}, fmt.Errorf("%w: %q", ErrUnknownParameter, name)
		case p.Type != ParamSecret:
			return ResolvedParams{}, fmt.Errorf("%w: %s gizli değil, parametre olarak ver", ErrBadParameter, name)
		}
	}
	out := ResolvedParams{Values: map[string]string{}, Public: map[string]string{}}
	var missing []string
	for _, p := range pkg.Parameters {
		var value string
		var have bool
		if v, ok := secrets[p.Name]; ok && p.Type == ParamSecret {
			value, have = v, true
		} else if v, ok := given[p.Name]; ok {
			value, have = v, true
		} else if v, ok := existing[p.Name]; ok {
			value, have = v, true
		} else if p.Default != nil {
			value, have = defaultText(p.Default), true
		} else if p.Type == ParamSecret && p.Generate {
			generated, err := generateSecret(p.SecretLength())
			if err != nil {
				return ResolvedParams{}, err
			}
			value, have = generated, true
		}
		if !have || (value == "" && p.IsRequired()) {
			if p.IsRequired() {
				missing = append(missing, p.Name)
				continue
			}
			value = ""
		}
		if value != "" {
			if err := validateParamValue(p, value); err != nil {
				return ResolvedParams{}, err
			}
		}
		out.Values[p.Name] = value
		if p.Type == ParamSecret {
			out.SecretNames = append(out.SecretNames, p.Name)
		} else {
			out.Public[p.Name] = value
		}
	}
	if len(missing) > 0 {
		return ResolvedParams{}, &MissingParametersError{Names: missing}
	}
	sort.Strings(out.SecretNames)
	return out, nil
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Output bir bağlantı çıktısıdır. Gizli çıktıların değeri ajanlara dönen yanıtlarda maskelidir (Secret true).
type Output struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

// renderOutputs bir uygulamanın bağlantı çıktılarını verilen değerlerle üretir. masked doluysa gizli parametre başvuruları MaskedValue ile yazılır. ports "servis:konteyner portu"
// anahtarlı yayınlanan ana makine portlarıdır. Dönen secret listesi gizli parametre içeren çıktıların adlarıdır.
func renderOutputs(app *AppCapability, params *ResolvedParams, ports map[string]int, masked bool) (map[string]string, []string, error) {
	values := params.Values
	if masked {
		values = map[string]string{}
		for k, v := range params.Values {
			values[k] = v
		}
		for _, name := range params.SecretNames {
			values[name] = MaskedValue
		}
	}
	secret := map[string]bool{}
	for _, name := range params.SecretNames {
		secret[name] = true
	}
	resolve := func(service string, containerPort int) (int, bool) {
		hostPort, ok := ports[fmt.Sprintf("%s:%d", service, containerPort)]
		return hostPort, ok
	}
	out := map[string]string{}
	var secretOutputs []string
	for _, key := range sortedStringKeys(app.Connection) {
		rendered, err := Render(app.Connection[key], values, resolve)
		if err != nil {
			return nil, nil, fmt.Errorf("bağlantı çıktısı %s: %v", key, err)
		}
		out[key] = rendered
		refs, _ := ExtractRefs(app.Connection[key])
		for _, ref := range refs {
			if !ref.Port && secret[ref.Name] {
				secretOutputs = append(secretOutputs, key)
				break
			}
		}
	}
	return out, secretOutputs, nil
}
