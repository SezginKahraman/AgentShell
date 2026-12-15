package marketplace

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// CapabilitySummary bir paketin bir yeteneğinin özetidir. Her tür (app, mcp, catalog) kurulabilir.
type CapabilitySummary struct {
	Type        string `json:"type"`
	ID          string `json:"id"`
	Installable bool   `json:"installable"`
	// Note kurulamayan yetenekte nedenini söyler.
	Note string `json:"note,omitempty"`
}

// Result arama sonucunun bir satırıdır: bir kaynaktaki bir paket sürümü.
type Result struct {
	Source       string              `json:"source"`
	SourceLabel  string              `json:"source_label"`
	Verified     bool                `json:"verified"`
	Name         string              `json:"name"`
	Version      string              `json:"version"`
	Title        string              `json:"title"`
	Description  string              `json:"description,omitempty"`
	Publisher    string              `json:"publisher,omitempty"`
	Tags         []string            `json:"tags,omitempty"`
	Icon         string              `json:"icon,omitempty"`
	Types        []string            `json:"types,omitempty"`
	Digest       string              `json:"digest,omitempty"`
	Valid        bool                `json:"valid"`
	Problems     []Problem           `json:"problems,omitempty"`
	Capabilities []CapabilitySummary `json:"capabilities,omitempty"`
	// Installable bildirim geçerliyse ve tüm yetenekleri kurulabiliyorsa doğrudur.
	Installable bool `json:"installable"`
	// Dir paket klasörüdür; API'ye yazılmaz (kurulum içindir).
	Dir string `json:"-"`
}

