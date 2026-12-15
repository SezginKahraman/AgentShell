package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Pazar yeri araçları. Hepsi mevcut /api/marketplace uçlarından geçer (MCP istemci koruması aynen geçerli). Hiçbir araç kurulumu onaylayamaz, reddedemez, kaldıramaz, gizli değer
// gösteremez ya da parametre değiştiremez: bu işler yalnız panelden yapılır.

const (
	marketplaceNote = "Kurulum kullanıcının panelden onayını ister: bu araç yalnız istek açar, onay beklenir (durumu get_install ile izle). Gizli değer (parola, token) asla sohbette kullanıcıdan istenmez ve araca parametre olarak verilmez; kullanıcıyı dashboard_url bağlantısına yönlendir, gizli alanları orada kendisi girer. Bağlantı bilgisi gerektiğinde değeri kopyalama: run, save_command ve HTTP istek araçlarındaki package_env ile sürece ya da isteğe enjekte et."

	packageEnvHint = "Pazar yeri örneklerinin kimlikleri (list_installed'dan). AgentShell örneklerin bağlantı çıktılarını (parola içerenler dahil) yalnız bu çağrı için sürecin ortamına verir; değer sana hiçbir yanıtta dönmez ve günlükte maskelenir. Bağlantı bilgisini kopyalama, bunu kullan."
)

type SearchMarketplaceInput struct {
	Query string `json:"query,omitempty" jsonschema:"Aranacak sözcük (ad, başlık, etiket, açıklama); boşsa hepsi listelenir"`
	Type  string `json:"type,omitempty" jsonschema:"Yetenek türü süzgeci: app, mcp ya da catalog"`
}

func (in SearchMarketplaceInput) validate() error {
	return oneOf("type", in.Type, "", "app", "mcp", "catalog")
}

type DescribePackageInput struct {
	Name    string `json:"name" jsonschema:"Paket adı, <yayıncı>/<ad> (ör. agentshell/postgres)"`
	Source  string `json:"source,omitempty" jsonschema:"Kaynak: builtin, local, dockerhub, mcpregistry ya da team:<kayıt defteri kimliği> (search_marketplace sonucundaki source); boşsa önce yerleşik, yerel, sonra ekip kayıt defterleri aranır (dockerhub/ ve mcpregistry/ adları kendi kaynağına gider)"`
	Version string `json:"version,omitempty" jsonschema:"Sürüm; boşsa kaynaktaki en yüksek geçerli sürüm"`
}

func (in DescribePackageInput) validate() error {
	if err := required("name", in.Name); err != nil {
		return err
	}
	return validSource(in.Source)
}

type InstallPackageInput struct {
	Name       string            `json:"name" jsonschema:"Paket adı, <yayıncı>/<ad>"`
	Source     string            `json:"source,omitempty" jsonschema:"Kaynak: builtin, local, dockerhub, mcpregistry ya da team:<kayıt defteri kimliği> (search_marketplace sonucundaki source)"`
	Version    string            `json:"version,omitempty" jsonschema:"Sürüm; boşsa en yüksek geçerli sürüm"`
	Parameters map[string]string `json:"parameters,omitempty" jsonschema:"YALNIZ gizli olmayan parametre değerleri (describe_package'ta secret işaretli olanlar verilmez). Gizli değeri (parola, token) burada verme ve kullanıcıdan sohbette isteme: kullanıcı onay sayfasında girer"`
}

func (in InstallPackageInput) validate() error {
	if err := required("name", in.Name); err != nil {
		return err
	}
	return validSource(in.Source)
}

type PackageFromInstanceInput struct {
	InstanceID string `json:"instance_id" jsonschema:"Hazır bir Docker Hub ham imaj örneğinin kimliği (list_installed'dan; paket adı dockerhub/... ile başlar)"`
	Name       string `json:"name" jsonschema:"Yeni yerel tarifin adı, <yayıncı>/<ad> (küçük harf, rakam ve tire; ör. acme/redis-dev). Var olan bir ad kullanılamaz"`
}

