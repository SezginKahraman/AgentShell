package marketplace

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
)

// MCP bağlayıcı kaydının üretimi (onayda ve parametre güncellemesinde). Komut, argümanlar ve adres tam çözülür (gizli parametre içeremez; doğrulayıcı bunu zaten reddeder). Başlık, ortam ve
// denetim argümanlarında gizli olmayan başvurular değerleriyle yerine konur; gizli başvurular ${AD} olarak KALIR ve her bağlantıda örneğin .env dosyasından doldurulur. Saklanan metinde
// gerçek "$" işareti "$$" yazılır, böylece parametre değeri içindeki "${...}" metni bir başvuru gibi yeniden açılamaz.

// encodeStored bir şablonu kayıt biçimine çevirir (yukarıdaki kurallarla).
func encodeStored(text string, values map[string]string, secret map[string]bool) (string, error) {
	escape := func(s string) string { return strings.ReplaceAll(s, "$", "$$") }
	var b strings.Builder
	last := 0
	for _, loc := range templatePattern.FindAllStringSubmatchIndex(text, -1) {
		b.WriteString(escape(text[last:loc[0]]))
		last = loc[1]
		ref, err := ParseRef(text[loc[2]:loc[3]])
		if err != nil {
			return "", err
		}
		if ref.Port {
			return "", fmt.Errorf("%s burada kullanılamaz", ref.Raw)
		}
		if secret[ref.Name] {
			b.WriteString("${" + ref.Name + "}")
			continue
		}
		if value, ok := values[ref.Name]; ok && (value != "" || !ref.HasDefault) {
			b.WriteString(escape(value))
		} else if ref.HasDefault {
			b.WriteString(escape(ref.Default))
		} else {
			return "", fmt.Errorf("%s için değer yok", ref.Raw)
		}
	}
	b.WriteString(escape(text[last:]))
	return b.String(), nil
}

// encodeStoredAny bir JSON değerindeki bütün metinleri encodeStored ile çevirir.
func encodeStoredAny(value any, values map[string]string, secret map[string]bool) (any, error) {
	switch v := value.(type) {
	case string:
		return encodeStored(v, values, secret)
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			encoded, err := encodeStoredAny(item, values, secret)
			if err != nil {
				return nil, err
			}
			out[key] = encoded
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			encoded, err := encodeStoredAny(item, values, secret)
			if err != nil {
				return nil, err
			}
			out[i] = encoded
		}
		return out, nil
	}
	return value, nil
}

// renderPlain komut, argüman ve adres gibi gizli değer taşıyamayan metinleri tam çözer.
func renderPlain(text string, values map[string]string, secret map[string]bool) (string, error) {
	refs, _ := ExtractRefs(text)
	for _, ref := range refs {
		if secret[ref.Name] {
			return "", fmt.Errorf("gizli parametre %q komuta, argümana ya da adrese giremez", ref.Name)
		}
	}
	return Render(text, values, nil)
}

