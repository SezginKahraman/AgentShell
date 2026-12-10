package marketplace

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Şablon biçimleri yalnız ikidir: ${NAME} / ${NAME:-varsayılan} (parametre) ve ${port:<servis>:<konteyner portu>} (yayınlanan ana makine portu).
var (
	templatePattern = regexp.MustCompile(`\$\{([^}]*)\}`)
	paramRefPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?::-(.*))?$`)
	portRefPattern  = regexp.MustCompile(`^port:([a-z0-9][a-z0-9_.-]*):([0-9]+)$`)
)

// Ref bir şablon başvurusudur.
type Ref struct {
	Raw        string
	Port       bool   // ${port:svc:port} ise doğru
	Name       string // parametre adı
	Default    string
	HasDefault bool
	Service    string
	ContainerP int
}

// ParseRef ${...} içindeki metni (süslü parantezler olmadan) ayrıştırır; bilinen iki biçimden biri değilse hata döner.
func ParseRef(inner string) (Ref, error) {
	if m := portRefPattern.FindStringSubmatch(inner); m != nil {
		port, _ := strconv.Atoi(m[2])
		if port < 1 || port > 65535 {
			return Ref{}, fmt.Errorf("port 1-65535 arasında olmalı: ${%s}", inner)
		}
		return Ref{Raw: "${" + inner + "}", Port: true, Service: m[1], ContainerP: port}, nil
	}
	if strings.HasPrefix(inner, "port:") {
		return Ref{}, fmt.Errorf("${%s} geçersiz: ${port:<servis>:<port>} biçiminde olmalı", inner)
	}
	if m := paramRefPattern.FindStringSubmatch(inner); m != nil {
		ref := Ref{Raw: "${" + inner + "}", Name: m[1]}
		if strings.Contains(inner, ":-") {
			ref.HasDefault, ref.Default = true, m[2]
		}
		return ref, nil
	}
	return Ref{}, fmt.Errorf("${%s} geçersiz: yalnız ${AD}, ${AD:-varsayılan} ve ${port:<servis>:<port>} biçimleri vardır", inner)
}

// ExtractRefs bir metindeki tüm başvuruları sırayla döner; geçersiz biçim ilk hatayla birlikte bildirilir.
func ExtractRefs(text string) ([]Ref, []error) {
	var refs []Ref
	var errs []error
	for _, m := range templatePattern.FindAllStringSubmatch(text, -1) {
		ref, err := ParseRef(m[1])
		if err != nil {
			errs = append(errs, err)
			continue
		}
		refs = append(refs, ref)
	}
	return refs, errs
}

// Render şablonu verilen parametre değerleri ve port çözücüyle doldurur. Tanımsız parametre varsayılanı yoksa hatadır; port çözülemezse hatadır.
func Render(text string, params map[string]string, port func(service string, containerPort int) (int, bool)) (string, error) {
	var firstErr error
	out := templatePattern.ReplaceAllStringFunc(text, func(match string) string {
		ref, err := ParseRef(match[2 : len(match)-1])
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return match
		}
		if ref.Port {
			if port != nil {
				if hostPort, ok := port(ref.Service, ref.ContainerP); ok {
					return strconv.Itoa(hostPort)
				}
			}
			if firstErr == nil {
				firstErr = fmt.Errorf("%s çözülemedi: %s servisinin %d portu yayınlanmamış", ref.Raw, ref.Service, ref.ContainerP)
			}
			return match
		}
		if value, ok := params[ref.Name]; ok && (value != "" || !ref.HasDefault) {
			return value
		}
		if ref.HasDefault {
			return ref.Default
		}
		if firstErr == nil {
			firstErr = fmt.Errorf("%s için değer yok", ref.Raw)
		}
		return match
	})
	return out, firstErr
}