// Detail bir paketin ayrıntısıdır: sonuç satırı, bildirimin kendisi ve doğrulama sorunları.
type Detail struct {
	Result
	Manifest *Package `json:"manifest,omitempty"`
	// Versions seçilebilir sürümlerdir (Docker Hub etiketleri; en yeni önce). Warnings doğrulanmamış kaynak uyarısı gibi kurulum sayfasında gösterilen sabit uyarılardır.
	Versions []string `json:"versions,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	// BaseDigest içeriği parametrelere bağlı paketlerde (ham imaj) bekleyen isteğin bağlandığı özettir: yalnız imaja (ad, etiket, özet) bağlıdır. Boşsa Digest kullanılır.
	BaseDigest string `json:"-"`
}

// Filters arama süzgeçleridir: Type yetenek türü (app, mcp, catalog), Source kaynak kimliği (builtin, local).
type Filters struct {
	Type   string
	Source string
}

// resolve bir paket klasörünü okur, doğrular ve özetler. Okunamayan ya da geçersiz paket de listelenir: Valid false, Problems dolu, ad klasör adıdır. Sonuç parmak iziyle
// önbelleklenir (inspect); sorun iletileri yalnız göreli yol taşır.
func resolve(e entry) Detail {
	result := Result{Source: e.source.ID, SourceLabel: e.source.Label, Verified: e.source.Verified, Name: e.name, Title: e.name, Dir: e.dir}
	if e.problem != "" {
		result.Problems = []Problem{{Message: e.problem}}
		return Detail{Result: result}
	}
	insp := inspect(e.dir)
	pkg, problems := insp.pkg, insp.problems
	if pkg != nil {
		result.Name, result.Version, result.Title, result.Description, result.Publisher = pkg.Name, pkg.Version, pkg.Title, pkg.Description, pkg.Publisher
		result.Tags, result.Icon = pkg.Tags, pkg.Icon
		installable := true
		seen := map[string]bool{}
		for _, capability := range pkg.Provides {
			summary := CapabilitySummary{Type: capability.Type, ID: capability.ID, Installable: true}
			result.Capabilities = append(result.Capabilities, summary)
			if !seen[capability.Type] {
				seen[capability.Type] = true
				result.Types = append(result.Types, capability.Type)
			}
		}
		result.Installable = installable
	}
	if insp.digestErr == "" {
		result.Digest = insp.digest
	} else if len(problems) == 0 {
		problems = append(problems, Problem{Message: insp.digestErr})
	}
	// "agentshell/" yayıncısı yerleşik paketlere ayrılmıştır: başka bir kaynaktaki paket bu adı taşıyıp yerleşik bir paketin yerine geçemez.
	if pkg != nil && e.source.ID != SourceBuiltin && strings.HasPrefix(pkg.Name, "agentshell/") {
		problems = append(append([]Problem(nil), problems...), Problem{Path: "name", Message: "agentshell/ yayıncısı yerleşik paketlere ayrılmıştır; başka bir yayıncı adı kullan"})
	}
	// dockerhub/ ve mcpregistry/ yayıncıları doğrulanmamış dış kaynaklara ayrılmıştır: başka kaynaktaki paket bu adlarla onların yerine geçemez, dış kaynak da başka bir ad kullanamaz.
	if pkg != nil && !IsExternalSource(e.source.ID) && isExternalName(pkg.Name) {
		problems = append(append([]Problem(nil), problems...), Problem{Path: "name", Message: "dockerhub/ ve mcpregistry/ yayıncıları doğrulanmamış dış kaynaklara ayrılmıştır; başka bir yayıncı adı kullan"})
	}
	if pkg != nil && IsExternalSource(e.source.ID) && externalSourceOfName(pkg.Name) != e.source.ID {
		problems = append(append([]Problem(nil), problems...), Problem{Path: "name", Message: "paket adı kaynağının yayıncı önekiyle başlamalı"})
	}
	// Yerleşik paketin özeti gömülüyle eşit olmalı: açıldıktan sonra değiştirilmiş bir kopya "Yerleşik" rozeti taşımaz (geçersiz sayılır). Ekip dizinindeki girdi için de aynı: içerik dizindeki
	// özetle, bildirimin adı ve sürümü dizindeki girdiyle uyuşmalı.
	if e.wantDigest != "" && result.Digest != e.wantDigest {
		message := e.digestMessage
		if message == "" {
			message = "yerleşik paketin özeti gömülü sürümle eşleşmiyor"
		}
		problems = append(append([]Problem(nil), problems...), Problem{Message: message})
	}
	if pkg != nil && e.wantName != "" && pkg.Name != e.wantName {
		problems = append(append([]Problem(nil), problems...), Problem{Path: "name", Message: fmt.Sprintf("bildirimdeki ad (%s) dizindeki girdiyle (%s) uyuşmuyor", pkg.Name, e.wantName)})
	}
	if pkg != nil && e.wantVersion != "" && pkg.Version != e.wantVersion {
		problems = append(append([]Problem(nil), problems...), Problem{Path: "version", Message: fmt.Sprintf("bildirimdeki sürüm (%s) dizindeki girdiyle (%s) uyuşmuyor", pkg.Version, e.wantVersion)})
	}
	result.Problems = problems
	// Geçersiz simge adı ya da yolu sonuçlara taşınmaz: panel yalnız bilinen sabit adı ya da doğrulanmış .svg yolunu görür.
	if !validIcon(result.Icon, problems) {
		result.Icon = ""
	}
	result.Valid = pkg != nil && len(problems) == 0
	if !result.Valid {
		result.Installable = false
	}
	return Detail{Result: result, Manifest: pkg}
}

// match arama sorgusunun bir sonuca uyumunu ölçer: 0 ad ya da başlık tam eşleşme, 1 ad ya da başlıkta geçer, 2 etiket, 3 açıklama ya da yayıncı; uymuyorsa -1.
// Çok sözcüklü sorguda her sözcük bir yerde geçmelidir.
func match(r Result, query string) int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 3
	}
	name, title := strings.ToLower(r.Name), strings.ToLower(r.Title)
	slug := name[strings.LastIndex(name, "/")+1:]
	if q == name || q == slug || q == title {
		return 0
	}
	if strings.Contains(name, q) || strings.Contains(title, q) {
		return 1
	}
	words := strings.Fields(q)
	tags := strings.ToLower(strings.Join(r.Tags, " "))
	haystack := strings.Join([]string{name, title, tags, strings.ToLower(r.Description), strings.ToLower(r.Publisher)}, " ")
	for _, word := range words {
		if !strings.Contains(haystack, word) {
			return -1
		}
	}
	for _, tag := range r.Tags {
		tag = strings.ToLower(tag)
		if tag == q || strings.Contains(tag, q) {
			return 2
		}
	}
	for _, word := range words {
		for _, tag := range r.Tags {
			if strings.ToLower(tag) == word {
				return 2
			}
		}
	}
	return 3
}

func hasType(r Result, kind string) bool {
	for _, t := range r.Types {
		if t == kind {
			return true
		}
	}
	return false
}

// Search kaynakları birleştirir ve sıralar: önce doğrulanmış kaynaklar, sonra ad ya da başlık tam eşleşmesi, sonra ad/başlıkta geçenler, sonra etiket, sonra açıklama;
// eşitlikte kaynak sırası (yerleşik, yerel) ve ad. Sorgu boşsa hepsi doğrulanmış-önce, kaynak ve ada göre listelenir. Geçersiz yerel paketler sorunlarıyla birlikte listelenir
// (yalnız sorgu boşsa ya da adlarıyla eşleşiyorsa). Her sonuç kaynağını ve içerik özetini taşır.
func (r *Registry) Search(ctx context.Context, query string, filters Filters) ([]Result, error) {
	// Ekip kayıt defterleri bir saatten eskiyse arka planda yenilenir; arama bu arada önbellekle sürer.
	if r.cfg.Teams != nil {
		r.cfg.Teams.RefreshStale(ctx)
	}
	entries, err := r.entries(ctx)
	if err != nil {
		return nil, err
	}
	type ranked struct {
		result Result
		tier   int
		rank   int
	}
	var found []ranked
	for _, e := range entries {
		if filters.Source != "" && filters.Source != e.source.ID {
			continue
		}
		detail := resolve(e)
		if filters.Type != "" && !hasType(detail.Result, filters.Type) {
			continue
		}
		tier := match(detail.Result, query)
		if tier < 0 {
			continue
		}
		found = append(found, ranked{detail.Result, tier, e.source.Rank})
	}
	sort.SliceStable(found, func(i, j int) bool {
		a, b := found[i], found[j]
		if a.result.Verified != b.result.Verified {
			return a.result.Verified
		}
		if a.tier != b.tier {
			return a.tier < b.tier
		}
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return a.result.Name < b.result.Name
	})
	out := make([]Result, len(found))
	for i, item := range found {
		out[i] = item.result
	}
	return out, nil
}

// ErrNotFound istenen paket ya da sürüm bulunamadığında döner.
type ErrNotFound struct{ Name, Source, Version string }

func (e ErrNotFound) Error() string {
	text := fmt.Sprintf("paket bulunamadı: %s", e.Name)
	if e.Source != "" {
		text += " (kaynak: " + e.Source + ")"
	}
	if e.Version != "" {
		text += " (sürüm: " + e.Version + ")"
	}
	return text
}

// Describe bir paketin ayrıntısını döner. source boşsa kaynak sırasına göre ilk eşleşen kullanılır; version boşsa o kaynaktaki en yüksek sürüm. Geçersiz paket de
// sorunlarıyla döner (hata değildir).
func (r *Registry) Describe(ctx context.Context, name, source, version string) (Detail, error) {
	return r.DescribeWith(ctx, name, source, version, nil)
}

// DescribeWith Describe'dır; params içeriği parametrelere bağlı paketlerde (Docker Hub ham imajı: PORTS, ENV, VOLUME_PATH) üretilen paketin içeriğini belirler. Dış kaynak adları (dockerhub/...,
// mcpregistry/...) kaynak boşsa kendi kaynağına yönlenir; kaynak kapalıysa ErrSourceDisabled döner ve hiçbir istek atılmaz.
func (r *Registry) DescribeWith(ctx context.Context, name, source, version string, params map[string]string) (Detail, error) {
	if source == "" {
		source = externalSourceOfName(name)
	}
	if IsExternalSource(source) {
		return r.externalDescribe(ctx, name, source, version, params)
	}
	entries, err := r.entries(ctx)
	if err != nil {
		return Detail{}, err
	}
	var candidates []Detail
	for _, e := range entries {
		if source != "" && source != e.source.ID {
			continue
		}
		detail := resolve(e)
		// Yalnız bildirimdeki ad eşleşir (bildirimi okunamayan paketin adı zaten klasör adıdır): klasör adı başka bir paketin adını taklit edemez.
		if detail.Name != name {
			continue
		}
		if version != "" && detail.Version != version {
			continue
		}
		candidates = append(candidates, detail)
	}
	if len(candidates) == 0 {
		return Detail{}, ErrNotFound{Name: name, Source: source, Version: version}
	}
	rank := func(source string) int {
		switch {
		case source == SourceBuiltin:
			return 0
		case source == SourceLocal:
			return 1
		}
		return 2 // ekip kayıt defterleri
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		// Geçerli aday geçersiz olandan önce gelir (daha yüksek sürümlü bozuk paket sürüm belirtilmeden seçilmez).
		if a.Valid != b.Valid {
			return a.Valid
		}
		if rank(a.Source) != rank(b.Source) {
			return rank(a.Source) < rank(b.Source)
		}
		va, ea := ParseVersion(a.Version)
		vb, eb := ParseVersion(b.Version)
		if ea != nil || eb != nil {
			return a.Version > b.Version
		}
		return va.Compare(vb) > 0
	})
	return candidates[0], nil
}
