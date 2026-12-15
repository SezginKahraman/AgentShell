package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
)

// Güncelleme akışı (M3.2). Kurulu bir örnek için AYNI KAYNAKTA (kaynak kimliği ve paket adı aynı) daha yüksek bir sürüm ya da aynı sürümün farklı içeriği varsa "güncelleme var" denir. Kontrol
// OKUMA anında, kaynağın önbellekteki hâline göre hesaplanır: arka plan yoklaması ve yeni çekme yoktur. Güncellemeyi YALNIZ kullanıcı panelden uygular (kayıt defterinin kendiliğinden onayı
// güncellemelere hiç uygulanmaz, ajan aracı yoktur); uygulama, kullanıcının gördüğü hedef özete (target_digest) bağlıdır: kaynak bu arada değiştiyse 409.

// Hatalar.
var (
	// ErrNoUpdate örnek için uygulanabilir bir güncelleme olmadığını söyler (kaynakta yeni sürüm yok, paket ya da kaynak kalktı).
	ErrNoUpdate = errors.New("bu paket için güncelleme yok")
	// ErrUpdateStale kullanıcının gördüğü hedef özet artık kaynaktaki güncel özetle uyuşmuyor.
	ErrUpdateStale = errors.New("kaynak değişti: gördüğün fark güncel değil, farkı yeniden incele")
)

// UpdateInfo bir güncellemenin özetidir (ajanlara da gösterilir; gizli değer içermez).
type UpdateInfo struct {
	Version string `json:"version"`
	Digest  string `json:"digest"`
	// SameVersion sürüm aynı ama içerik (özet) farklıysa doğrudur ("Aynı sürüm, içerik değişmiş").
	SameVersion bool `json:"same_version"`
}

// UpdateStatus bir örneğin güncelleme durumudur: Available doluysa güncelleme var; SourceGone paket ya da kaynak artık yoksa doğrudur ("Kaynakta artık yok", yalnız bilgi).
type UpdateStatus struct {
	Available  *UpdateInfo
	SourceGone bool
}

// details bütün kaynaklardaki paket klasörlerini çözer (arama yenilemesi YOK: yalnız önbellekteki hâl).
func (r *Registry) details(ctx context.Context) []Detail {
	entries, err := r.entries(ctx)
	if err != nil {
		return nil
	}
	out := make([]Detail, 0, len(entries))
	for _, e := range entries {
		out = append(out, resolve(e))
	}
	return out
}

// computeUpdate bir örnek için güncelleme durumunu ve hedef paketi hesaplar.
func computeUpdate(instance domain.PackageInstance, details []Detail) (UpdateStatus, *Detail) {
	var best *Detail
	found := false
	for i := range details {
		d := &details[i]
		if d.Source != instance.Source || d.Name != instance.Name {
			continue
		}
		found = true
		if !d.Valid {
			continue
		}
		if best == nil {
			best = d
			continue
		}
		bv, be := ParseVersion(best.Version)
		dv, de := ParseVersion(d.Version)
		if be == nil && de == nil && dv.Compare(bv) > 0 {
			best = d
		}
	}
	if !found {
		return UpdateStatus{SourceGone: true}, nil
	}
	if best == nil {
		return UpdateStatus{}, nil
	}
	installed, installedErr := ParseVersion(instance.Version)
	offered, offeredErr := ParseVersion(best.Version)
	if installedErr != nil || offeredErr != nil {
		// Semver olmayan sürüm (Docker Hub etiketi): yalnız AYNI etiketin içeriği (imaj özeti) değiştiyse güncelleme vardır; başka etiket kullanıcının seçimidir, güncelleme sayılmaz.
		if best.Version == instance.Version && best.Digest != "" && best.Digest != instance.Digest {
			return UpdateStatus{Available: &UpdateInfo{Version: best.Version, Digest: best.Digest, SameVersion: true}}, best
		}
		return UpdateStatus{}, nil
	}
	switch cmp := offered.Compare(installed); {
	case cmp > 0:
		return UpdateStatus{Available: &UpdateInfo{Version: best.Version, Digest: best.Digest}}, best
	case cmp == 0 && best.Digest != "" && best.Digest != instance.Digest:
		return UpdateStatus{Available: &UpdateInfo{Version: best.Version, Digest: best.Digest, SameVersion: true}}, best
	}
	return UpdateStatus{}, nil
}

// UpdateStatuses örneklerin güncelleme durumlarını tek tarama ile hesaplar (örnek kimliğine göre).
func (s *Service) UpdateStatuses(ctx context.Context, instances []domain.PackageInstance) map[string]UpdateStatus {
	out := make(map[string]UpdateStatus, len(instances))
	if len(instances) == 0 {
		return out
	}
	details := s.cfg.Registry.details(ctx)
	for _, instance := range instances {
		status, _ := computeUpdate(instance, s.updateDetails(ctx, instance, details))
		if IsExternalSource(instance.Source) && status.SourceGone {
			status = UpdateStatus{} // dış kaynak kapalıysa ya da ulaşılamıyorsa "kaynakta yok" denmez: bilinmiyor
		}
		out[instance.ID] = status
	}
	return out
}

// updateDetails bir örnek için güncelleme adayı paketleridir: doğrulanmış kaynaklarda taranmış liste, doğrulanmamış dış kaynaklarda örneğin kendi parametreleriyle üretilen aday (kaynak açıksa;
// kapalıysa hiç istek atılmaz ve aday yoktur).
func (s *Service) updateDetails(ctx context.Context, instance domain.PackageInstance, details []Detail) []Detail {
	if !IsExternalSource(instance.Source) {
		return details
	}
	if candidate, ok := s.cfg.Registry.updateCandidate(ctx, instance.Source, instance.Name, instance.Version, instance.Params); ok {
		return []Detail{candidate}
	}
	return nil
}

// FileDiff bir dosyanın metin farkıdır.
type FileDiff struct {
	Path string `json:"path"`
	TextDiff
}

// FileChanges paket dosyalarının değişimidir (yalnız adlar; içerik karşılaştırması özetledir).
type FileChanges struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
	Changed []string `json:"changed"`
}

// ParamState bir parametrenin güncellemedeki durumudur: kept (değer korunuyor), new (varsayılanla ya da üretilerek gelir), new_required (güncelleme sayfasında doldurulmalı), removed (düşer).
type ParamState struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	State       string `json:"state"`
	Note        string `json:"note"`
	Description string `json:"description,omitempty"`
}

// UpdateVersion planın bir tarafının sürümüdür.
type UpdateVersion struct {
	Version     string `json:"version"`
	Digest      string `json:"digest"`
	Source      string `json:"source,omitempty"`
	SourceLabel string `json:"source_label,omitempty"`
}

