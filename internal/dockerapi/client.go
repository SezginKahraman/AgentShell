// Package dockerapi Docker Engine API'nin AgentShell'in ihtiyaç duyduğu küçük bir alt kümesini
// Unix soketi üzerinden konuşur. Yalnız standart kütüphane kullanır; resmi Docker SDK'sı bilerek yoktur.
package dockerapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const (
	// apiPrefix 20.10'dan beri her motorun kabul ettiği API sürümüdür.
	apiPrefix = "/v1.41"
	// ComposeProjectLabel ve ComposeServiceLabel compose'un her container'a koyduğu etiketlerdir.
	ComposeProjectLabel = "com.docker.compose.project"
	ComposeServiceLabel = "com.docker.compose.service"
	maxHealthLog        = 300
	pingTimeout         = 3 * time.Second
)

// ErrNotFound motor 404 döndürdüğünde (container yok) döner.
var ErrNotFound = errors.New("not found")

// UnreachableMessage hiçbir soket yanıt vermediğinde kullanıcıya gösterilen metindir.
func UnreachableMessage(tried []string) string {
	return "Docker is not reachable (tried " + strings.Join(tried, ", ") + ")"
}

// Discover Docker soketini sırayla arar: DOCKER_HOST (yalnız unix://), ~/.orbstack/run/docker.sock,
// ~/.docker/run/docker.sock, /var/run/docker.sock. /_ping'e yanıt veren ilk soket kazanır.
// tried, kazanan dahil denenen yolları sırayla listeler.
func Discover(ctx context.Context, getenv func(string) string, home string) (string, []string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	var candidates []string
	if host := strings.TrimSpace(getenv("DOCKER_HOST")); strings.HasPrefix(host, "unix://") {
		candidates = append(candidates, strings.TrimPrefix(host, "unix://"))
	}
	if home != "" {
		candidates = append(candidates, filepath.Join(home, ".orbstack", "run", "docker.sock"), filepath.Join(home, ".docker", "run", "docker.sock"))
	}
	candidates = append(candidates, "/var/run/docker.sock")
	var tried []string
	seen := map[string]bool{}
	for _, path := range candidates {
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		tried = append(tried, path)
		if err := New(path).Ping(ctx); err == nil {
			return path, tried, nil
		}
	}
	return "", tried, errors.New(UnreachableMessage(tried))
}

// Client tek bir Unix soketi üzerinden Engine API'ye konuşur.
type Client struct {
	socket string
	http   *http.Client
}

// New verilen soket için istemci kurar; bağlantı ilk istekte açılır.
func New(socket string) *Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
		DisableCompression: true,
	}
	return &Client{socket: socket, http: &http.Client{Transport: transport}}
}

// Socket istemcinin konuştuğu soket yoludur.
func (c *Client) Socket() string { return c.socket }

func (c *Client) request(ctx context.Context, method, path string, query url.Values) (*http.Response, error) {
	target := "http://docker" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, err
	}
	return c.http.Do(req)
}

// call isteği gönderir ve gövdeyi okur. okStatus dışındaki durumlar hata olur; 404 ErrNotFound'a sarılır.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, okStatus ...int) ([]byte, int, error) {
	resp, err := c.request(ctx, method, path, query)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return body, resp.StatusCode, nil
	}
	for _, code := range okStatus {
		if resp.StatusCode == code {
			return body, resp.StatusCode, nil
		}
	}
	return body, resp.StatusCode, statusError(resp.StatusCode, body)
}

func statusError(status int, body []byte) error {
	message := strings.TrimSpace(string(body))
	var payload struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil && payload.Message != "" {
		message = payload.Message
	}
	if status == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrNotFound, message)
	}
	return fmt.Errorf("docker API returned %d: %s", status, message)
}

// Ping /_ping'e yanıt verilip verilmediğini sınar (kısa zaman aşımıyla).
func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	_, _, err := c.call(ctx, http.MethodGet, "/_ping", nil)
	return err
}

