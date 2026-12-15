package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Docker Hub: ham imaj. Arama GET /v2/search/repositories/?query=<q>&page_size=10, etiketler GET /v2/repositories/<ns>/<repo>/tags?page_size=25. Paket anında üretilir:
// tek servisli bir compose dosyası (imaj etiketin özetine SABİTLENİR: <ns>/<repo>@<özet>) ve bildirim. Kullanıcının doldurduğu PORTS, ENV ve VOLUME_PATH parametreleri compose dosyasına yazılır
// (değişken uzunluklu listeler compose'ta başvuruyla verilemez), bu yüzden paket içeriği parametrelere bağlıdır; bekleyen isteğin özeti yalnız imaja bağlı BaseDigest'tir.

const (
	hubTagLimit      = 25
	maxHubDescLength = 300
	maxDockerPorts   = 20
	maxDockerEnv     = 50
	maxDockerEnvLen  = 4096
	paramPorts       = "PORTS"
	paramEnv         = "ENV"
	paramVolumePath  = "VOLUME_PATH"
	dockerService    = "app"
	dockerVolume     = "data"
)

var (
	hubNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	envKeyPattern  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	volumePattern  = regexp.MustCompile(`^/[A-Za-z0-9._/-]*$`)
)

// hubTag bir Docker Hub etiketidir.
type hubTag struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

type hubSearchResponse struct {
	Results []struct {
		RepoName         string `json:"repo_name"`
		ShortDescription string `json:"short_description"`
		IsOfficial       bool   `json:"is_official"`
	} `json:"results"`
}

type hubTagsResponse struct {
	Results []hubTag `json:"results"`
}

// splitHubRepo Docker Hub depo adını (resmi imajlar tek parça: redis) ad alanı ve depoya ayırır; resmi imajların ad alanı library'dir.
func splitHubRepo(repoName string) (ns, repo string, ok bool) {
	parts := strings.Split(strings.TrimSpace(repoName), "/")
	switch len(parts) {
	case 1:
		ns, repo = "library", parts[0]
	case 2:
		ns, repo = parts[0], parts[1]
	default:
		return "", "", false
	}
	if !hubNamePattern.MatchString(ns) || !hubNamePattern.MatchString(repo) || len(ns) > 100 || len(repo) > 100 {
		return "", "", false
	}
	return ns, repo, true
}