// UpdatePlan güncelleme sayfasının içeriğidir: önce yetki artışları ve yapısal fark, sonra metin farkı, dosya değişimi, parametreler ve hedef sürümün kurulum özeti.
type UpdatePlan struct {
	Current     UpdateVersion  `json:"current"`
	Target      UpdateVersion  `json:"target"`
	SameVersion bool           `json:"same_version"`
	Permissions PermissionDiff `json:"permissions"`
	Manifest    TextDiff       `json:"manifest_diff"`
	Files       FileChanges    `json:"files"`
	// FileDiffs değişen compose dosyalarının metin farkıdır (her taraf 64 KiB ile sınırlı; dosya listesinin altında gösterilir).
	FileDiffs  []FileDiff   `json:"file_diffs"`
	Parameters []ParamState `json:"parameters"`
	// Inputs güncelleme sayfasında doldurulması gereken yeni zorunlu parametrelerdir (gizli olanlar yalnız panelde girilir).
	Inputs []Parameter `json:"inputs"`
	Sheet  Sheet       `json:"sheet"`
}

// fileHashes verilen göreli dosyaların içerik özetlerini verir.
func fileHashes(root string, rels []string) (map[string]string, error) {
	out := make(map[string]string, len(rels))
	for _, rel := range rels {
		file, err := os.Open(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("%s okunamadı: %v", rel, causeOf(err))
		}
		hash := sha256.New()
		_, copyErr := io.Copy(hash, file)
		file.Close()
		if copyErr != nil {
			return nil, fmt.Errorf("%s okunamadı: %v", rel, causeOf(copyErr))
		}
		out[rel] = hex.EncodeToString(hash.Sum(nil))
	}
	return out, nil
}

// oldFiles örneğin onaylanan dosya kümesidir (kayıtlı değilse klasördeki .env dışı dosyalar).
func (s *Service) oldFiles(instance domain.PackageInstance, dir string) ([]string, error) {
	if len(instance.Files) > 0 {
		return append([]string(nil), instance.Files...), nil
	}
	tree, _, err := scanDir(dir)
	if err != nil {
		return nil, err
	}
	var rels []string
	for _, rel := range tree.filePaths() {
		if filepath.Base(rel) != ".env" {
			rels = append(rels, rel)
		}
	}
	return rels, nil
}

func diffFiles(oldRoot string, oldRels []string, newRoot string, newRels []string) (FileChanges, error) {
	oldHashes, err := fileHashes(oldRoot, oldRels)
	if err != nil {
		return FileChanges{}, err
	}
	newHashes, err := fileHashes(newRoot, newRels)
	if err != nil {
		return FileChanges{}, err
	}
	out := FileChanges{Added: []string{}, Removed: []string{}, Changed: []string{}}
	for rel, hash := range newHashes {
		switch previous, existed := oldHashes[rel]; {
		case !existed:
			out.Added = append(out.Added, rel)
		case previous != hash:
			out.Changed = append(out.Changed, rel)
		}
	}
	for rel := range oldHashes {
		if _, kept := newHashes[rel]; !kept {
			out.Removed = append(out.Removed, rel)
		}
	}
	sort.Strings(out.Added)
	sort.Strings(out.Removed)
	sort.Strings(out.Changed)
	return out, nil
}

// manifestText paket klasöründeki bildirim dosyasının metnini ve adını verir.
func manifestText(dir string) (string, string) {
	path, err := findManifest(dir)
	if err != nil {
		return "", ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", filepath.Base(path)
	}
	return string(data), filepath.Base(path)
}

// updateTarget örneğin hedef paketini ve durumunu verir; güncelleme yoksa ErrNoUpdate.
func (s *Service) updateTarget(ctx context.Context, instance domain.PackageInstance) (*Detail, UpdateStatus, error) {
	status, target := computeUpdate(instance, s.updateDetails(ctx, instance, s.cfg.Registry.details(ctx)))
	if target == nil || status.Available == nil {
		return nil, status, ErrNoUpdate
	}
	return target, status, nil
}

// carryOver yeni sürüme taşınacak mevcut değerleri verir: eski sürümde GİZLİ olup yenide gizli olmayan bir parametrenin eski değeri ASLA taşınmaz (gizli değer düz parametreye sızmasın; yeni parametre gibi
// ele alınır: zorunluysa yeniden girilir, değilse yeni varsayılan kullanılır).
func carryOver(oldPkg, newPkg *Package, existing map[string]string) map[string]string {
	oldType := map[string]string{}
	for _, p := range oldPkg.Parameters {
		oldType[p.Name] = p.Type
	}
	out := make(map[string]string, len(existing))
	for k, v := range existing {
		out[k] = v
	}
	for _, p := range newPkg.Parameters {
		if oldType[p.Name] == ParamSecret && p.Type != ParamSecret {
			delete(out, p.Name)
		}
	}
	return out
}

// paramStates mevcut örneğin değerlerine göre yeni parametrelerin durumunu ve doldurulması gerekenleri çıkarır. Gizli değerler hiçbir yerde yoktur.
func paramStates(oldPkg, newPkg *Package, existing map[string]string) ([]ParamState, []Parameter) {
	oldType := map[string]string{}
	for _, p := range oldPkg.Parameters {
		oldType[p.Name] = p.Type
	}
	existing = carryOver(oldPkg, newPkg, existing)
	newNames := map[string]bool{}
	var states []ParamState
	var inputs []Parameter
	for _, p := range newPkg.Parameters {
		newNames[p.Name] = true
		state := ParamState{Name: p.Name, Type: p.Type, Description: p.Description}
		_, hasValue := existing[p.Name]
		_, existed := oldType[p.Name]
		wasSecret := oldType[p.Name] == ParamSecret && p.Type != ParamSecret
		switch {
		case existed && hasValue && existing[p.Name] != "":
			state.State = "kept"
			state.Note = "değer korunuyor"
		case wasSecret && p.IsRequired() && p.Default == nil:
			state.State = "new_required"
			state.Note = "gizli değer taşınmıyor, yeniden girin (artık gizli değil)"
			inputs = append(inputs, p)
		case wasSecret:
			state.State = "new"
			state.Note = "gizli değer taşınmıyor; artık gizli değil, yeni varsayılan kullanılacak"
		case p.Type == ParamSecret && p.Generate:
			state.State = "new"
			state.Note = "yeni gizli değer üretilecek"
		case p.Type == ParamSecret:
			if p.IsRequired() {
				state.State = "new_required"
				state.Note = "yeni gizli değer gerekiyor"
				inputs = append(inputs, p)
			} else {
				state.State = "new"
				state.Note = "yeni gizli parametre (isteğe bağlı)"
			}
		case p.IsRequired() && p.Default == nil:
			state.State = "new_required"
			state.Note = "yeni zorunlu parametre: değer gerekiyor"
			inputs = append(inputs, p)
		default:
			state.State = "new"
			state.Note = "varsayılanla eklenecek"
			if p.Default != nil && p.Type != ParamSecret {
				state.Note = "varsayılanla eklenecek: " + defaultText(p.Default)
			}
		}
		states = append(states, state)
	}
	for _, p := range oldPkg.Parameters {
		if !newNames[p.Name] {
			states = append(states, ParamState{Name: p.Name, Type: p.Type, State: "removed", Note: "yeni sürümde yok: düşer"})
		}
	}
	return states, inputs
}