// renderConnector bir mcp yeteneğinin bağlayıcı kaydını üretir. params örnek parametrelerinin güncel değerleridir.
func renderConnector(instance domain.PackageInstance, dir string, capability Capability, params *ResolvedParams) (domain.Connector, error) {
	mcp := capability.MCP
	secret := map[string]bool{}
	for _, name := range params.SecretNames {
		secret[name] = true
	}
	rec := domain.Connector{InstanceID: instance.ID, CapabilityID: capability.ID, Transport: mcp.Transport, Expose: mcp.Expose, Allow: mcp.Tools.Allow, Writes: mcp.Tools.Writes, Dir: dir}
	if rec.Expose == "" {
		rec.Expose = "on_demand"
	}
	var err error
	if rec.Command, err = renderPlain(mcp.Command, params.Values, secret); err != nil {
		return rec, fmt.Errorf("komut: %v", err)
	}
	// Ayrılmış komut: kayıtta "agentshell" olarak KALIR (bağlayıcı yöneticisi her bağlantıda os.Executable() yoluna çözer); yalnız izinli gizli alt komutlarla ve ortam değişkeni olmadan.
	if mcp.Command == SelfCommand {
		if !selfArgsAllowed(mcp.Args) {
			return rec, fmt.Errorf("komut: %q yalnız %s alt komutlarıyla kullanılabilir", SelfCommand, strings.Join(selfSubcommands, ", "))
		}
		if len(mcp.Env) > 0 {
			return rec, fmt.Errorf("komut: %q ortam değişkeni (env) alamaz", SelfCommand)
		}
	}
	for i, arg := range mcp.Args {
		rendered, argErr := renderPlain(arg, params.Values, secret)
		if argErr != nil {
			return rec, fmt.Errorf("args[%d]: %v", i, argErr)
		}
		rec.Args = append(rec.Args, rendered)
	}
	if rec.URL, err = renderPlain(mcp.URL, params.Values, secret); err != nil {
		return rec, fmt.Errorf("adres: %v", err)
	}
	// Adres bir parametreden gelebilir (url: "${MCP_URL}"); çözülmüş adres her zaman http(s) olmalı, bir ana makine adı taşımalı ve kullanıcı bilgisi (user:pass@) içermemeli
	// (manifest deseni parametreyi sınırlamayı unutsa bile). Anahtar başlıkla gider, adrese gömülmez.
	if rec.URL != "" {
		if err = checkConnectorURL(rec.URL); err != nil {
			return rec, fmt.Errorf("adres: %v", err)
		}
	}
	if len(mcp.Headers) > 0 {
		rec.Headers = map[string]string{}
	}
	for _, name := range sortedStringKeys(mcp.Headers) {
		if rec.Headers[name], err = encodeStored(mcp.Headers[name], params.Values, secret); err != nil {
			return rec, fmt.Errorf("headers.%s: %v", name, err)
		}
	}
	if len(mcp.Env) > 0 {
		rec.Env = map[string]string{}
	}
	for _, name := range sortedStringKeys(mcp.Env) {
		if rec.Env[name], err = encodeStored(mcp.Env[name], params.Values, secret); err != nil {
			return rec, fmt.Errorf("env.%s: %v", name, err)
		}
	}
	for i, check := range mcp.Checks {
		args := map[string]any(nil)
		if check.Args != nil {
			encoded, argErr := encodeStoredAny(check.Args, params.Values, secret)
			if argErr != nil {
				return rec, fmt.Errorf("checks[%d].args: %v", i, argErr)
			}
			args, _ = encoded.(map[string]any)
		}
		rec.Checks = append(rec.Checks, domain.ConnectorCheck{Tool: check.Tool, Args: args, Expect: check.Expect})
	}
	return rec, nil
}

// checkConnectorURL çözülmüş bağlayıcı adresini denetler: http ya da https, ana makine adı var, kullanıcı bilgisi yok.
func checkConnectorURL(raw string) error {
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return fmt.Errorf("http:// ya da https:// ile başlamalı")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return fmt.Errorf("geçerli bir adres olmalı")
	}
	if parsed.User != nil {
		return fmt.Errorf("kullanıcı bilgisi (kullanıcı:parola@) içeremez: erişim anahtarı gizli parametreyle başlıkta verilir")
	}
	return nil
}

// connectorsByCap bağlayıcı nesnelerini mcp yeteneklerine YETENEK KİMLİĞİYLE eşler (konumla değil: yetenek kimliği değişen bir güncelleme ya da yarım eşitleme sonrası sıra güvenilmez). Platform hiçbir
// bağlayıcının kimliğini bilmiyorsa (kayıt okunamıyor) eski davranışa, oluşturulma sırasıyla dağıtmaya döner. Kaydı olmayan yetenek haritada yoktur.
func (s *Service) connectorsByCap(ctx context.Context, pkg *Package, objects []domain.PackageObject) map[string]string {
	known, all := map[string]string{}, []string(nil)
	for _, o := range objects {
		if o.Kind != ObjectConnector {
			continue
		}
		all = append(all, o.ObjectID)
		if capID := s.cfg.Platform.ConnectorCapability(ctx, o.ObjectID); capID != "" {
			known[capID] = o.ObjectID
		}
	}
	out := map[string]string{}
	if len(known) == 0 {
		next := 0
		for _, capability := range pkg.Provides {
			if capability.Type == CapMCP && next < len(all) {
				out[capability.ID] = all[next]
				next++
			}
		}
		return out
	}
	for _, capability := range pkg.Provides {
		if capability.Type == CapMCP && known[capability.ID] != "" {
			out[capability.ID] = known[capability.ID]
		}
	}
	return out
}