func (in PackageFromInstanceInput) validate() error {
	if err := identifier("instance_id", in.InstanceID); err != nil {
		return err
	}
	return required("name", in.Name)
}

type GetInstallInput struct {
	InstallID string `json:"install_id" jsonschema:"install_package'ın döndürdüğü istek kimliği"`
}

func (in GetInstallInput) validate() error { return identifier("install_id", in.InstallID) }

var teamSourcePattern = regexp.MustCompile(`^team:tr_[0-9a-f]{12}$`)

// validSource bir kaynak kimliğini denetler: boş, builtin, local, team:<kayıt defteri kimliği> ya da doğrulanmamış dockerhub / mcpregistry (search_marketplace sonucundaki source).
func validSource(source string) error {
	if source == "" || source == "builtin" || source == "local" || source == "dockerhub" || source == "mcpregistry" || teamSourcePattern.MatchString(source) {
		return nil
	}
	return fmt.Errorf("source şunlardan biri olmalı: builtin, local, dockerhub, mcpregistry ya da team:<kayıt-defteri-kimliği> (search_marketplace sonucundaki source değeri)")
}

func registerMarketplaceTools(server *mcp.Server, client *daemonClient) {
	registerAuthoringTools(server, client)
	addTool(server, "search_marketplace", "Search marketplace", toolIntent+"Pazar yerinde (yerleşik, yerel, kullanıcının eklediği ekip kayıt defterleri ve kullanıcı AÇTIYSA doğrulanmamış Docker Hub ham imajları ile topluluk MCP Registry sunucuları) paket ara: Postgres, Redis, Mailpit gibi uygulamalar, MCP bağlayıcıları, katalog paketleri. Her sonuçta ad, sürüm, tür, kaynak, güven rozeti, geçerlilik, kısa açıklama ve sorun sayısı vardır; uyarılar ayrı döner; doğrulanmamış (trust alanı doğrulanmamış diyorsa) bir kaynak ulaşılamazsa unverified_errors sabit bir iletiyle bunu söyler. Doğrulanmamış kaynaklar kullanıcı Kaynaklar sayfasında açmadıkça aranmaz ve bu paketler HER ZAMAN kullanıcı onayı bekler. Bu araç yalnız okur. "+marketplaceNote,
		readOnly("Search marketplace"), SearchMarketplaceInput.validate,
		func(ctx context.Context, input SearchMarketplaceInput) (map[string]any, error) {
			query := make(url.Values)
			setQuery(query, "q", input.Query)
			setQuery(query, "type", input.Type)
			raw, err := client.do(ctx, http.MethodGet, "/api/marketplace/packages", query, nil)
			if err != nil {
				return nil, err
			}
			return summarizeSearch(raw), nil
		})

	addTool(server, "describe_package", "Describe package", toolIntent+"Bir paketin özetini ver: sunduğu yetenekler, parametreler (gizli olanlar yalnız adıyla ve secret işaretiyle listelenir, değerleri asla yoktur), gereksinimler, izinler ve alan yollu doğrulama sorunları. Kurmadan önce bunu oku; gizli parametreleri kullanıcı onay sayfasında girer. Bu araç yalnız okur. "+marketplaceNote,
		readOnly("Describe package"), DescribePackageInput.validate,
		func(ctx context.Context, input DescribePackageInput) (map[string]any, error) {
			sources := []string{"builtin", "local"}
			switch {
			case input.Source != "":
				sources = []string{input.Source}
			case strings.HasPrefix(input.Name, "dockerhub/"):
				sources = []string{"dockerhub"}
			case strings.HasPrefix(input.Name, "mcpregistry/"):
				sources = []string{"mcpregistry"}
			}
			var lastErr error
			tried := map[string]bool{}
			try := func(source string) (map[string]any, bool, error) {
				tried[source] = true
				query := make(url.Values)
				setQuery(query, "version", input.Version)
				raw, err := client.do(ctx, http.MethodGet, "/api/marketplace/packages/"+url.PathEscape(source)+"/"+packageNamePath(input.Name), query, nil)
				if err == nil {
					return summarizeDetail(raw), true, nil
				}
				var httpErr *HTTPError
				if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
					lastErr = err
					return nil, false, nil
				}
				return nil, false, err
			}
			for _, source := range sources {
				result, found, err := try(source)
				if err != nil {
					return nil, err
				}
				if found {
					return result, nil
				}
			}
			// Kaynak verilmediyse yerleşik ve yerelde bulunamayan paket, ekip kayıt defterlerinin arama sonuçlarından bulunur (ad tam eşleşir).
			if input.Source == "" {
				query := make(url.Values)
				setQuery(query, "q", input.Name)
				if raw, err := client.do(ctx, http.MethodGet, "/api/marketplace/packages", query, nil); err == nil {
					list, _ := raw["packages"].([]any)
					for _, item := range list {
						pkg, _ := item.(map[string]any)
						source, _ := pkg["source"].(string)
						if name, _ := pkg["name"].(string); name == input.Name && teamSourcePattern.MatchString(source) && !tried[source] {
							result, found, err := try(source)
							if err != nil {
								return nil, err
							}
							if found {
								return result, nil
							}
						}
					}
				}
			}
			return nil, lastErr
		})

	addTool(server, "install_package", "Request package install", toolIntent+"Bir paket için kurulum İSTEĞİ aç. Kurulum normalde kullanıcının panelden onayını ister: bu araç bekleyen bir istek kaydeder (onaydan önce hiçbir şey indirilmez, kopyalanmaz, başlatılmaz) ve {install_id, status: pending_approval, dashboard_url} döner; dashboard_url bağlantısını kullanıcıya ver, durumu get_install ile izle. İSTİSNA: kullanıcının kendiliğinden onayı AÇTIĞI bir ekip kayıt defterinden gelen, yerel süreç başlatmayan ve imaj çekmeyen (katalog, uzak MCP) bir paket için parametre vermeden istek açarsan kurulum HEMEN başlar: yanıtta status approved ve decided_by gelir, onay beklenmez. parameters yalnız gizli olmayan değerleri alır; gizli değeri (parola, token) verme ve kullanıcıdan sohbette isteme, onay sayfasında kendisi girer (Postgres parolası gibi bazıları AgentShell tarafından üretilir). Bağlantı bilgisi gerektiğinde değeri kopyalama: kurulum hazır olunca run, save_command ve HTTP istek araçlarında package_env ile enjekte et.",
		mutating("Request package install", false, false), InstallPackageInput.validate,
		func(ctx context.Context, input InstallPackageInput) (map[string]any, error) {
			payload := map[string]any{"name": input.Name}
			if input.Source != "" {
				payload["source"] = input.Source
			}
			if input.Version != "" {
				payload["version"] = input.Version
			}
			if len(input.Parameters) > 0 {
				payload["params"] = input.Parameters
			}
			raw, err := client.do(ctx, http.MethodPost, "/api/marketplace/installs", nil, payload)
			if err != nil {
				return nil, secretParameterHint(err)
			}
			id, _ := raw["id"].(string)
			result := map[string]any{
				"install_id":    id,
				"status":        "pending_approval",
				"dashboard_url": client.dashboardURL("/marketplace/installs/" + url.PathEscape(id)),
				"next":          "Kullanıcıdan panelde onaylamasını iste ve dashboard_url bağlantısını ver; durumu get_install ile izle. Gizli alanları kullanıcı orada girer.",
			}
			// Kullanıcının kendiliğinden onayı açtığı bir ekip kayıt defterinden gelen istek hemen onaylanmış olabilir (karar kaydı decided_by: auto:tr_<id>).
			switch raw["status"] {
			case "approved":
				result["status"] = "approved"
				result["decided_by"] = raw["decided_by"]
				result["next"] = "Kullanıcının kendiliğinden onay ayarı açık olduğu için kurulum başladı; durumu get_install ile izle."
			case "failed":
				result["status"] = "failed"
				result["reason"] = raw["reason"]
				result["next"] = "Kurulum başlatılamadı; nedeni kullanıcıya ilet."
			}
			return result, nil
		})

	addTool(server, "package_from_instance", "Turn a raw image into a local recipe", toolIntent+"Çalışan (ready) bir Docker Hub ham imaj örneğini yerel bir tarife çevir: örneğin imaj özetini, portlarını, ortam değişkenlerini, birimini ve (port varsa) hazır olma denetimini yerel pakete yazar. ENV değerleri parametre varsayılanı olur; gizli görünen anahtarlar (parola, token...) varsayılansız gizli parametre olur ve değerleri HİÇBİR yere yazılmaz. Yalnız yerel kaynağa yazar: hiçbir şey kurmaz, yayınlamaz, itmez; var olan bir adın üzerine yazmaz. Tarifi kurmak için kullanıcı onayı gerekir (install_package yeni bir istek açar). Yalnız ham imaj (dockerhub) örneklerinde ve hazır durumda çalışır. "+marketplaceNote,
		mutating("Turn a raw image into a local recipe", false, false), PackageFromInstanceInput.validate,
		func(ctx context.Context, input PackageFromInstanceInput) (map[string]any, error) {
			raw, err := client.do(ctx, http.MethodPost, "/api/marketplace/instances/"+url.PathEscape(input.InstanceID)+"/recipe", nil, map[string]any{"name": input.Name})
			if err != nil {
				return nil, err
			}
			return map[string]any{"name": raw["name"], "version": raw["version"], "source": raw["source"], "message": raw["message"]}, nil
		})

	addTool(server, "get_install", "Get install status", toolIntent+"Bir kurulum isteğinin durumunu ver: pending_approval (kullanıcı henüz onaylamadı), rejected, failed (neden alanıyla), installing, not_ready (neden alanıyla) ya da ready. Hazır olunca örnek ve bağlantı çıktıları (gizli parça içerenler maskeli: •••, secret: true) da döner; maskeli değeri kullanıcıya göstermek dışında kullanma, süreçlere package_env ile ver. Hazır örnekte update_available varsa kaynakta güncelleme vardır: güncellemeyi yalnız kullanıcı panelde uygular. Bu araç yalnız okur. "+marketplaceNote,
		readOnly("Get install status"), GetInstallInput.validate,
		func(ctx context.Context, input GetInstallInput) (map[string]any, error) {
			install, err := client.do(ctx, http.MethodGet, "/api/marketplace/installs/"+url.PathEscape(input.InstallID), nil, nil)
			if err != nil {
				return nil, err
			}
			out := map[string]any{
				"install_id":    input.InstallID,
				"package":       install["name"],
				"version":       install["version"],
				"source":        install["source"],
				"dashboard_url": client.dashboardURL("/marketplace/installs/" + url.PathEscape(input.InstallID)),
			}
			status, _ := install["status"].(string)
			reason, _ := install["reason"].(string)
			switch status {
			case "pending":
				out["status"] = "pending_approval"
				return out, nil
			case "approved":
				instanceID, _ := install["instance_id"].(string)
				instance, getErr := client.do(ctx, http.MethodGet, "/api/marketplace/instances/"+url.PathEscape(instanceID), nil, nil)
				var httpErr *HTTPError
				if errors.As(getErr, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
					// Onaylanmış ama sonradan panelden kaldırılmış kurulum: çıplak 404 yerine açık durum.
					out["status"] = "removed"
					out["reason"] = "Bu kurulum kaldırıldı (kullanıcı panelden kaldırdı); yeniden kurmak için install_package ile yeni bir istek aç."
					return out, nil
				}
				if getErr != nil {
					return nil, getErr
				}
				view := summarizeInstance(instance)
				out["status"], _ = instance["status"].(string)
				if r, _ := instance["status_reason"].(string); r != "" {
					out["reason"] = untrustedStatusReason(instance["source"], r)
				}
				out["instance"] = view
				if update, ok := view["update_available"]; ok {
					out["update_available"] = update
					out["update_note"] = view["update_note"]
				}
				return out, nil
			default:
				out["status"] = status
				if reason != "" {
					out["reason"] = untrustedInstallReason(install["source"], status, reason)
				}
				return out, nil
			}
		})

	addTool(server, "list_installed", "List installed packages", toolIntent+"Kurulu paket örneklerini listele: kimlik, paket, durum, neden ve bağlantı çıktıları (gizli parça içerenler maskeli: •••, secret: true). Örnek kimliklerini run, save_command ve HTTP istek araçlarındaki package_env için kullan. Bu araç yalnız okur; kaldırma, parametre değiştirme, güncelleme ve gizli değer gösterme yalnız panelden yapılır. Kaynakta yeni bir sürüm varsa update_available ({version, digest, same_version}) döner: bunu kullanıcıya haber ver, güncellemeyi kullanıcı panelde farkı görerek uygular. "+marketplaceNote,
		readOnly("List installed packages"), nil,
		func(ctx context.Context, _ EmptyInput) (map[string]any, error) {
			raw, err := client.do(ctx, http.MethodGet, "/api/marketplace/instances", nil, nil)
			if err != nil {
				return nil, err
			}
			items, _ := raw["instances"].([]any)
			out := make([]any, 0, len(items))
			for _, item := range items {
				if instance, ok := item.(map[string]any); ok {
					out = append(out, summarizeInstance(instance))
				}
			}
			return map[string]any{"instances": out}, nil
		})
}

