package mcpserver

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// streamEvents daemon'un SSE akışına (GET /api/events) bağlanır ve akış kopana ya da ctx bitene dek olayları okur. Bağlantı kurulunca (": connected" satırı) onConnected, her adlı olay için
// onEvent çağrılır. Akışın kendisi zaman aşımına uğramaz (ctx bitince kapanır).
func (c *daemonClient) streamEvents(ctx context.Context, types string, onConnected func(), onEvent func(name string)) error {
	u := *c.config.baseURL
	u.Path = strings.TrimRight(c.config.baseURL.Path, "/") + "/api/events"
	if types != "" {
		u.RawQuery = "types=" + url.QueryEscape(types) // yalnız bu türler ve olay düşürmeden (süzgeçli abonelik)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "AgentShell-MCP/"+c.config.version)
	req.Header.Set(bridgeHeader, c.bridgeID)
	if source := c.sourceName(); source != "" {
		req.Header.Set("X-AgentShell-MCP-Client", source)
	}
	resp, err := c.config.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("contact AgentShell event stream: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("AgentShell event stream returned HTTP %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, ": connected"):
			onConnected()
		case strings.HasPrefix(line, "event: "):
			onEvent(strings.TrimSpace(strings.TrimPrefix(line, "event: ")))
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return fmt.Errorf("AgentShell event stream closed")
}