// ContainerInfo /containers/{id}/json yanıtının ToState'in ihtiyaç duyduğu alt kümesidir.
// Alan adları Docker'ın JSON adlarıyla birebir aynıdır; test sahtesi de aynı yapıyı döner.
type ContainerInfo struct {
	ID           string `json:"Id"`
	Name         string `json:"Name"`
	RestartCount int    `json:"RestartCount"`
	State        struct {
		Status     string `json:"Status"`
		Running    bool   `json:"Running"`
		ExitCode   int    `json:"ExitCode"`
		FinishedAt string `json:"FinishedAt"`
		Health     *struct {
			Status string `json:"Status"`
			Log    []struct {
				Output string `json:"Output"`
			} `json:"Log"`
		} `json:"Health,omitempty"`
	} `json:"State"`
	Config struct {
		Labels      map[string]string `json:"Labels"`
		Tty         bool              `json:"Tty"`
		Healthcheck *struct {
			Test []string `json:"Test"`
		} `json:"Healthcheck,omitempty"`
	} `json:"Config"`
	HostConfig struct {
		RestartPolicy struct {
			Name              string `json:"Name"`
			MaximumRetryCount int    `json:"MaximumRetryCount"`
		} `json:"RestartPolicy"`
	} `json:"HostConfig"`
	// Mounts konteynerin bağlamalarıdır (Type "volume" ise Name birim adıdır; isimsiz (anonim) birimler de burada görünür).
	Mounts []struct {
		Type string `json:"Type"`
		Name string `json:"Name"`
	} `json:"Mounts"`
	NetworkSettings struct {
		Ports map[string][]struct {
			HostIP   string `json:"HostIp"`
			HostPort string `json:"HostPort"`
		} `json:"Ports"`
	} `json:"NetworkSettings"`
}

// HostPort konteynerin yayınlanan bir portunun ana makine karşılığını döner (NetworkSettings.Ports["5432/tcp"]); yayınlanmamışsa false.
// Birden çok bağlama varsa (ör. IPv4 ve IPv6) ilk geçerli olan alınır.
func (i ContainerInfo) HostPort(containerPort int) (int, bool) {
	for key, bindings := range i.NetworkSettings.Ports {
		number, _, _ := strings.Cut(key, "/")
		if number != strconv.Itoa(containerPort) {
			continue
		}
		for _, binding := range bindings {
			if port, err := strconv.Atoi(binding.HostPort); err == nil && port > 0 {
				return port, true
			}
		}
	}
	return 0, false
}

// VolumeNames konteynerin bağladığı birimlerin adlarını döner (adlandırılmış ve anonim).
func (i ContainerInfo) VolumeNames() []string {
	var out []string
	for _, mount := range i.Mounts {
		if mount.Type == "volume" && mount.Name != "" {
			out = append(out, mount.Name)
		}
	}
	return out
}

// HostPorts konteynerin yayınlanan tüm portlarını "konteyner portu -> ana makine portu" olarak döner.
func (i ContainerInfo) HostPorts() map[int]int {
	out := map[int]int{}
	for key, bindings := range i.NetworkSettings.Ports {
		number, _, _ := strings.Cut(key, "/")
		containerPort, err := strconv.Atoi(number)
		if err != nil {
			continue
		}
		for _, binding := range bindings {
			if port, perr := strconv.Atoi(binding.HostPort); perr == nil && port > 0 {
				out[containerPort] = port
				break
			}
		}
	}
	return out
}

// ToState Engine yanıtını AgentShell'in container durumuna çevirir. Healthcheck yoksa sağlık "none"dır;
// HealthLog son sağlık denemesinin çıktısıdır ve 300 bayta kırpılır.
func (i ContainerInfo) ToState() domain.ContainerState {
	state := domain.ContainerState{
		ID:            i.ID,
		Name:          strings.TrimPrefix(i.Name, "/"),
		Service:       i.Config.Labels[ComposeServiceLabel],
		State:         i.State.Status,
		Health:        "none",
		ExitCode:      i.State.ExitCode,
		RestartCount:  i.RestartCount,
		RestartPolicy: i.HostConfig.RestartPolicy.Name,
		RestartMax:    i.HostConfig.RestartPolicy.MaximumRetryCount,
	}
	if state.State == "" {
		if i.State.Running {
			state.State = "running"
		} else {
			state.State = "exited"
		}
	}
	if health := i.State.Health; health != nil {
		switch health.Status {
		case "healthy", "starting", "unhealthy":
			state.Health = health.Status
		}
		if n := len(health.Log); n > 0 {
			output := strings.TrimSpace(health.Log[n-1].Output)
			if len(output) > maxHealthLog {
				output = output[:maxHealthLog]
			}
			state.HealthLog = output
		}
	}
	seen := map[int]bool{}
	for _, bindings := range i.NetworkSettings.Ports {
		for _, binding := range bindings {
			if port, err := strconv.Atoi(binding.HostPort); err == nil && port > 0 && !seen[port] {
				seen[port] = true
				state.Ports = append(state.Ports, port)
			}
		}
	}
	sort.Ints(state.Ports)
	if !i.State.Running && i.State.FinishedAt != "" {
		if finished, err := time.Parse(time.RFC3339Nano, i.State.FinishedAt); err == nil && finished.Year() > 1 {
			state.DiedAt = &finished
		}
	}
	return state
}