// PlanUpdate bir örneğin güncelleme sayfasını hazırlar (okuma: hiçbir şey değişmez). Güncelleme yoksa ErrNoUpdate.
func (s *Service) PlanUpdate(ctx context.Context, id string) (UpdatePlan, error) {
	instance, err := s.Instance(ctx, id)
	if err != nil {
		return UpdatePlan{}, err
	}
	target, status, err := s.updateTarget(ctx, instance)
	if err != nil {
		return UpdatePlan{}, err
	}
	oldPkg, dir, err := s.loadPackage(instance)
	if err != nil {
		return UpdatePlan{}, err
	}
	newPkg := target.Manifest
	plan := UpdatePlan{
		Current:     UpdateVersion{Version: instance.Version, Digest: instance.Digest, Source: instance.Source},
		Target:      UpdateVersion{Version: target.Version, Digest: target.Digest, Source: target.Source, SourceLabel: target.SourceLabel},
		SameVersion: status.Available.SameVersion,
		Permissions: DiffPackages(oldPkg, dir, newPkg, target.Dir),
	}
	oldText, oldName := manifestText(dir)
	newText, newName := manifestText(target.Dir)
	plan.Manifest = UnifiedDiff(oldText, newText, oldName+" ("+instance.Version+")", newName+" ("+target.Version+")")
	oldRels, err := s.oldFiles(instance, dir)
	if err != nil {
		return plan, err
	}
	tree, _, err := scanDir(target.Dir)
	if err != nil {
		return plan, err
	}
	if plan.Files, err = diffFiles(dir, oldRels, target.Dir, tree.filePaths()); err != nil {
		return plan, err
	}
	plan.FileDiffs = []FileDiff{}
	for _, capability := range newPkg.Provides {
		if capability.Type != CapApp || capability.App == nil || !containsString(plan.Files.Changed, capability.App.Compose) {
			continue
		}
		oldData, oldErr := readInside(dir, capability.App.Compose)
		newData, newErr := readInside(target.Dir, capability.App.Compose)
		if oldErr != nil || newErr != nil {
			continue
		}
		plan.FileDiffs = append(plan.FileDiffs, FileDiff{Path: capability.App.Compose, TextDiff: UnifiedDiff(string(oldData), string(newData), capability.App.Compose+" ("+instance.Version+")", capability.App.Compose+" ("+target.Version+")")})
	}
	plan.FileDiffs = append(plan.FileDiffs, buildContextDiffs(dir, target.Dir, newPkg, plan.Files, plan.FileDiffs, instance.Version, target.Version)...)
	existing, err := s.storedValues(instance, oldPkg, s.appTargets(dir, oldPkg))
	if err != nil {
		return plan, err
	}
	plan.Parameters, plan.Inputs = paramStates(oldPkg, newPkg, existing.Values)
	if plan.Inputs == nil {
		plan.Inputs = []Parameter{}
	}
	if plan.Parameters == nil {
		plan.Parameters = []ParamState{}
	}
	sheet, err := s.SheetWith(ctx, target.Source, target.Name, target.Version, instance.Params)
	if err == nil {
		plan.Sheet = sheet
	}
	return plan, nil
}

// UpdateInput güncellemenin uygulanma isteğidir: TargetDigest kullanıcının gördüğü hedef özet; Params ve Secrets yeni parametreler için (gizli yalnız panelden gelir).
type UpdateInput struct {
	TargetDigest string
	Params       map[string]string
	Secrets      map[string]string
}

