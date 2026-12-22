package domain

import "testing"

func TestValidateWorktreeSpec(t *testing.T) {
	// Tasarım belgesindeki search-core bloğu.
	valid := func() CommandDefinition {
		return CommandDefinition{
			ID:            "command_search_core",
			LifecycleMode: "managed",
			ExpectedPorts: []ExpectedPort{{Port: 8081}, {Port: 6161}},
			Worktree: &WorktreeSpec{
				Ports:     []WorktreePort{{Port: 8081, Env: "HTTP_PORT"}},
				HeldPorts: []int{6161},
				Separate:  []WorktreeSeparate{{Env: "REDIS_CACHE_DB", Values: []string{"11", "12", "13"}}},
				Upstreams: []WorktreeUpstream{{CommandID: "command_gateway", Port: 2222, Env: "GATEWAY_ADDRESS", Format: "localhost:{port}"}},
			},
		}
	}
	cases := []struct {
		name    string
		change  func(*CommandDefinition)
		wantErr bool
	}{
		{"search-core bloğu", func(*CommandDefinition) {}, false},
		{"blok yok", func(c *CommandDefinition) { c.Worktree = nil }, false},
		{"blok yok, docker launcher", func(c *CommandDefinition) { c.Worktree, c.Driver = nil, DriverDocker }, false},
		{"ports boş", func(c *CommandDefinition) { c.Worktree.Ports = nil }, true},
		{"port expected_ports içinde değil", func(c *CommandDefinition) { c.Worktree.Ports[0].Port = 9999 }, true},
		{"port hem ports hem held_ports içinde", func(c *CommandDefinition) { c.Worktree.HeldPorts = []int{8081} }, true},
		{"held_ports geçersiz port", func(c *CommandDefinition) { c.Worktree.HeldPorts = []int{0} }, true},
		{"port env adı geçersiz", func(c *CommandDefinition) { c.Worktree.Ports[0].Env = "HTTP PORT" }, true},
		{"separate env adı geçersiz", func(c *CommandDefinition) { c.Worktree.Separate[0].Env = "1DB" }, true},
		{"upstream env adı geçersiz", func(c *CommandDefinition) { c.Worktree.Upstreams[0].Env = "" }, true},
		{"values boş", func(c *CommandDefinition) { c.Worktree.Separate[0].Values = nil }, true},
		{"values içinde boş değer", func(c *CommandDefinition) { c.Worktree.Separate[0].Values = []string{"11", ""} }, true},
		{"values yinelenen", func(c *CommandDefinition) { c.Worktree.Separate[0].Values = []string{"11", "11"} }, true},
		{"format {port} içermiyor", func(c *CommandDefinition) { c.Worktree.Upstreams[0].Format = "localhost:2222" }, true},
		{"upstream command_id boş", func(c *CommandDefinition) { c.Worktree.Upstreams[0].CommandID = "" }, true},
		{"upstream port geçersiz", func(c *CommandDefinition) { c.Worktree.Upstreams[0].Port = 70000 }, true},
		{"upstream launcher'ın kendisi", func(c *CommandDefinition) { c.Worktree.Upstreams[0].CommandID = c.ID }, true},
		{"ports içinde yinelenen port", func(c *CommandDefinition) {
			c.Worktree.Ports = append(c.Worktree.Ports, WorktreePort{Port: 8081, Env: "OTHER_PORT"})
		}, true},
		{"env iki port için", func(c *CommandDefinition) {
			c.ExpectedPorts = append(c.ExpectedPorts, ExpectedPort{Port: 8082})
			c.Worktree.Ports = append(c.Worktree.Ports, WorktreePort{Port: 8082, Env: "HTTP_PORT"})
		}, true},
		{"env hem ports hem separate içinde", func(c *CommandDefinition) { c.Worktree.Separate[0].Env = "HTTP_PORT" }, true},
		{"env hem ports hem upstreams içinde", func(c *CommandDefinition) { c.Worktree.Upstreams[0].Env = "HTTP_PORT" }, true},
		{"env hem separate hem upstreams içinde", func(c *CommandDefinition) { c.Worktree.Upstreams[0].Env = "REDIS_CACHE_DB" }, true},
		{"driver=docker", func(c *CommandDefinition) { c.Driver = DriverDocker }, true},
		{"lifecycle_mode=external", func(c *CommandDefinition) { c.LifecycleMode = "external" }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := valid()
			tc.change(&c)
			err := ValidateWorktreeSpec(c)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tc.wantErr)
			}
		})
	}
}