// Volumes bir compose projesinin birimlerinin (volume) adlarını döner (com.docker.compose.project etiketiyle süzülür).
func (c *Client) Volumes(ctx context.Context, project string) ([]string, error) {
	raw, _ := json.Marshal(map[string][]string{"label": {ComposeProjectLabel + "=" + project}})
	body, _, err := c.call(ctx, http.MethodGet, apiPrefix+"/volumes", url.Values{"filters": {string(raw)}})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Volumes []struct {
			Name   string            `json:"Name"`
			Labels map[string]string `json:"Labels"`
		} `json:"Volumes"`
	}
	if err = json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	var names []string
	for _, volume := range payload.Volumes {
		if volume.Labels[ComposeProjectLabel] == project {
			names = append(names, volume.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// Inspect tek container'ın ayrıntısını okur; yoksa ErrNotFound döner. id yerine ad da verilebilir.
func (c *Client) Inspect(ctx context.Context, id string) (ContainerInfo, error) {
	var info ContainerInfo
	body, _, err := c.call(ctx, http.MethodGet, apiPrefix+"/containers/"+url.PathEscape(id)+"/json", nil)
	if err != nil {
		return info, err
	}
	return info, json.Unmarshal(body, &info)
}

// List tüm container'ları (durmuş olanlar dahil) listeler. labels süzgeçleri VE ile birleşir. names verilirse
// yalnız adı birebir eşleşenler kalır: Docker'ın ad süzgeci altdizge eşleştirdiği için eşleştirme burada yapılır
// ve baştaki "/" yok sayılır. Her sonuç Inspect ile tam ayrıntıya tamamlanır.
func (c *Client) List(ctx context.Context, labels map[string]string, names []string) ([]ContainerInfo, error) {
	query := url.Values{"all": {"1"}}
	if len(labels) > 0 {
		filters := make([]string, 0, len(labels))
		for key, value := range labels {
			filters = append(filters, key+"="+value)
		}
		sort.Strings(filters)
		raw, _ := json.Marshal(map[string][]string{"label": filters})
		query.Set("filters", string(raw))
	}
	body, _, err := c.call(ctx, http.MethodGet, apiPrefix+"/containers/json", query)
	if err != nil {
		return nil, err
	}
	var summaries []struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		Labels map[string]string `json:"Labels"`
	}
	if err = json.Unmarshal(body, &summaries); err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, name := range names {
		wanted[strings.TrimPrefix(strings.TrimSpace(name), "/")] = true
	}
	out := make([]ContainerInfo, 0, len(summaries))
	for _, summary := range summaries {
		if !labelsMatch(summary.Labels, labels) {
			continue
		}
		if len(wanted) > 0 && !anyNameWanted(summary.Names, wanted) {
			continue
		}
		info, inspectErr := c.Inspect(ctx, summary.ID)
		if errors.Is(inspectErr, ErrNotFound) {
			continue // liste ile inspect arasında silinmiş
		}
		if inspectErr != nil {
			return nil, inspectErr
		}
		out = append(out, info)
	}
	return out, nil
}

func labelsMatch(have, want map[string]string) bool {
	for key, value := range want {
		if have[key] != value {
			return false
		}
	}
	return true
}

func anyNameWanted(names []string, wanted map[string]bool) bool {
	for _, name := range names {
		if wanted[strings.TrimPrefix(name, "/")] {
			return true
		}
	}
	return false
}

// Start container'ı başlatır; zaten çalışıyorsa (304) başarı sayılır.
func (c *Client) Start(ctx context.Context, id string) error {
	_, _, err := c.call(ctx, http.MethodPost, apiPrefix+"/containers/"+url.PathEscape(id)+"/start", nil, http.StatusNotModified)
	return err
}

// Stop container'ı timeout kadar bekleyerek durdurur; zaten durmuşsa (304) başarı sayılır.
func (c *Client) Stop(ctx context.Context, id string, timeout time.Duration) error {
	query := url.Values{"t": {strconv.Itoa(int(timeout.Seconds()))}}
	_, _, err := c.call(ctx, http.MethodPost, apiPrefix+"/containers/"+url.PathEscape(id)+"/stop", query, http.StatusNotModified)
	return err
}

// Restart container'ı yeniden başlatır.
func (c *Client) Restart(ctx context.Context, id string) error {
	_, _, err := c.call(ctx, http.MethodPost, apiPrefix+"/containers/"+url.PathEscape(id)+"/restart", nil)
	return err
}

// Event Docker'ın container olay akışındaki tek bir olaydır. Action "health_status: healthy" gibi
// ek bilgi taşıyan olaylarda ":" öncesine kırpılır.
type Event struct {
	Action      string
	ContainerID string
	Attributes  map[string]string
	Time        time.Time
}

type wireEvent struct {
	Action string `json:"Action"`
	Actor  struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"`
	} `json:"Actor"`
	Time     int64 `json:"time"`
	TimeNano int64 `json:"timeNano"`
}

func (w wireEvent) event() Event {
	action, _, _ := strings.Cut(w.Action, ":")
	ev := Event{Action: strings.TrimSpace(action), ContainerID: w.Actor.ID, Attributes: w.Actor.Attributes}
	switch {
	case w.TimeNano > 0:
		ev.Time = time.Unix(0, w.TimeNano).UTC()
	case w.Time > 0:
		ev.Time = time.Unix(w.Time, 0).UTC()
	}
	return ev
}

// Events container olaylarını akış olarak verir. Bağlantı kurulduktan sonra döner, böylece dönüşten
// sonra yayımlanan olaylar kaçmaz. Akış koparsa hata ikinci kanala yazılır; bağlam iptalinde hata yoktur.
// Her iki kanal da akış bitince kapanır.
func (c *Client) Events(ctx context.Context) (<-chan Event, <-chan error) {
	events := make(chan Event, 64)
	errs := make(chan error, 1)
	fail := func(err error) (<-chan Event, <-chan error) {
		if ctx.Err() == nil {
			errs <- err
		}
		close(events)
		close(errs)
		return events, errs
	}
	query := url.Values{"filters": {`{"type":["container"]}`}}
	resp, err := c.request(ctx, http.MethodGet, apiPrefix+"/events", query)
	if err != nil {
		return fail(err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		return fail(statusError(resp.StatusCode, body))
	}
	go func() {
		defer close(errs)
		defer close(events)
		defer resp.Body.Close()
		decoder := json.NewDecoder(resp.Body)
		for {
			var wire wireEvent
			if err := decoder.Decode(&wire); err != nil {
				if ctx.Err() == nil {
					if errors.Is(err, io.EOF) {
						err = errors.New("docker event stream closed")
					}
					errs <- err
				}
				return
			}
			select {
			case events <- wire.event():
			case <-ctx.Done():
				return
			}
		}
	}()
	return events, errs
}

// LogsTail container günlüğünün son tail satırını (izlemeden) döner; TTY'siz akışın başlığı çözülür.
func (c *Client) LogsTail(ctx context.Context, id string, tail int, tty bool) (string, error) {
	query := url.Values{"follow": {"0"}, "stdout": {"1"}, "stderr": {"1"}, "tail": {strconv.Itoa(tail)}}
	resp, err := c.request(ctx, http.MethodGet, apiPrefix+"/containers/"+url.PathEscape(id)+"/logs", query)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return "", statusError(resp.StatusCode, body)
	}
	var out bytes.Buffer
	reader := io.LimitReader(resp.Body, 1<<20)
	if tty {
		_, err = io.Copy(&out, reader)
	} else {
		err = demux(reader, &out)
	}
	return out.String(), err
}

// Logs container günlüğünü w'ye akıtır. tty=false ise Docker'ın 8 baytlık çoğullama başlığı çözülür;
// tty=true ise akışın başlığı yoktur ve baytlar olduğu gibi kopyalanır. since sıfır değilse yalnız o andan
// sonrasını ister. Akış bitince ya da bağlam iptal edilince nil döner.
func (c *Client) Logs(ctx context.Context, id string, since time.Time, tty bool, w io.Writer) error {
	query := url.Values{"follow": {"1"}, "stdout": {"1"}, "stderr": {"1"}}
	if !since.IsZero() {
		query.Set("since", fmt.Sprintf("%d.%09d", since.Unix(), since.Nanosecond()))
	}
	resp, err := c.request(ctx, http.MethodGet, apiPrefix+"/containers/"+url.PathEscape(id)+"/logs", query)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return statusError(resp.StatusCode, body)
	}
	if tty {
		_, err = io.Copy(w, resp.Body)
	} else {
		err = demux(resp.Body, w)
	}
	if err != nil && ctx.Err() != nil {
		return nil
	}
	return err
}