// appSignature app yeteneklerinin launcher/yığın kayıtlarını etkileyen kısmıdır: aynıysa kayıtlar yerinde kalır, değiştiyse yeniden oluşturulur.
func appSignature(pkg *Package) string {
	var parts []string
	for _, capability := range pkg.Provides {
		if capability.Type == CapApp && capability.App != nil {
			app := capability.App
			parts = append(parts, strings.Join([]string{capability.ID, app.Compose, app.StopPolicy, strings.Join(app.Services, ",")}, "|"))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return pkg.Title + "|" + pkg.Description + "||" + strings.Join(parts, ";")
}

func mcpIDs(pkg *Package) string {
	var ids []string
	for _, capability := range pkg.Provides {
		if capability.Type == CapMCP {
			ids = append(ids, capability.ID)
		}
	}
	return strings.Join(ids, ",")
}

func hasCapability(pkg *Package, kind string) bool {
	for _, capability := range pkg.Provides {
		if capability.Type == kind {
			return true
		}
	}
	return false
}

// removeKinds örneğin nesnelerinden pred'in seçtiklerini ters sırada siler.
func (s *Service) removeKinds(ctx context.Context, instanceID string, pred func(kind string) bool) error {
	objects, err := s.cfg.Repo.PackageObjects(ctx, instanceID)
	if err != nil {
		return err
	}
	for i := len(objects) - 1; i >= 0; i-- {
		object := objects[i]
		if !pred(object.Kind) {
			continue
		}
		switch object.Kind {
		case ObjectStack:
			err = s.cfg.Platform.DeleteStack(ctx, object.ObjectID)
		case ObjectLauncher:
			err = s.cfg.Platform.DeleteLauncher(ctx, object.ObjectID)
		case ObjectConnector:
			err = s.cfg.Platform.DeleteConnector(ctx, object.ObjectID)
		default:
			err = s.cfg.Platform.DeleteCatalogObject(ctx, object.Kind, object.ObjectID)
		}
		if err != nil {
			return fmt.Errorf("%s %s silinemedi: %v", object.Kind, object.ObjectID, err)
		}
		if err = s.cfg.Repo.RemovePackageObject(ctx, instanceID, object.Kind, object.ObjectID); err != nil {
			return err
		}
	}
	return nil
}

// syncObjects örneğin nesnelerini from paketinden to paketine geçirir: app launcher/yığınları imza aynıysa yerinde kalır (dosyalar yerinde değiştiği için yeniden oluşturma başlatmada yapılır), değiştiyse
// yeniden kurulur; katalog nesneleri her zaman yenilenir; bağlayıcı kayıtları yetenek kimlikleri aynıysa YERİNDE güncellenir (gösterim ve yazma onayı ayarları korunur), değiştiyse silinip yeniden
// oluşturulur (bu ayarlar kaybolur). Yeni launcher/bağlayıcı eşlemelerini döner.
func (s *Service) syncObjects(ctx context.Context, instance domain.PackageInstance, from, to *Package, dir string, params *ResolvedParams) (map[string][]string, map[string]string, error) {
	appSame := appSignature(from) == appSignature(to)
	mcpSame := mcpIDs(from) == mcpIDs(to)
	if !appSame {
		if err := s.removeKinds(ctx, instance.ID, func(kind string) bool { return kind == ObjectLauncher || kind == ObjectStack }); err != nil {
			return nil, nil, err
		}
	}
	if hasCapability(from, CapCatalog) {
		if err := s.removeKinds(ctx, instance.ID, func(kind string) bool {
			return kind != ObjectLauncher && kind != ObjectStack && kind != ObjectConnector
		}); err != nil {
			return nil, nil, err
		}
	}
	if !mcpSame {
		if err := s.removeKinds(ctx, instance.ID, func(kind string) bool { return kind == ObjectConnector }); err != nil {
			return nil, nil, err
		}
	}
	objects, err := s.cfg.Repo.PackageObjects(ctx, instance.ID)
	if err != nil {
		return nil, nil, err
	}
	position := 0
	for _, object := range objects {
		if object.Position > position {
			position = object.Position
		}
	}
	record := func(kind, id string) error {
		position++
		return s.cfg.Repo.AddPackageObject(ctx, domain.PackageObject{InstanceID: instance.ID, Kind: kind, ObjectID: id, Position: position})
	}
	short, project := instance.ShortID, "as-"+instance.ShortID
	if !appSame {
		for _, target := range s.appTargets(dir, to) {
			app := target.capability.App
			var ids []string
			for _, service := range app.Services {
				name := fmt.Sprintf("%s · %s", to.Title, short)
				if len(app.Services) > 1 {
					name = fmt.Sprintf("%s · %s · %s", to.Title, service, short)
				}
				id, createErr := s.cfg.Platform.CreateLauncher(ctx, LauncherSpec{
					Name: name, Description: objectDescription(instance.Source, to), Dir: target.dir, ComposeFile: target.file, Project: project, Service: service,
					StopPolicy: app.StopPolicy, Tags: []string{"marketplace", short},
				})
				if createErr != nil {
					return nil, nil, fmt.Errorf("launcher oluşturulamadı: %v", createErr)
				}
				if err = record(ObjectLauncher, id); err != nil {
					return nil, nil, err
				}
				ids = append(ids, id)
			}
			if len(ids) > 1 {
				stackID, stackErr := s.cfg.Platform.CreateStack(ctx, fmt.Sprintf("%s · %s", to.Title, short), objectDescription(instance.Source, to), ids)
				if stackErr != nil {
					return nil, nil, fmt.Errorf("yığın oluşturulamadı: %v", stackErr)
				}
				if err = record(ObjectStack, stackID); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	for _, capability := range to.Provides {
		if capability.Type != CapCatalog {
			continue
		}
		bundle, readErr := readInside(dir, capability.Catalog.Bundle)
		if readErr != nil {
			return nil, nil, readErr
		}
		created, applyErr := s.cfg.Platform.ApplyCatalog(ctx, CatalogRequest{InstanceID: instance.ID, ShortID: short, Name: fmt.Sprintf("%s · %s", to.Title, short), Bundle: bundle})
		for _, object := range created {
			if err = record(object.Kind, object.ID); err != nil {
				return nil, nil, err
			}
		}
		if applyErr != nil {
			return nil, nil, fmt.Errorf("katalog uygulanamadı: %v", applyErr)
		}
	}
	if mcpSame {
		objects, err = s.cfg.Repo.PackageObjects(ctx, instance.ID)
		if err != nil {
			return nil, nil, err
		}
		// Yetenek kimliği paketle uyuşmayan (yarım kalan eski güncellemeden) bağlayıcılar silinir; eksik olan aşağıda oluşturulur.
		for _, id := range s.foreignConnectors(ctx, to, objects) {
			_ = s.cfg.Platform.DeleteConnector(ctx, id) // kaydı zaten yoksa hata önemsizdir: nesne satırı yine de kaldırılır
			if err = s.cfg.Repo.RemovePackageObject(ctx, instance.ID, ObjectConnector, id); err != nil {
				return nil, nil, err
			}
		}
		objects, err = s.cfg.Repo.PackageObjects(ctx, instance.ID)
		if err != nil {
			return nil, nil, err
		}
		ids := s.connectorsByCap(ctx, to, objects)
		for _, capability := range to.Provides {
			if capability.Type != CapMCP {
				continue
			}
			rec, renderErr := renderConnector(instance, dir, capability, params)
			if renderErr == nil && ids[capability.ID] == "" {
				// Kaydı eksik bağlayıcı (çökme ya da yarım eşitleme) yeniden oluşturulur; sağlam olanlar yerinde güncellenir ve ayarları korunur.
				id, createErr := s.cfg.Platform.CreateConnector(ctx, rec, short)
				if createErr != nil {
					return nil, nil, fmt.Errorf("bağlayıcı oluşturulamadı: %v", createErr)
				}
				if err = record(ObjectConnector, id); err != nil {
					_ = s.cfg.Platform.DeleteConnector(ctx, id)
					return nil, nil, err
				}
				continue
			}
			if renderErr == nil {
				renderErr = s.cfg.Platform.UpdateConnector(ctx, ids[capability.ID], rec)
			}
			if renderErr != nil {
				return nil, nil, fmt.Errorf("bağlayıcı yapılandırması güncellenemedi: %v", renderErr)
			}
		}
	} else {
		for _, capability := range to.Provides {
			if capability.Type != CapMCP {
				continue
			}
			rec, renderErr := renderConnector(instance, dir, capability, params)
			if renderErr != nil {
				return nil, nil, fmt.Errorf("bağlayıcı yapılandırması üretilemedi: %v", renderErr)
			}
			id, createErr := s.cfg.Platform.CreateConnector(ctx, rec, short)
			if createErr != nil {
				return nil, nil, fmt.Errorf("bağlayıcı oluşturulamadı: %v", createErr)
			}
			if err = record(ObjectConnector, id); err != nil {
				_ = s.cfg.Platform.DeleteConnector(ctx, id)
				return nil, nil, err
			}
		}
	}
	objects, err = s.cfg.Repo.PackageObjects(ctx, instance.ID)
	if err != nil {
		return nil, nil, err
	}
	return s.launchersByApp(to, objects), s.connectorsByCap(ctx, to, objects), nil
}

// envRels bir paketin .env dosyalarının örnek köküne göre göreli yollarıdır.
func (s *Service) envRels(dir string, pkg *Package) []string {
	var rels []string
	for _, envDir := range envDirs(dir, pkg, s.appTargets(dir, pkg)) {
		rel, err := filepath.Rel(dir, filepath.Join(envDir, ".env"))
		if err == nil {
			rels = append(rels, filepath.ToSlash(rel))
		}
	}
	return rels
}

// backupFiles rels'teki dosyaları src'den dst'ye (aynı göreli yolla, aynı izinle) kopyalar.
func backupFiles(src, dst string, rels []string) error {
	for _, rel := range rels {
		from := filepath.Join(src, filepath.FromSlash(rel))
		info, err := os.Lstat(from)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%s yedeklenemedi", rel)
		}
		data, err := os.ReadFile(from)
		if err != nil {
			return fmt.Errorf("%s yedeklenemedi: %v", rel, causeOf(err))
		}
		to := filepath.Join(dst, filepath.FromSlash(rel))
		if err = os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		if err = os.WriteFile(to, data, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

// restoreFiles önceki sürümün dosyalarını geri koyar: yeni sürümün yalnız-yeni dosyaları silinir, yedekteki dosyalar yerine yazılır. Örnek klasöründeki ÖTEKİ dosyalara (konteynerin yazdığı veri) dokunulmaz.
func restoreFiles(dir, bak string, oldRels, newRels, oldEnv, newEnv []string) error {
	keep := map[string]bool{}
	for _, rel := range append(append([]string(nil), oldRels...), oldEnv...) {
		keep[rel] = true
	}
	for _, rel := range append(append([]string(nil), newRels...), newEnv...) {
		if !keep[rel] {
			_ = os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
		}
	}
	return backupFiles(bak, dir, append(append([]string(nil), oldRels...), oldEnv...))
}

func containsRel(list []string, rel string) bool {
	for _, item := range list {
		if item == rel {
			return true
		}
	}
	return false
}

// updateState güncellemenin geri alınması için gereken her şeydir.
type updateState struct {
	original         domain.PackageInstance
	oldPkg, newPkg   *Package
	oldParams        ResolvedParams
	newParams        ResolvedParams
	oldRels, newRels []string
	oldEnv, newEnv   []string
	bak, dir         string
	target           *Detail
}

// restoreFailedError geri yüklemesi başarısız olmuş (failed + işaretli) örnek için kesin hatayı verir: "güncelleme sürüyor" demek yanıltıcıdır, tek çıkış kaldırıp yeniden kurmaktır.
func restoreFailedError(instance domain.PackageInstance) error {
	if instance.UpdateMarker != nil && instance.Status == domain.PackageFailed {
		return ErrRestoreFailed
	}
	return nil
}

// firstError ilk boş olmayan hatayı döner.
func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// marker güncelleme işaretidir: geri dönülecek sürüm ve özet ile hedef sürüm, özet ve dosya listesi.
func (st *updateState) marker() *domain.UpdateMarker {
	return &domain.UpdateMarker{FromVersion: st.original.Version, FromDigest: st.original.Digest, ToVersion: st.target.Version, ToDigest: st.target.Digest, ToFiles: st.newRels}
}

// secretParamNames paketin gizli parametrelerinin adlarıdır.
func secretParamNames(pkg *Package) []string {
	var names []string
	for _, p := range pkg.Parameters {
		if p.Type == ParamSecret {
			names = append(names, p.Name)
		}
	}
	return names
}

// unionStrings iki listenin birleşimidir (sıra korunur).
func unionStrings(a, b []string) []string {
	out := append([]string(nil), a...)
	for _, item := range b {
		if !containsString(out, item) {
			out = append(out, item)
		}
	}
	return out
}

// ApplyUpdate güncellemeyi uygular. Eşzamanlı kısım doğrular, yedek alır, "güncelleme sürüyor" işaretini yazar, dosyaları ve nesneleri yeni sürüme geçirir ve örneği "installing" olarak HEMEN döner;
// başlatma ve hazır olma arka planda sürer. Örnek kaydı hazır olana dek ESKİ sürüm ve özette kalır (işaret hedefi tarif eder); yalnız başarıda yeni sürüm ve özet yazılır ve işaret silinir. Başarısız olursa
// (başlamadı, hazır olmadı, bağlayıcı ilk tools/list'e ulaşmadı) önceki dosyalar ve nesneler geri konur, örnek önceki sürümde yeniden başlatılır ve hata örneğe yazılır (UpdateError). Sunucu yarıda
// kapanırsa açılışta ResumeUpdates aynı geri yüklemeyi yapar. Elle geri alma düğmesi yoktur.
func (s *Service) ApplyUpdate(ctx context.Context, id string, in UpdateInput) (domain.PackageInstance, error) {
	ctx = context.WithoutCancel(ctx)
	instance, err := s.Instance(ctx, id)
	if err != nil {
		return instance, err
	}
	defer s.lock("instance:" + instance.ID)()
	instance, err = s.Instance(ctx, id)
	if err != nil {
		return instance, err
	}
	if err = restoreFailedError(instance); err != nil {
		return instance, err
	}
	if instance.Status == domain.PackageInstalling || instance.UpdateMarker != nil || s.hasJob(instance.ID) {
		return instance, ErrBusy
	}
	if strings.TrimSpace(in.TargetDigest) == "" {
		return instance, fmt.Errorf("%w: target_digest gerekli (güncelleme sayfasında gördüğün hedef özet)", ErrBadParameter)
	}
	target, _, err := s.updateTarget(ctx, instance)
	if err != nil {
		return instance, err
	}
	// Kullanıcının gördüğü özet kaynaktaki güncel özetle ve diskteki içerikle aynı olmalı.
	disk, err := Digest(target.Dir)
	if err != nil {
		return instance, err
	}
	if in.TargetDigest != target.Digest || disk != target.Digest {
		return instance, ErrUpdateStale
	}
	// Hedef sürümün uzak adresi de kurulumdaki gibi çözülüp genel adrese çözüldüğü doğrulanır: kaynakta sonradan iç bir adrese çevrilen sürüm uygulanmaz.
	// Çözülen adres genel değilse "Desteklenmeyen uzak adres" (422); DNS hatası kurulumdaki geçici hatadır (biraz sonra yeniden dene).
	if err = s.checkRemoteHosts(ctx, *target); err != nil {
		return instance, err
	}
	oldPkg, dir, err := s.loadPackage(instance)
	if err != nil {
		return instance, err
	}
	oldTargets := s.appTargets(dir, oldPkg)
	existing, err := s.storedValues(instance, oldPkg, oldTargets)
	if err != nil {
		return instance, err
	}
	newPkg := target.Manifest
	// Eski sürümde gizli olup yenide gizli olmayan parametrenin eski değeri taşınmaz (bkz. carryOver).
	resolved, err := resolveParams(newPkg, in.Params, in.Secrets, carryOver(oldPkg, newPkg, existing.Values))
	if err != nil {
		return instance, err
	}
	if err = s.checkRequirements(ctx, newPkg); err != nil {
		return instance, err
	}
	oldRels, err := s.oldFiles(instance, dir)
	if err != nil {
		return instance, err
	}
	// Yeni sürümün dosya listesi kopyalamadan ÖNCE taranır: işaret ve (kopyalama yarıda kalırsa) temizlik onu kullanır.
	tree, _, err := scanDir(target.Dir)
	if err != nil {
		return instance, err
	}
	newRels := tree.filePaths()
	st := &updateState{
		original: instance, oldPkg: oldPkg, newPkg: newPkg, newParams: resolved, oldRels: oldRels, newRels: newRels, dir: dir, target: target,
		oldParams: ResolvedParams{Values: existing.Values, Public: existing.Public, SecretNames: instance.SecretNames},
		oldEnv:    s.envRels(dir, oldPkg), newEnv: s.envRels(dir, newPkg), bak: filepath.Join(s.cfg.InstancesDir, instance.ShortID+".bak"),
	}
	// Yedek: önceki sürümün onaylı dosyaları ve .env; yeni sürüm ayağa kalkana dek durur.
	_ = os.RemoveAll(st.bak)
	if err = os.MkdirAll(st.bak, 0o700); err != nil {
		return instance, fmt.Errorf("yedek klasörü oluşturulamadı: %v", causeOf(err))
	}
	if err = backupFiles(dir, st.bak, append(append([]string(nil), oldRels...), st.oldEnv...)); err != nil {
		_ = os.RemoveAll(st.bak)
		return instance, err
	}
	// "Güncelleme sürüyor" işareti dosyalara dokunmadan ÖNCE yazılır. Kayıt ESKİ sürüm ve özette kalır; gizli parametre adları yeni sürümün adlarıyla birleşir (güncelleme sırasında yeni gizli değerler de maskelenir).
	inProgress := instance
	inProgress.Status, inProgress.StatusReason, inProgress.UpdateError = domain.PackageInstalling, "güncelleniyor", ""
	inProgress.SecretNames = unionStrings(instance.SecretNames, resolved.SecretNames)
	inProgress.UpdateMarker = st.marker()
	if err = s.cfg.Repo.SavePackageInstance(ctx, &inProgress); err != nil {
		_ = os.RemoveAll(st.bak)
		return instance, err
	}
	s.invalidateSecrets()
	// undo dosyaları (ve objects doluysa nesneleri) önceki sürüme döndürür. Geri alma başarısız olursa tek sağlam kopya yedektir: yedek ve işaret KALIR (örnek failed; sonraki açılışta recoverUpdate yeniden
	// dener, süpürme işaretli örneğin yedeğini silmez). Başarılıysa işaret ve yedek silinir. Değişmez: geri yükleme başarılı olmadan hiçbir yol yedeği silmez (erken hatalar dahil).
	undo := func(updateError string, objects bool) domain.PackageInstance {
		filesErr := restoreFiles(dir, st.bak, oldRels, newRels, st.oldEnv, st.newEnv)
		var objectsErr error
		if objects {
			_, _, objectsErr = s.syncObjects(ctx, instance, newPkg, oldPkg, dir, &st.oldParams)
		}
		saved := instance
		saved.UpdateError = s.Scrub(redactor(&resolved)(updateError))
		if restoreErr := firstError(filesErr, objectsErr); restoreErr != nil {
			saved.Status, saved.StatusReason = domain.PackageFailed, s.Scrub(redactor(&resolved)(redactor(&st.oldParams)("önceki sürüm geri yüklenemedi: "+restoreErr.Error())))
			saved.UpdateMarker, saved.SecretNames = st.marker(), inProgress.SecretNames
			_ = s.cfg.Repo.SavePackageInstance(ctx, &saved)
			s.invalidateSecrets()
			return saved
		}
		// İşaret temizlenir ve eski durum geri yazılır; yedek yalnız bu yazma başarılıysa silinir (yoksa işaret kalır ve yedek olmadan kurtarma başarısız olurdu).
		if err := s.cfg.Repo.SavePackageInstance(ctx, &saved); err == nil {
			_ = os.RemoveAll(st.bak)
		}
		s.invalidateSecrets()
		return saved
	}
	failEarly := func(cause error) (domain.PackageInstance, error) {
		return undo(cause.Error(), false), cause
	}
	// Yeni dosyalar yerinde yazılır; yeni sürümde olmayan eski dosyalar silinir. Kopyalama yarıda kalırsa taranan liste kadar yeni dosya temizlenir.
	if _, err = copyPackage(target.Dir, dir); err != nil {
		return failEarly(fmt.Errorf("yeni sürüm kopyalanamadı: %v", err))
	}
	for _, rel := range oldRels {
		if !containsRel(newRels, rel) {
			_ = os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
		}
	}
	project := "as-" + instance.ShortID
	if copied, derr := DigestFiles(dir, newRels); derr != nil || copied != target.Digest {
		return failEarly(ErrUpdateStale)
	}
	for _, envDir := range envDirs(dir, newPkg, s.appTargets(dir, newPkg)) {
		if err = writeEnvFile(envDir, project, &resolved); err != nil {
			return failEarly(fmt.Errorf(".env yazılamadı: %v", causeOf(err)))
		}
	}
	for _, rel := range st.oldEnv {
		if !containsRel(st.newEnv, rel) {
			_ = os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
		}
	}
	launchers, connectors, err := s.syncObjects(ctx, inProgress, oldPkg, newPkg, dir, &resolved)
	if err != nil {
		// Nesneler yarım kaldı: önceki sürüme dönülür (dosyalar, nesneler, kayıt) ve örnek eski durumuyla kaydedilir.
		cause := fmt.Errorf("güncelleme uygulanamadı: %v", err)
		return undo(cause.Error(), true), cause
	}
	if !s.startJob(instance.ID, func(jobCtx context.Context) {
		s.finishUpdate(jobCtx, st, inProgress, launchers, connectors)
	}) {
		return undo("sunucu kapanıyor", true), errors.New("sunucu kapanıyor")
	}
	return inProgress, nil
}

// finishUpdate yeni sürümü başlatır ve doğrular; başarısızsa önceki sürümü geri koyup yeniden başlatır. inProgress kayıttaki (ESKİ sürümlü, işaretli) örnektir.
func (s *Service) finishUpdate(ctx context.Context, st *updateState, inProgress domain.PackageInstance, launchers map[string][]string, connectors map[string]string) {
	var failure string
	final := func(status, reason string, instance *domain.PackageInstance) bool {
		if status != domain.PackageReady {
			failure = firstNonEmpty(reason, "yeni sürüm hazır olmadı ("+status+")")
			return true
		}
		// Başarı: yeni sürüm ve özet, geçmiş satırı, yeni parametreler ve işaretin silinmesi "ready" durumuyla AYNI yazımda kalıcı olur.
		line := fmt.Sprintf("%s → %s güncellendi", st.original.Version, st.target.Version)
		if st.original.Version == st.target.Version {
			line = fmt.Sprintf("%s → %s güncellendi (içerik değişti)", st.original.Version, st.target.Version)
		}
		instance.Version, instance.Digest, instance.Files = st.target.Version, st.target.Digest, st.newRels
		instance.Params, instance.SecretNames = st.newParams.Public, st.newParams.SecretNames
		instance.History = append(append([]domain.InstanceEvent(nil), st.original.History...), domain.InstanceEvent{At: s.cfg.Now(), Text: line})
		instance.UpdateError, instance.UpdateMarker = "", nil
		return false
	}
	s.runWith(ctx, inProgress, st.newPkg, &st.newParams, s.appTargets(st.dir, st.newPkg), launchers, connectors, true, final)
	if ctx.Err() != nil {
		return // kapanış ya da kaldırma: işaret ve yedek kalır; açılışta ResumeUpdates önceki sürümü geri yükler (kaldırma her şeyi siler)
	}
	if failure == "" {
		// Yedek yalnız başarı yazımı doğrulandıktan sonra silinir: yazma başarısız olduysa kayıt hâlâ işaretlidir, yedek ve işaret kalır ve açılışta recoverUpdate önceki sürümü tutarlı biçimde geri koyar.
		saved, err := s.cfg.Repo.PackageInstance(context.Background(), st.original.ID)
		if err != nil || saved.UpdateMarker != nil || saved.Digest != st.target.Digest {
			if err == nil && saved.UpdateMarker != nil {
				// Kullanıcı örneğin neden hâlâ "installing" göründüğünü görsün (yazma yeniden denenir; başarısız olabilir).
				saved.StatusReason = unverifiedUpdateNote
				_ = s.cfg.Repo.SavePackageInstance(context.Background(), &saved)
			}
			return
		}
		_ = os.RemoveAll(st.bak)
		s.invalidateSecrets()
		return
	}
	s.rollbackUpdate(ctx, st, failure)
}

// restoreSpec önceki sürümü geri koymak için gereken bilgidir (güncelleme akışı ve açılış kurtarması aynı geri yüklemeyi kullanır).
type restoreSpec struct {
	instance         domain.PackageInstance // geri dönülecek (eski sürümlü, işaretsiz) örnek
	marker           *domain.UpdateMarker   // geri yükleme başarısız olursa kayıtta KALAN işaret (yedeğin sahibi olduğunu söyler)
	recovering       bool                   // açılış kurtarması: kayıtta işaret yoksa iş zaten yapılmıştır
	oldPkg, newPkg   *Package
	oldParams        ResolvedParams
	newSecrets       []string            // yeni sürümün gizli parametre adları (başarısız geri yüklemede kayıtta maskelenir)
	redact           func(string) string // hata metinlerinden gizli değerleri siler (boşsa eski parametrelerinki)
	oldRels, newRels []string
	oldEnv, newEnv   []string
	bak, dir         string
}

// restorePrevious dosyaları ve nesneleri önceki sürüme döndürür, hatayı örneğe yazar (işareti silerek) ve önceki sürümü yeniden başlatır; yedeği başarıdan sonra siler. Durum değiştiren bölüm örnek kilidi
// altındadır (ApplyUpdate gibi); hazır olma beklemesi kilitsizdir. Kilidi alınca örnek yeniden okunur: kaldırılmışsa ya da bağlam iptal edilmişse hiçbir şey yazılmaz (silinen kayıt dirilmez).
// Geri yükleme başarısız olursa örnek "failed" olur, işaret ve yedek KALIR (bir sonraki açılışta recoverUpdate yeniden dener).
func (s *Service) restorePrevious(ctx context.Context, rs restoreSpec, errorText string) {
	redact := rs.redact
	if redact == nil {
		redact = redactor(&rs.oldParams)
	}
	unlock, ok := s.lockCtx(ctx, "instance:"+rs.instance.ID)
	if !ok {
		return
	}
	released := false
	release := func() {
		if !released {
			released = true
			unlock()
		}
	}
	defer release()
	current, err := s.cfg.Repo.PackageInstance(context.Background(), rs.instance.ID)
	if err != nil || ctx.Err() != nil || (rs.recovering && current.UpdateMarker == nil) {
		return
	}
	restored := rs.instance
	restored.UpdateError = errorText
	restored.Status, restored.StatusReason = domain.PackageInstalling, "önceki sürüm geri yükleniyor"
	fail := func(cause error) {
		if ctx.Err() != nil {
			return // kapanış ya da kaldırma: başarısızlık yazılmaz (işaret ve yedek kalır; açılışta kurtarma yeniden dener, kaldırma her şeyi siler)
		}
		failed := rs.instance
		failed.UpdateError = errorText
		failed.Status, failed.StatusReason = domain.PackageFailed, s.Scrub(redact("önceki sürüm geri yüklenemedi: "+cause.Error()))
		failed.UpdateMarker = rs.marker // işaret ve yedek kalır
		failed.SecretNames = unionStrings(failed.SecretNames, rs.newSecrets)
		_ = s.cfg.Repo.SavePackageInstance(context.Background(), &failed)
		s.invalidateSecrets()
	}
	if err := restoreFiles(rs.dir, rs.bak, rs.oldRels, rs.newRels, rs.oldEnv, rs.newEnv); err != nil {
		fail(err)
		return
	}
	s.invalidateSecrets()
	launchers, connectors, err := s.syncObjects(ctx, restored, rs.newPkg, rs.oldPkg, rs.dir, &rs.oldParams)
	if err != nil {
		fail(err)
		return
	}
	// Dosyalar geri döndü: işaret silinir ve örnek (eski sürümlü) yeniden başlatılır.
	restored.UpdateMarker = nil
	_ = s.cfg.Repo.SavePackageInstance(context.Background(), &restored)
	release()
	result := s.runWith(ctx, restored, rs.oldPkg, &rs.oldParams, s.appTargets(rs.dir, rs.oldPkg), launchers, connectors, true, nil)
	if ctx.Err() != nil {
		return
	}
	if result.Status == domain.PackageReady || result.Status == domain.PackageNotReady {
		// Önceki sürüm geri kondu; yedek yalnız işaretin silindiği doğrulandıysa gider (işaret yazması başarısız olduysa açılışta kurtarma yedeğe ihtiyaç duyar).
		if saved, err := s.cfg.Repo.PackageInstance(context.Background(), rs.instance.ID); err == nil && saved.UpdateMarker == nil {
			_ = os.RemoveAll(rs.bak)
		}
	}
}

// rollbackUpdate başarısız güncellemeyi geri alır: hata metni gizli değer ve yol içermez. Geri alma başarısız olursa kayıtta işaret kalsın diye işaret hedef sürümden yeniden kurulur.
func (s *Service) rollbackUpdate(ctx context.Context, st *updateState, failure string) {
	redactNew, redactOld := redactor(&st.newParams), redactor(&st.oldParams)
	reason := s.Scrub(redactNew(failure))
	s.restorePrevious(ctx, restoreSpec{
		instance: st.original, marker: st.marker(), newSecrets: secretParamNames(st.newPkg), oldPkg: st.oldPkg, newPkg: st.newPkg, oldParams: st.oldParams, redact: func(text string) string { return redactNew(redactOld(text)) },
		oldRels: st.oldRels, newRels: st.newRels, oldEnv: st.oldEnv, newEnv: st.newEnv, bak: st.bak, dir: st.dir,
	}, "güncelleme başarısız, önceki sürüme ("+st.original.Version+") dönüldü: "+reason)
}

// unverifiedUpdateNote başarı yazımı doğrulanamayan güncellemede durum nedeni olarak yazılan sabit metindir.
const unverifiedUpdateNote = "Güncelleme kaydı doğrulanamadı; sunucu yeniden başlarsa eski sürüme dönülecek"

// restartedUpdateText sunucu güncelleme sırasında yeniden başladığında örneğe yazılan sabit metindir.
const restartedUpdateText = "Güncelleme sunucu yeniden başladığı için yarıda kaldı; eski sürüme dönüldü"

// ResumeUpdates açılışta güncelleme işareti taşıyan örnekleri bulur ve yarıda kalan güncellemeyi geri alır (rollbackUpdate ile aynı geri yükleme: yedekten dosyalar, nesneler eski pakete, eski sürüm
// yeniden başlatılır; UpdateError sabit bir metin olur). Bağlayıcı yöneticisi kurulduktan SONRA çağrılır (nesne geri yükleme bağlayıcı kayıtlarına dokunur). Her örnek için iptal edilebilir bir iş
// başlatılır; iş bitene dek beklemez.
func (s *Service) ResumeUpdates(ctx context.Context) {
	instances, err := s.cfg.Repo.PackageInstances(ctx)
	if err != nil {
		return
	}
	for _, instance := range instances {
		if instance.UpdateMarker == nil {
			continue
		}
		instance := instance
		s.startJob(instance.ID, func(jobCtx context.Context) { s.recoverUpdate(jobCtx, instance) })
	}
}

// recoverUpdate yarıda kalmış bir güncellemeyi diskteki yedekten geri alır. Kilit yalnız durum değiştiren bölümde (restorePrevious içinde) alınır; hazır olma beklemesi kilitsizdir.
func (s *Service) recoverUpdate(ctx context.Context, instance domain.PackageInstance) {
	dir := s.instanceDir(instance.ShortID)
	bak := filepath.Join(s.cfg.InstancesDir, instance.ShortID+".bak")
	marker := instance.UpdateMarker
	oldParams := ResolvedParams{Values: map[string]string{}, Public: map[string]string{}}
	fail := func(reason string) {
		failed := instance
		failed.UpdateError = restartedUpdateText
		failed.Status, failed.StatusReason = domain.PackageFailed, s.Scrub(redactor(&oldParams)("önceki sürüm geri yüklenemedi: "+reason))
		unlock, ok := s.lockCtx(ctx, "instance:"+instance.ID)
		if !ok {
			return
		}
		defer unlock()
		if current, err := s.cfg.Repo.PackageInstance(context.Background(), instance.ID); err != nil || ctx.Err() != nil || current.UpdateMarker == nil {
			return // kaldırılmış ya da başkası halletmiş: kayıt dirilmez
		}
		_ = s.cfg.Repo.SavePackageInstance(context.Background(), &failed) // işaret ve yedek kalır
	}
	oldPkg, problems := LoadManifest(bak)
	if oldPkg == nil {
		fail(fmt.Sprintf("yedek okunamadı: %v", problems))
		return
	}
	// Eski değerler yedekteki .env'den okunur.
	oldEnv := s.envRels(dir, oldPkg)
	if len(oldEnv) > 0 {
		if data, err := os.ReadFile(filepath.Join(bak, filepath.FromSlash(oldEnv[0]))); err == nil {
			if vars, parseErr := ParseEnvFile(string(data)); parseErr == nil {
				for _, p := range oldPkg.Parameters {
					oldParams.Values[p.Name] = vars[p.Name]
					if p.Type != ParamSecret {
						oldParams.Public[p.Name] = vars[p.Name]
					}
				}
			}
		}
	}
	oldParams.SecretNames = secretParamNames(oldPkg)
	// Eski kayıtlarda (Files boş) yedeğin tamamı geri konur: yedek zaten yalnız önceki sürümün dosyalarını ve .env'i taşır.
	oldRels := instance.Files
	if len(oldRels) == 0 {
		oldRels = backupRels(bak)
	}
	// Yeni sürümün bildirimi dosyalar tam yazılmadan yarıda kesildiyse okunamayabilir: eski bildirimle devam edilir (nesne eşitlemesi yapılacak bir şey bulmaz).
	newPkg, _ := LoadManifest(dir)
	if newPkg == nil {
		newPkg = oldPkg
	}
	restored := instance
	restored.SecretNames = oldParams.SecretNames
	newEnv, newSecrets := s.envRels(dir, newPkg), secretParamNames(newPkg)
	s.restorePrevious(ctx, restoreSpec{
		instance: restored, marker: marker, newSecrets: newSecrets, recovering: true, oldPkg: oldPkg, newPkg: s.recoveryFrom(oldPkg), oldParams: oldParams, oldRels: oldRels, newRels: marker.ToFiles, oldEnv: oldEnv, newEnv: newEnv, bak: bak, dir: dir,
	}, restartedUpdateText)
}

// recoveryFrom açılış kurtarmasında nesne eşitlemesinin "önceki durum" paketidir. Çökme anında nesnelerin hangi sürüme uyduğu (ya da yarım kalıp kalmadığı) bilinmez ve dosyalar çoğu zaman zaten eski
// sürüme dönmüştür; bu yüzden launcher ve yığınlar HER ZAMAN silinip eski pakete göre yeniden kurulur (app imzası bilerek farklı tutulur). Bağlayıcı kayıtları aynı paketle karşılaştırıldığı için yerinde güncellenir (gösterim ve yazma onayı
// ayarları korunur); yalnız kaydı EKSİK olan bağlayıcı syncObjects içinde yeniden oluşturulur.
func (s *Service) recoveryFrom(oldPkg *Package) *Package {
	forced := *oldPkg
	forced.Title = oldPkg.Title + " (kurtarma)"
	return &forced
}

// backupRels yedek klasöründeki tüm düz dosyaların kök göreli yollarıdır.
func backupRels(bak string) []string {
	var rels []string
	_ = filepath.WalkDir(bak, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if rel, relErr := filepath.Rel(bak, path); relErr == nil {
				rels = append(rels, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(rels)
	return rels
}
