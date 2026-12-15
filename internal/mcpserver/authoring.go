package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Yazım kiti araçları (M4a): başka ekiplerin yapay zekâları paket yazar, denetler, dener ve paketler. Hepsi /api/marketplace/authoring uçlarından geçer ve YALNIZ yerel kaynak klasörlerindeki
// paketlere dokunur. Bir süreç başlatan ya da adrese bağlanan deneme çalıştırması ve geçici örnek kuran deneme kurulumu, aynı paket özeti için onay 7 gün geçerli olmak üzere kullanıcının panelden onayını ister; araç
// bekleyen onayı ve bağlantısını döner, aynı çağrıyı tekrarlayarak beklenir. Hiçbir araç onay veremez, git çalıştırmaz, paketin dışına yazmaz.

const authoringNote = "Yalnız yerel kaynak klasörlerindeki paketlere (varsayılan ~/.agentshell/packages ve kullanıcının Yerel'e eklediği klasörler) dokunur; path paket adı (yayıncı/ad) ya da bu klasörlerden birinin altındaki mutlak yoldur, başka yol 'Yol yerel paket klasörlerinin dışında' ile reddedilir. Gizli değer (parola, token) araca verilmez: kullanıcı onay ekranında girer."

type PackageInitInput struct {
	Name        string `json:"name" jsonschema:"Yeni paketin adı, <yayıncı>/<ad> (küçük harf, rakam ve tire; ör. acme/redis-dev). Var olan bir ad kullanılamaz; agentshell/, dockerhub/ ve mcpregistry/ ayrılmıştır"`
	Kind        string `json:"kind" jsonschema:"Paket türü: app (compose uygulaması), mcp (MCP bağlayıcı) ya da catalog (katalog demeti)"`
	Description string `json:"description,omitempty" jsonschema:"Kısa açıklama (Türkçe, tek satır)"`
	From        string `json:"from,omitempty" jsonschema:"İsteğe bağlı kaynak. app için imaj başvurusu (ör. redis:7.4.1-alpine) ya da yerel bir kökteki compose dosyasının mutlak yolu; mcp için komut satırı (ör. npx -y paket@1.0.0), http(s) adresi ya da yerel bir kökteki server.json dosyasının mutlak yolu. Boşsa yorumlu bir iskelet yazılır"`
}

func (in PackageInitInput) validate() error {
	if err := required("name", in.Name); err != nil {
		return err
	}
	return oneOf("kind", in.Kind, "app", "mcp", "catalog")
}

type PackageValidateInput struct {
	Path   string `json:"path" jsonschema:"Paket adı (yayıncı/ad) ya da yerel bir kökün altındaki paket klasörünün mutlak yolu"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"true ise deneme çalıştırması da yapılır: compose için docker compose config (hiçbir şey çekilmez ya da başlatılmaz), MCP için sunucuyu başlatıp ya da adrese bağlanıp initialize ve tools/list. Süreç başlatan ya da bağlanan adımlar aynı paket özeti için onay 7 gün geçerli olmak üzere kullanıcının panelden onayını ister"`
}

func (in PackageValidateInput) validate() error { return required("path", in.Path) }

type PackageTestInput struct {
	Path       string            `json:"path" jsonschema:"Paket adı (yayıncı/ad) ya da yerel bir kökün altındaki paket klasörünün mutlak yolu"`
	Parameters map[string]string `json:"parameters,omitempty" jsonschema:"YALNIZ gizli olmayan parametre değerleri; gizli değer verilirse reddedilir (kullanıcı onay ekranında girer)"`
	Wait       int               `json:"wait,omitempty" jsonschema:"Deneme bitene dek en çok beklenecek saniye (0-120); 0 ise çağrı hemen döner (test_id ile running) ve sonuç get_package_test ile okunur"`
}

func (in PackageTestInput) validate() error {
	if err := required("path", in.Path); err != nil {
		return err
	}
	if in.Wait < 0 || in.Wait > 120 {
		return fmt.Errorf("wait 0 ile 120 arasında olmalı")
	}
	return nil
}

type GetPackageTestInput struct {
	TestID string `json:"test_id" jsonschema:"package_test'in döndürdüğü deneme kimliği"`
	Wait   int    `json:"wait,omitempty" jsonschema:"Bitmesi için en çok beklenecek saniye (0-120); 0 ise anlık durum hemen döner"`
}