// packageNamePath "yayıncı/ad" adını yol parçalarına ayırır ve her birini kaçışlar.
func packageNamePath(name string) string {
	parts := strings.Split(strings.TrimSpace(name), "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// secretParameterHint gizli parametre reddini Türkçe bir yönlendirmeyle sarar.
func secretParameterHint(err error) error {
	var httpErr *HTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusBadRequest && strings.Contains(httpErr.Body, "yalnız panelde girilir") {
		return fmt.Errorf("gizli parametre araca verilemez: gizli değerleri (parola, token) kullanıcı AgentShell panelindeki kurulum onay sayfasında kendisi girer. İsteği gizli parametresiz yeniden aç, dönen dashboard_url bağlantısını kullanıcıya ver ve kullanıcıdan sohbette gizli değer isteme. Ayrıntı: %s", httpErr.Body)
	}
	return err
}

func (c *daemonClient) dashboardURL(path string) string {
	base := *c.config.baseURL
	base.Path = strings.TrimRight(base.Path, "/") + path
	base.RawQuery = ""
	return base.String()
}

// untrustedInstallReasonText doğrulanmamış kaynağın başarısız kurulumunda ajana verilen sabit nedendir.
const untrustedInstallReasonText = "Kurulum tamamlanamadı; ayrıntı panelde."

// untrustedInstallReason doğrulanmamış kaynağın (dockerhub, mcpregistry) başarısız kurulum nedenini, sunucu ham metin gönderse bile, sabit metne indirger: yalnız sabit "Desteklenmeyen ..." ve kaynak-kapalı
// nedenleri korunur.
func untrustedInstallReason(source any, status, reason string) string {
	if source != "dockerhub" && source != "mcpregistry" || status != "failed" {
		return reason
	}
	if strings.HasPrefix(reason, "Desteklenmeyen ") || reason == "Kaynak kapalı; Kaynaklar'dan açın" {
		return reason
	}
	return untrustedInstallReasonText
}

// untrustedStatusReasonText doğrulanmamış kaynağın örnek durum nedeni yerine ajana verilen sabit metindir (kapsayıcı günlüğü, sağlık denetimi ve sunucu hata metni üçüncü taraftır).
const untrustedStatusReasonText = "Doğrulanmamış kaynak; durum ayrıntısı panelde."

// untrustedStatusReason sunucu ham metin gönderse bile doğrulanmamış kaynakta (dockerhub, mcpregistry) durum nedenini sabit metne indirger (ikinci savunma: asıl süzme daemon'dadır).
func untrustedStatusReason(source any, reason string) string {
	if source == "dockerhub" || source == "mcpregistry" {
		return untrustedStatusReasonText
	}
	return reason
}

// untrustedDescription doğrulanmamış kaynaklarda açıklama yerine ajana verilen sabit metindir.
const untrustedDescription = "Doğrulanmamış kaynak; açıklama gösterilmiyor."

func shortText(value any, max int) string {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if len([]rune(text)) > max {
		return string([]rune(text)[:max-1]) + "…"
	}
	return text
}

// summarizeSearch arama yanıtını kısa satırlara indirir.
func summarizeSearch(raw map[string]any) map[string]any {
	packages, _ := raw["packages"].([]any)
	out := make([]any, 0, len(packages))
	for _, item := range packages {
		pkg, ok := item.(map[string]any)
		if !ok {
			continue
		}
		types := []string{}
		if list, _ := pkg["types"].([]any); list != nil {
			for _, t := range list {
				if text, _ := t.(string); text != "" {
					types = append(types, text)
				}
			}
		}
		problems, _ := pkg["problems"].([]any)
		// Doğrulanmamış kaynağın açıklaması üçüncü tarafın metnidir (prompt enjeksiyonu): ajana hiç verilmez, yerine sabit metin gelir.
		description := shortText(pkg["description"], 160)
		if pkg["verified"] != true {
			description = untrustedDescription
		}
		out = append(out, map[string]any{
			"name":           pkg["name"],
			"version":        pkg["version"],
			"type":           strings.Join(types, ","),
			"source":         pkg["source"],
			"trust":          pkg["source_label"],
			"verified":       pkg["verified"],
			"valid":          pkg["valid"],
			"installable":    pkg["installable"],
			"description":    description,
			"problems_count": len(problems),
		})
	}
	warnings, _ := raw["warnings"].([]any)
	if warnings == nil {
		warnings = []any{}
	}
	// Doğrulanmamış kaynakların başarısızlığı: yalnız sabit Türkçe metin (kaynak ayrıntısı ajana gitmez).
	unverified := []any{}
	if list, _ := raw["unverified_errors"].([]any); list != nil {
		for _, item := range list {
			if entry, ok := item.(map[string]any); ok {
				unverified = append(unverified, map[string]any{"source": entry["source"], "message": entry["message"]})
			}
		}
	}
	return map[string]any{"packages": out, "warnings": warnings, "unverified_errors": unverified}
}

// summarizeDetail paket ayrıntısını özetler: gizli parametreler yalnız adla ve secret işaretiyle verilir (varsayılan ve değer yok).
func summarizeDetail(raw map[string]any) map[string]any {
	manifest, _ := raw["manifest"].(map[string]any)
	// Doğrulanmamış kaynakta açıklama, başlık, yayıncı ve parametre açıklamaları üçüncü tarafın metnidir: ajana verilmez.
	untrusted := raw["verified"] != true
	out := map[string]any{
		"name":        raw["name"],
		"version":     raw["version"],
		"title":       raw["title"],
		"description": raw["description"],
		"publisher":   raw["publisher"],
		"source":      raw["source"],
		"trust":       raw["source_label"],
		"verified":    raw["verified"],
		"valid":       raw["valid"],
		"installable": raw["installable"],
		"digest":      raw["digest"],
	}
	if capabilities, ok := raw["capabilities"].([]any); ok {
		out["provides"] = capabilities
	}
	parameters := []any{}
	if list, _ := manifest["parameters"].([]any); list != nil {
		for _, item := range list {
			parameter, ok := item.(map[string]any)
			if !ok {
				continue
			}
			entry := map[string]any{"name": parameter["name"], "type": parameter["type"], "secret": false}
			if !untrusted {
				entry["description"] = parameter["description"]
			}
			if parameter["type"] == "secret" {
				entry["secret"] = true
				entry["note"] = "Gizli: kullanıcı onay sayfasında girer (generate: true ise AgentShell üretir); araca verilmez."
				if parameter["generate"] == true {
					entry["generated"] = true
				}
			} else {
				// Doğrulanmamış kaynakta varsayılan ve seçenekler üçüncü tarafın serbest metnidir: ajana yalnız ad, tür, zorunluluk ve gizlilik verilir.
				if !untrusted {
					if value, present := parameter["default"]; present {
						entry["default"] = value
					}
					if choices, present := parameter["choices"]; present {
						entry["choices"] = choices
					}
				}
				entry["required"] = parameter["default"] == nil && parameter["required"] != false
			}
			parameters = append(parameters, entry)
		}
	}
	out["parameters"] = parameters
	if requires, ok := manifest["requires"]; ok {
		out["requires"] = requires
	}
	if permissions, ok := manifest["permissions"]; ok {
		out["permissions"] = permissions
	}
	problems, _ := raw["problems"].([]any)
	if problems == nil {
		problems = []any{}
	}
	out["problems"] = problems
	if untrusted {
		out["title"], out["description"], out["publisher"] = raw["name"], untrustedDescription, nil
		delete(out, "publisher")
	}
	// Doğrulanmamış kaynak uyarıları ve seçilebilir sürümler (Docker Hub etiketleri).
	if warnings, ok := raw["warnings"].([]any); ok && len(warnings) > 0 {
		out["warnings"] = warnings
	}
	if versions, ok := raw["versions"].([]any); ok && len(versions) > 0 {
		out["versions"] = versions
	}
	return out
}

// summarizeInstance bir örneğin ajanlara dönen görünümü: bağlantı çıktıları sunucudan zaten maskeli gelir (gizli parça •••, secret işareti).
func summarizeInstance(instance map[string]any) map[string]any {
	connection, _ := instance["connection"].([]any)
	if connection == nil {
		connection = []any{}
	}
	out := map[string]any{
		"id":         instance["id"],
		"short_id":   instance["short_id"],
		"package":    instance["name"],
		"version":    instance["version"],
		"source":     instance["source"],
		"status":     instance["status"],
		"connection": connection,
	}
	if reason, _ := instance["status_reason"].(string); reason != "" {
		out["reason"] = untrustedStatusReason(instance["source"], reason)
	}
	// Güncelleme: ajan yalnız varlığını görür; güncellemeyi kullanıcı panelde uygular (hiçbir ajan aracı güncellemez).
	if update, ok := instance["update_available"].(map[string]any); ok {
		out["update_available"] = map[string]any{"version": update["version"], "digest": update["digest"], "same_version": update["same_version"]}
		out["update_note"] = "Bu paket için kaynakta bir güncelleme var. Güncellemeyi yalnız kullanıcı panelde (Kurulu > paket > Güncelle) farkı görerek uygular; bunu sen uygulayamazsın, kullanıcıya haber ver."
	}
	if updateError, _ := instance["update_error"].(string); updateError != "" {
		// Ayrıntı yalnız panelde: sunucu bu metni ajan isteklerinde zaten sabit verir, köprü de sabit tutar.
		out["update_error"] = "Son güncelleme başarısız oldu; ayrıntı panelde"
	}
	if ports, ok := instance["ports"]; ok {
		out["ports"] = ports
	}
	return out
}
