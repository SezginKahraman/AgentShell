package marketplace

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// defaultReadyTimeout bir hazır olma denetiminin varsayılan süresidir.
const defaultReadyTimeout = 60 * time.Second

// netProbe gerçek ağ yoklamasıdır (yalnız 127.0.0.1).
type netProbe struct{}

func (netProbe) TCP(ctx context.Context, address string) error {
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	return conn.Close()
}

func (netProbe) HTTP(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// readyChecks app'in hazır olma denetimlerini döner; yoksa her servis için docker_health (sağlık denetimi olmayan konteynerde "çalışıyor" yeter).
func readyChecks(app *AppCapability) []Ready {
	if len(app.Ready) > 0 {
		return app.Ready
	}
	checks := make([]Ready, len(app.Services))
	for i, service := range app.Services {
		checks[i] = Ready{Service: service, Kind: ReadyDockerHealth}
	}
	return checks
}

// collectPorts compose projesindeki konteynerlerin yayınlanan ana makine portlarını "servis:konteyner portu" anahtarlarıyla döner.
func collectPorts(containers []ContainerStatus) map[string]int {
	ports := map[string]int{}
	for _, c := range containers {
		for containerPort, hostPort := range c.HostPorts {
			ports[fmt.Sprintf("%s:%d", c.Service, containerPort)] = hostPort
		}
	}
	return ports
}

func findService(containers []ContainerStatus, service string) (ContainerStatus, bool) {
	for _, c := range containers {
		if c.Service == service {
			return c, true
		}
	}
	return ContainerStatus{}, false
}

// waitReady bir app'in hazır olma denetimlerini sırayla bekler. Dönen port haritası (denetim sonucundan bağımsız) son görülen yayınlanan portlardır; reason boş değilse
// denetim geçmedi ve nedenini söyler. Çıkmış (exited/dead) bir konteyner beklemeden başarısızdır.
func (s *Service) waitReady(ctx context.Context, project string, app *AppCapability) (map[string]int, string) {
	ports := map[string]int{}
	for _, check := range readyChecks(app) {
		timeout := defaultReadyTimeout
		if check.TimeoutSeconds > 0 {
			timeout = time.Duration(check.TimeoutSeconds) * time.Second
		}
		deadline := time.Now().Add(timeout)
		last := "konteyner henüz görünmüyor"
		for {
			containers, err := s.cfg.Platform.Containers(ctx, project)
			if err == nil {
				for k, v := range collectPorts(containers) {
					ports[k] = v
				}
				container, found := findService(containers, check.Service)
				if found {
					ok, note, terminal := s.checkOnce(ctx, project, check, container)
					if ok {
						break
					}
					last = note
					if terminal {
						return ports, fmt.Sprintf("%s: %s", check.Service, note)
					}
				}
			} else {
				last = "Docker yanıt vermedi: " + err.Error()
			}
			if ctx.Err() != nil {
				return ports, fmt.Sprintf("%s: iptal edildi", check.Service)
			}
			if time.Now().After(deadline) {
				return ports, fmt.Sprintf("%s: hazır olma denetimi %d sn içinde geçmedi (%s: %s)", check.Service, int(timeout.Seconds()), check.Kind, last)
			}
			select {
			case <-ctx.Done():
			case <-time.After(s.cfg.PollInterval):
			}
		}
	}
	return ports, ""
}

// checkOnce tek bir yoklamadır: ok geçti demektir; terminal beklemenin anlamsız olduğunu (konteyner çıktı) söyler.
func (s *Service) checkOnce(ctx context.Context, project string, check Ready, c ContainerStatus) (ok bool, note string, terminal bool) {
	if c.State == "exited" || c.State == "dead" {
		note = fmt.Sprintf("konteyner çalışmıyor (%s)", c.State)
		if logs, err := s.cfg.Platform.ServiceLogs(ctx, project, check.Service, 15); err == nil && strings.TrimSpace(logs) != "" {
			note += "; son günlük: " + tailText(logs, 400)
		}
		return false, note, true
	}
	switch check.Kind {
	case ReadyDockerHealth:
		switch c.Health {
		case "healthy":
			return true, "", false
		case "", "none":
			if c.State == "running" {
				return true, "", false // sağlık denetimi tanımlı değil: çalışıyor olması yeter
			}
			return false, "konteyner " + c.State, false
		case "unhealthy":
			return false, "sağlıksız: " + tailText(c.HealthLog, 300), false
		}
		return false, "sağlık denetimi sürüyor (" + c.Health + ")", false
	case ReadyTCP:
		hostPort, published := c.HostPorts[check.Port]
		if !published {
			return false, fmt.Sprintf("%d portu yayınlanmamış", check.Port), false
		}
		if err := s.cfg.Probe.TCP(ctx, fmt.Sprintf("127.0.0.1:%d", hostPort)); err != nil {
			return false, "bağlanılamadı: " + err.Error(), false
		}
		return true, "", false
	case ReadyHTTP:
		hostPort, published := c.HostPorts[check.Port]
		if !published {
			return false, fmt.Sprintf("%d portu yayınlanmamış", check.Port), false
		}
		path := check.Path
		if path == "" {
			path = "/"
		}
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		if err := s.cfg.Probe.HTTP(ctx, fmt.Sprintf("http://127.0.0.1:%d%s", hostPort, path)); err != nil {
			return false, "yanıt alınamadı: " + err.Error(), false
		}
		return true, "", false
	case ReadyLog:
		logs, err := s.cfg.Platform.ServiceLogs(ctx, project, check.Service, 200)
		if err != nil {
			return false, "günlük okunamadı: " + err.Error(), false
		}
		if strings.Contains(logs, check.Contains) {
			return true, "", false
		}
		return false, fmt.Sprintf("günlükte %q yok", check.Contains), false
	}
	return false, "bilinmeyen denetim türü " + check.Kind, true
}

func tailText(text string, max int) string {
	text = strings.TrimSpace(text)
	if len(text) <= max {
		return text
	}
	return "…" + text[len(text)-max:]
}