func (in GetPackageTestInput) validate() error {
	if err := identifier("test_id", in.TestID); err != nil {
		return err
	}
	if in.Wait < 0 || in.Wait > 120 {
		return fmt.Errorf("wait 0 ile 120 arasında olmalı")
	}
	return nil
}

type PackagePackInput struct {
	Path string `json:"path" jsonschema:"Paket adı (yayıncı/ad) ya da yerel bir kökün altındaki paket klasörünün mutlak yolu"`
}

func (in PackagePackInput) validate() error { return required("path", in.Path) }

// withApprovalURL bir yanıttaki (iç içe de olabilir) link alanından panel bağlantısı (dashboard_url) üretir.
func withApprovalURL(client *daemonClient, raw map[string]any) map[string]any {
	if link, _ := raw["link"].(string); strings.HasPrefix(link, "/marketplace/") {
		raw["dashboard_url"] = client.dashboardURL(link)
	}
	if nested, ok := raw["dry_run"].(map[string]any); ok {
		withApprovalURL(client, nested)
	}
	return raw
}

func registerAuthoringTools(server *mcp.Server, client *daemonClient) {
	addTool(server, "package_init", "Scaffold a local package", toolIntent+"Yerel kaynağa (~/.agentshell/packages/<yayıncı>-<ad>/) yeni bir paket iskeleti yaz: agentshell-package.yaml, örnek dosyalar ve kısa bir Türkçe README.md. Var olan paketin üzerine ASLA yazmaz. app: imajdan ya da yerel bir compose dosyasından (127.0.0.1 port parametresi ve hazır olma denetimiyle); mcp: komut satırından, adresten ya da server.json'dan (MCP Registry eşleyicisinin tüm sertleştirmesiyle; expose: on_demand ve checks için yorumlu yer tutucu); catalog: tek komutlu örnek koleksiyon. Her iskelet package_validate'in statik denetiminden olduğu gibi geçer. Sonuç: path, files, schema_url (/api/marketplace/schema) ve sonraki adım (package_validate). Hiçbir şey çalıştırmaz, kurmaz ya da yayınlamaz. "+authoringNote,
		mutating("Scaffold a local package", false, false), PackageInitInput.validate,
		func(ctx context.Context, input PackageInitInput) (map[string]any, error) {
			return client.do(ctx, http.MethodPost, "/api/marketplace/authoring/init", nil, map[string]any{"name": input.Name, "kind": input.Kind, "description": input.Description, "from": input.From})
		})

	addTool(server, "package_validate", "Validate a local package", toolIntent+"Yerel bir paketi denetle. STATİK kısım her zaman ve hemen çalışır: şema (alan yollu Türkçe iletiler), parametre başvuruları, izinler (stdio komutları permissions.exec içinde olmalı), compose ilkesi; dönen problems listesinde her sorunun path, message ve (yaygın sorunlarda) tek satırlık fix ipucu vardır; warnings sorun olmayan ama bilinmesi gerekenlerdir. dry_run: true ise ek olarak deneme çalıştırması yapılır: compose için docker compose config (onay istemez, hiçbir şey çekilmez ya da başlatılmaz); MCP stdio için sunucu BAŞLATILIR, MCP http için adrese BAĞLANILIR (initialize, tools/list, durdur; her adım en çok 30 sn) ve bu KULLANICI ONAYI ister: onay aynı özet için onay 7 gün geçerli panelden verilir. Onay yoksa dry_run {status: pending_approval, approval_id, link} döner ve hiçbir süreç başlamaz; kullanıcıyı dashboard_url bağlantısına yönlendir ve aynı çağrıyı tekrarlayarak bekle. Sonuç bulunan araçları listeler ve adı yazan bir araca benzeyen (add, create, delete, update, set, send, post, put, remove, write) ama tools.writes içinde olmayan araçlar için uyarı verir. Gerekli gizli parametresi olan stdio sunucusu başlatılmaz (\"Gizli parametre gerekiyor; package_test ile deneyin\"). "+authoringNote,
		mutating("Validate a local package", false, true), PackageValidateInput.validate,
		func(ctx context.Context, input PackageValidateInput) (map[string]any, error) {
			raw, err := client.doTimeout(ctx, 3*time.Minute, http.MethodPost, "/api/marketplace/authoring/validate", nil, map[string]any{"path": input.Path, "dry_run": input.DryRun})
			if err != nil {
				return nil, err
			}
			return withApprovalURL(client, raw), nil
		})

	addTool(server, "package_test", "Test-install a local package", toolIntent+"Yerel bir paketi GEÇİCİ bir örneğe kur, hazır olmayı ve paketin checks denetimlerini çalıştır, sonucu bildir ve her durumda kaldır (birimleri dahil). Bu KULLANICI ONAYI ister: deneme kurulumu aynı özet için onay 7 gün geçerli panelden onaylanır; otomatik onay ve atlatma yoktur. Onay yoksa {status: pending_approval, approval_id, link} döner ve hiçbir şey kurulmaz; kullanıcıyı dashboard_url bağlantısına yönlendir (gizli parametreleri orada kendisi girer) ve aynı çağrıyı tekrarlayarak bekle. Onaylıysa deneme ARKA PLANDA başlar ve çağrı hemen {test_id, status: running} döner (wait verirsen en çok 120 sn bitmesini bekler); sonucu get_package_test ile oku. Deneme örneği as-test-<kısa kimlik> compose projesinde çalışır, yayınlanan her port boş bir 127.0.0.1 portuna yeniden eşlenir, Kurulu'da ve bağlayıcı, komut, yığın listelerinde görünmez ve en çok 5 dk sürer. Sonuç: status (passed ya da failed), readiness, checks [{name, ok, message}] ve logs_tail (en çok 4 KiB, gizli değerler maskeli). Paket onaydan sonra değişirse deneme reddedilir (\"Paket onaydan sonra değişti; yeniden onay gerekiyor\"). parameters yalnız gizli olmayan değerleri taşır; gizli değer reddedilir (\"Gizli değerler panelden girilir\"). "+authoringNote,
		mutating("Test-install a local package", false, false), PackageTestInput.validate,
		func(ctx context.Context, input PackageTestInput) (map[string]any, error) {
			payload := map[string]any{"path": input.Path, "parameters": input.Parameters}
			if input.Wait > 0 {
				payload["wait"] = input.Wait
			}
			raw, err := client.doTimeout(ctx, time.Duration(input.Wait+30)*time.Second, http.MethodPost, "/api/marketplace/authoring/test", nil, payload)
			if err != nil {
				return nil, err
			}
			return withApprovalURL(client, raw), nil
		})

	addTool(server, "get_package_test", "Get a package test result", toolIntent+"package_test ile başlatılan bir deneme kurulumunun durumunu ver: running (sürüyor) ya da son sonuç (passed ya da failed; readiness, checks, logs_tail). wait (0-120 sn) verirsen bitene dek bu kadar bekler. Bu araç yalnız okur. "+authoringNote,
		readOnly("Get a package test result"), GetPackageTestInput.validate,
		func(ctx context.Context, input GetPackageTestInput) (map[string]any, error) {
			query := make(url.Values)
			if input.Wait > 0 {
				query.Set("wait", strconv.Itoa(input.Wait))
			}
			return client.doTimeout(ctx, time.Duration(input.Wait+30)*time.Second, http.MethodGet, "/api/marketplace/authoring/tests/"+url.PathEscape(input.TestID), query, nil)
		})

	addTool(server, "package_pack", "Pack a local package for a team registry", toolIntent+"Yerel bir paketi ekip kayıt defteri için paketle: önce statik package_validate çalışır (herhangi bir sorun durdurur), sonra paket özeti hesaplanır. Sonuç: entry (index.yaml'a eklenecek tam girdi, YAML metni: name, version, path packages/<ad>, digest), folder (depoya kopyalanacak paket klasörü), digest ve Türkçe bir not. Paketin dışına hiçbir şey yazmaz ve git ÇALIŞTIRMAZ: klasörü depoya kendi araçlarınla, kullanıcının normal izinleriyle kopyalarsın ve commit edip göndermeden önce kullanıcıdan onay alırsın; AgentShell hiçbir zaman kendisi göndermez. Bu araç yalnız okur. "+authoringNote,
		readOnly("Pack a local package for a team registry"), PackagePackInput.validate,
		func(ctx context.Context, input PackagePackInput) (map[string]any, error) {
			return client.do(ctx, http.MethodPost, "/api/marketplace/authoring/pack", nil, map[string]any{"path": input.Path})
		})
}