// splitDockerName dockerhub/<ns>/<repo> adını ayırır.
func splitDockerName(name string) (ns, repo string, ok bool) {
	rest, found := strings.CutPrefix(name, SourceDockerHub+"/")
	if !found {
		return "", "", false
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || !hubNamePattern.MatchString(parts[0]) || !hubNamePattern.MatchString(parts[1]) {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func (e *externals) dockerSearch(ctx context.Context, query string) ([]Result, error) {
	var response hubSearchResponse
	values := url.Values{"query": {query}, "page_size": {strconv.Itoa(maxExternalResults)}}
	if err := e.getJSON(ctx, SourceDockerHub, e.cfg.DockerHubURL, "/v2/search/repositories/", values, &response); err != nil {
		return nil, err
	}
	var out []Result
	for _, item := range response.Results {
		if len(out) >= maxExternalResults {
			break
		}
		ns, repo, ok := splitHubRepo(item.RepoName)
		if !ok {
			continue
		}
		description := plainText(item.ShortDescription, maxHubDescLength)
		e.mu.Lock()
		e.descriptions[ns+"/"+repo] = cachedText{at: e.cfg.Now(), text: description}
		e.mu.Unlock()
		out = append(out, dockerResult(ns, repo, description, item.IsOfficial))
	}
	return out, nil
}

// dockerResult arama sonucu satırıdır: sürüm ve özet ayrıntı açılınca (etiket listesiyle) belli olur.
func dockerResult(ns, repo, description string, official bool) Result {
	title := ns + "/" + repo
	if ns == "library" {
		title = repo
	}
	if description == "" {
		description = "Docker Hub imajı " + ns + "/" + repo + "."
	}
	tags := []string{"docker-hub"}
	if official {
		tags = append(tags, "resmi-imaj")
	}
	return Result{
		Source: SourceDockerHub, SourceLabel: dockerhubSource.Label, Verified: false, Name: SourceDockerHub + "/" + ns + "/" + repo, Title: title, Description: description, Publisher: "Docker Hub",
		Tags: tags, Icon: "package", Types: []string{CapApp}, Valid: true, Installable: true, Capabilities: []CapabilitySummary{{Type: CapApp, ID: dockerService, Installable: true}},
	}
}

// hubTags bir deponun etiketlerini (en yeni 25) verir; önbelleklidir.
func (e *externals) hubTags(ctx context.Context, ns, repo string) ([]hubTag, error) {
	key := ns + "/" + repo
	e.mu.Lock()
	cached, ok := e.tags[key]
	e.mu.Unlock()
	if ok && e.fresh(cached.at) {
		return cached.tags, nil
	}
	if e.recentlyFailed("tags:" + key) {
		return nil, errors.New("istek başarısız")
	}
	var response hubTagsResponse
	path := "/v2/repositories/" + url.PathEscape(ns) + "/" + url.PathEscape(repo) + "/tags"
	if err := e.getJSON(ctx, SourceDockerHub, e.cfg.DockerHubURL, path, url.Values{"page_size": {strconv.Itoa(hubTagLimit)}}, &response); err != nil {
		if errors.Is(err, errRateLimited) && ok {
			return cached.tags, nil // sıklık sınırı: bayat etiket listesi
		}
		e.markFailed("tags:"+key, true)
		return nil, err
	}
	e.markFailed("tags:"+key, false)
	var tags []hubTag
	for _, tag := range response.Results {
		if externalVersionPattern.MatchString(tag.Name) && len(tag.Name) <= maxExternalVersionLen && digestPattern.MatchString(tag.Digest) {
			tags = append(tags, tag)
		}
		if len(tags) >= hubTagLimit {
			break
		}
	}
	e.mu.Lock()
	e.tags[key] = cachedTags{at: e.cfg.Now(), tags: tags}
	e.trimLocked()
	e.mu.Unlock()
	return tags, nil
}

var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// chooseTag etiketi seçer: istenen verilmişse o; yoksa latest olmayan en yeni etiket; yalnız latest varsa latest (ve uyarı).
func chooseTag(tags []hubTag, want string) (hubTag, bool) {
	if want != "" {
		for _, tag := range tags {
			if tag.Name == want {
				return tag, true
			}
		}
		return hubTag{}, false
	}
	for _, tag := range tags {
		if tag.Name != "latest" {
			return tag, true
		}
	}
	for _, tag := range tags {
		if tag.Name == "latest" {
			return tag, true
		}
	}
	return hubTag{}, false
}

// dockerDescribe bir ham imaj paketinin ayrıntısını üretir: etiketler alınır, etiket seçilir, paket parametrelerle yazılır. Parametre hataları ErrBadParameter sarar.
func (e *externals) dockerDescribe(ctx context.Context, name, version string, params map[string]string) (Detail, error) {
	ns, repo, ok := splitDockerName(name)
	if !ok {
		return Detail{}, ErrNotFound{Name: name, Source: SourceDockerHub, Version: version}
	}
	tags, err := e.hubTags(ctx, ns, repo)
	if err != nil {
		return Detail{}, errors.New("Docker Hub'a ulaşılamadı")
	}
	tag, found := chooseTag(tags, version)
	if !found {
		return Detail{}, ErrNotFound{Name: name, Source: SourceDockerHub, Version: version}
	}
	spec, err := parseDockerParams(params)
	if err != nil {
		return Detail{}, err
	}
	// Gizli görünen bir ENV anahtarının DEĞERİ pakete (compose, parametreler, istek kaydı) girmez: değer yalnız panelden onayda gelir ve sunucuda ayrılır (splitSecretEnv); isteklerde gönderilirse reddedilir.
	for _, pair := range spec.env {
		if pair.secret && pair.value != "" {
			return Detail{}, fmt.Errorf("%w: ENV içindeki %s gizli görünüyor; değeri yalnız panelde girilir (istekte gönderme)", ErrSecretParameter, pair.key)
		}
	}
	e.mu.Lock()
	description := e.descriptions[ns+"/"+repo].text
	e.mu.Unlock()
	image := ns + "/" + repo + "@" + tag.Digest
	compose, err := dockerCompose(image, spec)
	if err != nil {
		return Detail{}, err
	}
	pkg := dockerPackage(ns, repo, tag.Name, description, spec)
	manifest, err := yamlOf(pkg)
	if err != nil {
		return Detail{}, err
	}
	dir, err := e.materialise(SourceDockerHub, map[string][]byte{ManifestFileName: manifest, "compose.yaml": compose})
	if err != nil {
		return Detail{}, err
	}
	detail := e.finishDetail(SourceDockerHub, name, dir)
	for _, item := range tags {
		detail.Versions = append(detail.Versions, item.Name)
	}
	if tag.Name == "latest" {
		detail.Warnings = append(detail.Warnings, LatestTagWarning)
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{SourceDockerHub, name, tag.Name, tag.Digest}, "\n")))
	detail.BaseDigest = "sha256:" + hex.EncodeToString(sum[:])
	return detail, nil
}

// ----- PORTS / ENV / VOLUME_PATH -----

type dockerPort struct {
	host, container int
	proto           string
}

func (p dockerPort) compose() string {
	text := fmt.Sprintf("127.0.0.1:%d:%d", p.host, p.container)
	if p.proto == "udp" {
		text += "/udp"
	}
	return text
}

// envPair bir ENV satırıdır; secret, anahtarın gizli görünmesi demektir (M2.3 kuralı): değeri gizli parametre olarak saklanır, compose dosyasında ${ANAHTAR} olarak başvurulur.
type envPair struct {
	key, value string
	secret     bool
}

// dockerSpec kullanıcının girdiği ayarlardır.
type dockerSpec struct {
	ports      []dockerPort
	env        []envPair
	volumePath string
}

func nonEmptyLines(text string) []string {
	var out []string
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func parsePort(text string) (int, bool) {
	n, err := strconv.Atoi(text)
	return n, err == nil && n >= 1 && n <= 65535 && strconv.Itoa(n) == text
}

// parseDockerPorts PORTS metnini ayrıştırır: satır ya da virgülle ayrılmış girdiler, her biri "<ana makine>:<konteyner>" (ya da "127.0.0.1:<ana makine>:<konteyner>"; sonuna /tcp ya da /udp
// eklenebilir). Yalnız 127.0.0.1 bağlanabilir: tüm arayüzlere ya da başka bir adrese yayınlama sunulmaz.
func parseDockerPorts(text string) ([]dockerPort, error) {
	var entries []string
	for _, line := range nonEmptyLines(text) {
		for _, part := range strings.Split(line, ",") {
			if part = strings.TrimSpace(part); part != "" {
				entries = append(entries, part)
			}
		}
	}
	if len(entries) > maxDockerPorts {
		return nil, fmt.Errorf("%w: PORTS en çok %d eşleme içerebilir", ErrBadParameter, maxDockerPorts)
	}
	var out []dockerPort
	seen := map[string]bool{}
	for _, entry := range entries {
		item := entry
		proto := "tcp"
		if base, suffix, ok := strings.Cut(item, "/"); ok {
			if suffix != "tcp" && suffix != "udp" {
				return nil, fmt.Errorf("%w: PORTS %q: protokol tcp ya da udp olmalı", ErrBadParameter, entry)
			}
			item, proto = base, suffix
		}
		parts := strings.Split(item, ":")
		if len(parts) == 3 {
			if parts[0] != "127.0.0.1" {
				return nil, fmt.Errorf("%w: PORTS %q: yalnız 127.0.0.1 üzerinden yayınlanabilir (tüm arayüzlere bağlama sunulmaz)", ErrBadParameter, entry)
			}
			parts = parts[1:]
		}
		if len(parts) != 2 {
			return nil, fmt.Errorf("%w: PORTS %q: <ana makine portu>:<konteyner portu> biçiminde olmalı", ErrBadParameter, entry)
		}
		host, hostOK := parsePort(parts[0])
		container, containerOK := parsePort(parts[1])
		if !hostOK || !containerOK {
			return nil, fmt.Errorf("%w: PORTS %q: portlar 1-65535 arasında bir sayı olmalı", ErrBadParameter, entry)
		}
		key := fmt.Sprintf("%d/%s", host, proto)
		if seen[key] {
			return nil, fmt.Errorf("%w: PORTS: %d numaralı ana makine portu birden çok kez verilmiş", ErrBadParameter, host)
		}
		seen[key] = true
		out = append(out, dockerPort{host: host, container: container, proto: proto})
	}
	return out, nil
}

// urlPasswordPattern değerin içinde parolalı bir adres (şema://kullanıcı:parola@ana-makine) olup olmadığını bulur: anahtar adı masum olsa da (DATABASE_URL, BROKER) değer gizlidir.
var urlPasswordPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]*:[^/\s@]+@`)

// secretEnvParam gizli görünen bir ENV anahtarının gizli parametre adıdır: ENV_<ANAHTAR>. Ön ek, anahtarın doğrulayıcının ayrılmış adlarıyla (DOCKER_*, PATH, ENV...) çakışmasını önler; konteyner yine özgün anahtarı görür
// (compose `ANAHTAR: ${ENV_ANAHTAR}`, .env'de `ENV_ANAHTAR=değer`).
func secretEnvParam(key string) string { return "ENV_" + key }

// secretEnvMarker değeri ayrılmış, anahtar adından gizli olduğu anlaşılamayan (değerinde parolalı adres olan) ENV satırlarının genel metinde bıraktığı işarettir; anahtar adı gizli görünenlerde işaret boş değerdir.
const secretEnvMarker = "<gizli>"

var secretParamNamePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// parseDockerEnv ENV metnini ayrıştırır: her satır ANAHTAR=değer; anahtar [A-Z_][A-Z0-9_]* olmalı. Boş satırlar ve # ile başlayan satırlar atlanır. Değerler konteynerin içinde kalır (ana makine sürecine ulaşmaz): ad engel listesi yoktur, yalnız biçim denetlenir. Gizli görünen anahtarlar (M2.3 kuralı) secret işaretlenir; gizli parametre adı ENV_<ANAHTAR> olur (en çok 64 karakter). Hata iletileri DEĞER içermez (yalnız anahtar adı ve satır sırası).
func parseDockerEnv(text string) ([]envPair, error) {
	var out []envPair
	seen := map[string]bool{}
	for index, line := range nonEmptyLines(text) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !envKeyPattern.MatchString(key) {
			return nil, fmt.Errorf("%w: ENV %d. satır: ANAHTAR=değer biçiminde olmalı, anahtar [A-Z_][A-Z0-9_]* kuralına uymalı", ErrBadParameter, index+1)
		}
		if seen[key] {
			return nil, fmt.Errorf("%w: ENV: %s birden çok kez verilmiş", ErrBadParameter, key)
		}
		if len(value) > maxDockerEnvLen || strings.Contains(value, "\x00") {
			return nil, fmt.Errorf("%w: ENV %s: değer en çok %d karakter olabilir ve NUL içeremez", ErrBadParameter, key, maxDockerEnvLen)
		}
		secret := isSensitiveKey(key)
		// Değeri ayrılmış satırın işareti: değer boşaltılır, anahtar gizli kalır (ayrılan değer yalnız .env'de).
		if value == secretEnvMarker {
			secret, value = true, ""
		}
		if urlPasswordPattern.MatchString(value) {
			secret = true
		}
		if secret && !secretParamNamePattern.MatchString(secretEnvParam(key)) {
			return nil, fmt.Errorf("%w: ENV: gizli görünen %s anahtarı en çok 60 karakter olmalı", ErrBadParameter, key)
		}
		seen[key] = true
		out = append(out, envPair{key: key, value: value, secret: secret})
	}
	if len(out) > maxDockerEnv {
		return nil, fmt.Errorf("%w: ENV en çok %d satır içerebilir", ErrBadParameter, maxDockerEnv)
	}
	secrets := 0
	for _, pair := range out {
		if pair.secret {
			secrets++
		}
	}
	if secrets > 40 {
		return nil, fmt.Errorf("%w: ENV en çok 40 gizli görünen anahtar içerebilir", ErrBadParameter)
	}
	return out, nil
}

// splitSecretEnv ENV metnindeki gizli görünen anahtarların DEĞERLERİNİ ayırır: dönen genel parametrelerde bu satırlar `ANAHTAR=` (boş işaretçi) olur, değerler secrets haritasındadır (yalnız panelde girilen onay
// değerleri olarak .env'ye gider). Girdi haritası değişmez.
func splitSecretEnv(params map[string]string) (map[string]string, map[string]string, error) {
	text, ok := params[paramEnv]
	if !ok || text == "" {
		return params, nil, nil
	}
	pairs, err := parseDockerEnv(text)
	if err != nil {
		return nil, nil, err
	}
	secrets := map[string]string{}
	lines := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		if pair.secret && pair.value != "" {
			secrets[secretEnvParam(pair.key)] = pair.value
			if isSensitiveKey(pair.key) {
				lines = append(lines, pair.key+"=")
			} else {
				lines = append(lines, pair.key+"="+secretEnvMarker)
			}
			continue
		}
		lines = append(lines, pair.key+"="+pair.value)
	}
	if len(secrets) == 0 {
		return params, nil, nil
	}
	public := make(map[string]string, len(params))
	for k, v := range params {
		public[k] = v
	}
	public[paramEnv] = strings.Join(lines, "\n")
	return public, secrets, nil
}

// parseDockerVolume VOLUME_PATH'i denetler: boşsa birim yok; doluysa konteynerde mutlak bir yol (ana makine klasörü bağlanamaz: iki nokta, boşluk ve ".." kabul edilmez).
func parseDockerVolume(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	if text == "/" || !volumePattern.MatchString(text) || strings.Contains(text, "..") || strings.Contains(text, "//") {
		return "", fmt.Errorf("%w: VOLUME_PATH konteyner içinde mutlak bir yol olmalı (ör. /data); ana makine klasörü bağlanamaz", ErrBadParameter)
	}
	return strings.TrimRight(text, "/"), nil
}

func parseDockerParams(params map[string]string) (dockerSpec, error) {
	var spec dockerSpec
	var err error
	if spec.ports, err = parseDockerPorts(params[paramPorts]); err != nil {
		return spec, err
	}
	if spec.env, err = parseDockerEnv(params[paramEnv]); err != nil {
		return spec, err
	}
	if spec.volumePath, err = parseDockerVolume(params[paramVolumePath]); err != nil {
		return spec, err
	}
	return spec, nil
}

// sensitiveEnvKeys ENV'deki gizli görünen anahtarları (M2.3 anahtar kuralı) döner.
func sensitiveEnvKeys(params map[string]string) []string {
	pairs, err := parseDockerEnv(params[paramEnv])
	if err != nil {
		return nil
	}
	var keys []string
	for _, pair := range pairs {
		if pair.secret {
			keys = append(keys, pair.key)
		}
	}
	return keys
}

// ----- üretim -----

// escapeCompose compose değer yorumlamasına karşı $ işaretini kaçışlar.
func escapeCompose(value string) string { return strings.ReplaceAll(value, "$", "$$") }

// dockerCompose tek servisli compose dosyasını üretir. Yalnız 127.0.0.1 portları, ENV değerleri ve isteğe bağlı bir adlandırılmış birim vardır; ana makine bağlama, ayrıcalık ya da ağ kipi yoktur.
func dockerCompose(image string, spec dockerSpec) ([]byte, error) {
	service := map[string]any{"image": image, "restart": "no"}
	if len(spec.ports) > 0 {
		ports := make([]string, len(spec.ports))
		for i, port := range spec.ports {
			ports[i] = port.compose()
		}
		service["ports"] = ports
	}
	if len(spec.env) > 0 {
		env := map[string]string{}
		for _, pair := range spec.env {
			if pair.secret {
				env[pair.key] = "${" + secretEnvParam(pair.key) + "}" // değer compose dosyasına YAZILMAZ: gizli parametre olarak yalnız örneğin .env dosyasında (0600) durur
				continue
			}
			env[pair.key] = escapeCompose(pair.value)
		}
		service["environment"] = env
	}
	doc := map[string]any{"services": map[string]any{dockerService: service}}
	if spec.volumePath != "" {
		service["volumes"] = []string{dockerVolume + ":" + spec.volumePath}
		doc["volumes"] = map[string]any{dockerVolume: map[string]any{}}
	}
	return yaml.Marshal(doc)
}

// dockerPackage ham imaj paketinin bildirimidir. Parametre varsayılanları boştur; değerler compose dosyasına yazılır.
func dockerPackage(ns, repo, tag, description string, spec dockerSpec) *Package {
	title := ns + "/" + repo
	if ns == "library" {
		title = repo
	}
	if description == "" {
		description = "Docker Hub imajı " + ns + "/" + repo + "."
	}
	no := false
	pkg := &Package{
		APIVersion: APIVersion, Kind: KindPackage, Name: SourceDockerHub + "/" + ns + "/" + repo, Version: tag, Title: title, Description: description, Publisher: "Docker Hub",
		Tags: []string{"docker-hub", "ham-imaj"}, Icon: "package",
		Parameters: []Parameter{
			{Name: paramPorts, Type: ParamString, Default: "", Required: &no, Multiline: true, Description: "Yayınlanacak portlar, her satıra bir eşleme: <ana makine portu>:<konteyner portu> (ör. 8080:80). Yalnız 127.0.0.1 üzerinden yayınlanır; boş bırakırsan port açılmaz."},
			{Name: paramEnv, Type: ParamString, Default: "", Required: &no, Multiline: true, Description: "Ortam değişkenleri, her satıra bir ANAHTAR=değer (anahtar BÜYÜK_HARF olmalı). Gizli görünen anahtarların (parola, token, anahtar...) değeri gizli saklanır: yalnız örneğin .env dosyasında (0600) durur, ajanlara ve compose dosyasına yazılmaz. Diğerleri gizli DEĞİLDİR."},
			{Name: paramVolumePath, Type: ParamString, Default: "", Required: &no, Description: "İsteğe bağlı kalıcı birim: konteyner içindeki bağlama yolu (ör. /data). Ana makine klasörü bağlanamaz; boşsa veri kalıcı olmaz."},
		},
		Requires:    Requires{Docker: true},
		Permissions: Permissions{Network: []string{"127.0.0.1 (yayınlanan portlar)", "konteyner internete erişebilir"}},
	}
	// Gizli görünen ENV anahtarları gizli parametre olur (değer onayda panelde girilir ya da ENV satırına yazılıp sunucuda ayrılır); zorunlu değildir: boş bırakılan değer boş kalır.
	for _, pair := range spec.env {
		if pair.secret {
			pkg.Parameters = append(pkg.Parameters, Parameter{Name: secretEnvParam(pair.key), Type: ParamSecret, Required: &no, Description: pair.key + " ortam değişkeninin gizli değeri (yalnız .env dosyasında, 0600)."})
		}
	}
	app := &AppCapability{Compose: "compose.yaml", Services: []string{dockerService}, StopPolicy: "stop"}
	connection := map[string]string{}
	seen := map[int]bool{}
	for _, port := range spec.ports {
		if port.proto == "udp" || seen[port.container] {
			continue
		}
		seen[port.container] = true
		connection[fmt.Sprintf("PORT_%d", port.container)] = fmt.Sprintf("${port:%s:%d}", dockerService, port.container)
	}
	if len(connection) > 0 {
		app.Connection = connection
	}
	pkg.Provides = []Capability{{Type: CapApp, ID: "app", App: app}}
	return pkg
}