// foreignConnectors paketin mcp yetenekleri arasında OLMAYAN yetenek kimlikli bağlayıcı nesnelerinin kimlikleridir (yetenek kimliği değişen bir güncellemenin yarım kalan bağlayıcıları).
func (s *Service) foreignConnectors(ctx context.Context, pkg *Package, objects []domain.PackageObject) []string {
	wanted := map[string]bool{}
	for _, capability := range pkg.Provides {
		if capability.Type == CapMCP {
			wanted[capability.ID] = true
		}
	}
	var out []string
	for _, o := range objects {
		if o.Kind != ObjectConnector {
			continue
		}
		if capID := s.cfg.Platform.ConnectorCapability(ctx, o.ObjectID); capID != "" && !wanted[capID] {
			out = append(out, o.ObjectID)
		}
	}
	return out
}

func hasMCP(pkg *Package) bool {
	for _, capability := range pkg.Provides {
		if capability.Type == CapMCP {
			return true
		}
	}
	return false
}

// envDirs .env dosyasının yazıldığı klasörlerdir: app yeteneklerinin compose klasörleri ve paket bir mcp yeteneği taşıyorsa örnek kökü (bağlayıcı gizli değerleri buradan okur).
// İlk klasör değerlerin okunduğu yerdir.
func envDirs(instanceDir string, pkg *Package, targets []appTarget) []string {
	var dirs []string
	for _, target := range targets {
		dirs = append(dirs, target.dir)
	}
	if hasMCP(pkg) {
		dirs = append(dirs, instanceDir)
	}
	seen := map[string]bool{}
	unique := dirs[:0]
	for _, dir := range dirs {
		if !seen[dir] {
			seen[dir] = true
			unique = append(unique, dir)
		}
	}
	return unique
}

// previewText bir şablonu onay ekranı için gösterir: gizli başvuru "<gizli: AD>", değeri olmayan gizli olmayan başvuru "<AD>"; hata vermez.
func previewText(text string, values map[string]string, secret map[string]bool) string {
	var b strings.Builder
	last := 0
	for _, loc := range templatePattern.FindAllStringSubmatchIndex(text, -1) {
		b.WriteString(text[last:loc[0]])
		last = loc[1]
		ref, err := ParseRef(text[loc[2]:loc[3]])
		switch {
		case err != nil || ref.Port:
			b.WriteString(text[loc[0]:loc[1]])
		case secret[ref.Name]:
			b.WriteString("<gizli: " + ref.Name + ">")
		default:
			if value, ok := values[ref.Name]; ok && (value != "" || !ref.HasDefault) {
				b.WriteString(value)
			} else if ref.HasDefault {
				b.WriteString(ref.Default)
			} else {
				b.WriteString("<" + ref.Name + ">")
			}
		}
	}
	b.WriteString(text[last:])
	return b.String()
}

// connectorSummary bir mcp yeteneğinin onay ekranı özetidir (komut/adres çözülmüş, başlık ve ortam yalnız adlarıyla).
func connectorSummary(pkg *Package, capability Capability, params map[string]string) SheetConnector {
	mcp := capability.MCP
	values := map[string]string{}
	secret := map[string]bool{}
	for _, p := range pkg.Parameters {
		if p.Type == ParamSecret {
			secret[p.Name] = true
			continue
		}
		if v, ok := params[p.Name]; ok {
			values[p.Name] = v
		} else if p.Default != nil {
			values[p.Name] = defaultText(p.Default)
		}
	}
	out := SheetConnector{Capability: capability.ID, Transport: mcp.Transport, Allow: mcp.Tools.Allow, Writes: mcp.Tools.Writes, Expose: mcp.Expose, HeaderNames: sortedStringKeys(mcp.Headers), EnvNames: sortedStringKeys(mcp.Env)}
	if out.Expose == "" {
		out.Expose = "on_demand"
	}
	if mcp.Command != "" {
		out.Command = previewText(mcp.Command, values, secret)
		if mcp.Command == SelfCommand {
			if path, err := os.Executable(); err == nil {
				out.Command = path
			}
		}
	}
	for _, arg := range mcp.Args {
		out.Args = append(out.Args, previewText(arg, values, secret))
	}
	if mcp.URL != "" {
		out.URL = previewText(mcp.URL, values, secret)
	}
	return out
}
