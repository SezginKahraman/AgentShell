package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/claudeplugin"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/httpapi"
	"github.com/agentshell/agentshell/internal/lessons"
	"github.com/agentshell/agentshell/internal/lifecycle"
	"github.com/agentshell/agentshell/internal/marketplace"
	"github.com/agentshell/agentshell/internal/mcpserver"
	"github.com/agentshell/agentshell/internal/notesconnector"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/runtimeinstance"
	"github.com/agentshell/agentshell/internal/store"
	webassets "github.com/agentshell/agentshell/web"
)

const (
	defaultAddr = "127.0.0.1:4242"
	version     = "0.2.4"
)

func main() {
	// `agentshell pkg` kendi çıkış kodlarını taşır (0-4): hata iletisi sarmalamadan doğrudan çıkılır.
	if len(os.Args) > 1 && os.Args[1] == "pkg" {
		os.Exit(pkgCommand(os.Args[2:]))
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "agentshell:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "server", "daemon":
		return serverCommand(args[1:])
	case "mcp":
		return mcpCommand(args[1:])
	case "connector-notes":
		// Gizli alt komut: yerleşik agentshell/notes paketinin stdio MCP sunucusu (usage'da yok; paket bildirimi bu ikiliyi SelfCommand ile çalıştırır).
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return notesconnector.Run(ctx)
	case "run":
		return runCommand(args[1:])
	case "list":
		return apiPrint(http.MethodGet, "/api/runs", nil)
	case "inspect":
		if len(args) != 2 {
			return errors.New("usage: agentshell inspect RUN_ID")
		}
		return apiPrint(http.MethodGet, "/api/runs/"+args[1], nil)
	case "stop", "restart":
		if len(args) != 2 {
			return fmt.Errorf("usage: agentshell %s RUN_ID", args[0])
		}
		return apiPrint(http.MethodPost, "/api/runs/"+args[1]+"/"+args[0], map[string]any{})
	case "logs":
		return logsCommand(args[1:])
	case "lounge":
		return loungeCommand(os.Args[2:])
	case "followup":
		return followUpCommand(os.Args[2:])
	case "ask":
		return askCommand(os.Args[2:])
	case "shutdown":
		return apiPrint(http.MethodPost, "/api/runtime/shutdown", map[string]any{"confirm": true})
	case "help", "-h", "--help":
		return usage()
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage() error {
	fmt.Print(`AgentShell local runtime manager

Usage:
  agentshell server [-addr 127.0.0.1:4242] [-data-dir PATH] [-web-dir PATH]
  agentshell daemon (backward-compatible alias for server)
  agentshell mcp [-runtime-url URL] [-data-dir PATH] [-client-name NAME] [-workspace-root PATH]
  agentshell run [-cwd DIR] [-name NAME] [-kind service|task] [-port PORT] -- COMMAND...
  agentshell list
  agentshell inspect RUN_ID
  agentshell stop RUN_ID
  agentshell restart RUN_ID
  agentshell logs [-stream combined] [-tail 200] RUN_ID
  agentshell shutdown
  agentshell followup add|list|cancel ... (Takip saati: zamanı gelince bakılacak iş; ayrıntı: agentshell followup)
  agentshell ask -schema FILE [-model haiku] [-private] < PROMPT (yalnız okuyan, bir kez çalışıp kapanan ajan; ayrıntı: agentshell ask -h)
  agentshell lounge read|post|page|wait|reply ... (Meydan: ajanların ortak sohbeti; ayrıntı: agentshell lounge)
  agentshell pkg init|validate|test|test-status|pack ... (paket yazım kiti; ayrıntı: agentshell pkg help)
`)
	return nil
}

func defaultDataDir() string {
	if v := os.Getenv("AGENTSHELL_DATA_DIR"); v != "" {
		return v
	}
	base, e := os.UserHomeDir()
	if e != nil {
		return filepath.Join(os.TempDir(), "agentshell")
	}
	return filepath.Join(base, ".agentshell")
}

func serverCommand(args []string) error {
	chat.ForgetSession()
	f := flag.NewFlagSet("server", flag.ContinueOnError)
	addr := f.String("addr", defaultAddr, "listen address")
	dataDir := f.String("data-dir", defaultDataDir(), "state directory")
	webDir := f.String("web-dir", "", "compiled web directory")
	grace := f.Duration("stop-grace", 5*time.Second, "graceful stop duration")
	if e := f.Parse(args); e != nil {
		return e
	}
	if !strings.HasPrefix(*addr, "127.0.0.1:") && !strings.HasPrefix(*addr, "localhost:") {
		return errors.New("daemon must bind to loopback")
	}
	if e := os.MkdirAll(*dataDir, 0o700); e != nil {
		return e
	}
	instance, e := runtimeinstance.Acquire(*dataDir, version)
	if e != nil {
		return e
	}
	defer instance.Close()
	listener, e := net.Listen("tcp", *addr)
	if e != nil {
		return fmt.Errorf("listen on %s: %w", *addr, e)
	}
	defer listener.Close()
	listenAddress := listener.Addr().String()
	record, e := instance.Publish("http://" + listenAddress)
	if e != nil {
		return fmt.Errorf("publish runtime discovery: %w", e)
	}
	databasePath := filepath.Join(*dataDir, "agentshell.db")
	st, e := store.Open(databasePath)
	if e != nil {
		return e
	}
	defer st.Close()
	bus := events.New()
	manager := runtimepkg.NewManager(st, bus, runtimepkg.Config{DataDir: *dataDir, StopGrace: *grace, AgentSelfAddr: listenAddress})
	defer manager.Close()
	runtimeLifecycle := lifecycle.New(record, databasePath, bus)
	defer runtimeLifecycle.Close()
	var webFS fs.FS
	if *webDir != "" {
		webFS = os.DirFS(*webDir)
	} else {
		webFS, e = webassets.Dist()
		if e != nil {
			return fmt.Errorf("load embedded dashboard: %w", e)
		}
	}
	apiOptions := []httpapi.Option{httpapi.WithRuntime(runtimeLifecycle), httpapi.WithListenAddr(listenAddress)}
	homeDir, _ := os.UserHomeDir()
	resolveCLI := func(ctx context.Context) (string, string, error) {
		return chat.ResolveCLI(st.ClaudeCLIPath(ctx), homeDir, nil)
	}
	findCLI := func(ctx context.Context) string {
		path, _, _ := resolveCLI(ctx)
		return path
	}
	// Claude Code eklentisi: komutlar görünür görev Run'ları olarak çalışır; onarım ayarı açıksa settings.json
	// yeniden yazılıp eklenti girdisi silindiğinde eklenti yeniden etkinleştirilir (varsayılan kapalı).
	// Uçlar ve onarım döngüsü aynı Service ve Repair örneklerini kullanır.
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		apiOptions = append(apiOptions, httpapi.WithClaudeSettingsPath(filepath.Join(home, ".claude", "settings.json")))
		if hookURL, urlErr := agents.HookURLFor(listenAddress); urlErr == nil {
			plugin := &claudeplugin.Service{Home: home, Version: version, HookURL: hookURL, CLI: claudeplugin.ExecCLI{Tasks: manager, Find: findCLI}, Probe: func(ctx context.Context) (string, bool) { return claudeplugin.ProbeCLI(ctx, findCLI) }}
			repair := &claudeplugin.Repair{Service: plugin, Enabled: func() bool { return st.ClaudePluginRepair(context.Background()) }}
			repairCtx, stopRepair := context.WithCancel(context.Background())
			defer stopRepair()
			go repair.Run(repairCtx)
			apiOptions = append(apiOptions, httpapi.WithClaudePlugin(plugin, repair))
		}
	}
	// Web sohbetleri: sohbet başına bir claude süreci. İkili ayardan, VS Code eklentisinden, PATH'ten ya da Claude Desktop'tan her süreç başlarken çözülür.
	// Kapanışta süreçler durdurulur; tur ortasında kalanlar açılışta Recover ile yarım kalmış işaretlenir.
	if e := os.MkdirAll(manager.FilesDir(), 0o700); e != nil {
		return e
	}
	chatRunner := chat.NewRunner(chat.Config{Sessions: manager, CLI: resolveCLI, FilesDir: manager.FilesDir()})
	defer chatRunner.Close()
	chatRunner.Recover(context.Background())
	manager.SetBell(sessionBell{Bell: &chat.Bell{CLI: resolveCLI, Home: homeDir, Dir: *dataDir}, runner: chatRunner, manager: manager})
	manager.SetChatSources(runtimepkg.ChatSources{Open: func() []domain.OpenChat {
		return slices.DeleteFunc(chat.OpenChats(homeDir), func(c domain.OpenChat) bool { return chatRunner.Owns(c.ID, c.PID) })
	}, Past: func() []domain.OpenChat { return chat.PastChats(homeDir) }, Running: chatRunner.Running, Release: chatRunner.Release, Start: func(ctx context.Context, spec runtimepkg.FlowChatSpec) (string, error) {
		id, startErr := chatRunner.Start(ctx, chat.StartSpec{Cwd: spec.Folder, Prompt: spec.Prompt, Model: spec.Model, Title: spec.Title, WorkItem: spec.WorkItem, Background: true})
		if errors.Is(startErr, chat.ErrTooMany) {
			return "", runtimepkg.ErrFlowBusy
		}
		if errors.Is(startErr, chat.ErrInvalid) {
			return "", domain.FlowError(startErr.Error())
		}
		return id, startErr
	}, Asks: chatRunner.Asks, Answer: chatRunner.Answer, DefaultApp: func() string { return chat.DefaultApp(homeDir) }})
	manager.ResumeWakes()
	manager.StartTranscriptScan(chat.ConfigDir(), func(ctx context.Context, account string) (*domain.Limits, error) {
		path, _, err := resolveCLI(ctx)
		if err != nil {
			return nil, err
		}
		return chat.Probe(ctx, path, account, *dataDir)
	})
	// Takvim konuşma dosyalarını ilk seferde baştan okur; kullanıcı sayfayı açınca beklemesin.
	go func() { _, _ = manager.WorkDay(context.Background(), time.Now(), time.Now(), nil) }()
	if self, selfErr := os.Executable(); selfErr == nil {
		manager.StartFollowUps(&chat.Checker{CLI: resolveCLI, Self: self})
	}
	manager.StartRunRetention()
	go manager.StartTagged(context.Background())
	apiOptions = append(apiOptions, httpapi.WithChats(chatRunner))
	// Pazar yeri: yerleşik tarifler veri klasörüne açılır; yerel kaynaklar ~/.agentshell/packages ve marketplace_local_dirs ayarındaki klasörlerdir.
	marketCache, _ := filepath.Abs(filepath.Join(*dataDir, "marketplace"))
	// Ekip kayıt defterleri (git): önbellek <veri klasörü>/registries, kimlik doğrulama kullanıcının kendi git kimlik bilgileri. Yerel depo (test) anahtarı burada ASLA ayarlanmaz.
	registriesDir, _ := filepath.Abs(filepath.Join(*dataDir, "registries"))
	teams := marketplace.NewTeams(marketplace.TeamsConfig{Repo: st, Dir: registriesDir})
	defer teams.Close()
	teams.SweepAll(context.Background())
	if gitErr := teams.CheckGit(); gitErr != nil {
		fmt.Fprintln(os.Stderr, "uyarı: ekip kayıt defterleri kapalı:", gitErr)
	}
	marketRegistry := marketplace.NewRegistry(marketplace.Config{CacheDir: marketCache, LocalDirs: st.MarketplaceLocalDirs, Teams: teams, External: marketplace.ExternalConfig{Settings: st}})
	apiOptions = append(apiOptions, httpapi.WithMarketplace(marketRegistry), httpapi.WithMarketplaceInstalls(marketRegistry, filepath.Join(marketCache, "instances"), version))
	srv := &http.Server{Addr: listenAddress, Handler: httpapi.New(manager, webFS, apiOptions...), ReadHeaderTimeout: 5 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(listener) }()
	fmt.Printf("\nAgentShell\n\nRuntime started\nPID: %d\n\nDashboard:\nhttp://%s\n\nDatabase:\n%s\n\nPress Ctrl+C or use Stop AgentShell from the dashboard to stop the runtime.\n\n", record.PID, listenAddress, databasePath)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		signalValue := <-sig
		runtimeLifecycle.RequestShutdown(signalValue.String())
	}()
	select {
	case reason := <-runtimeLifecycle.ShutdownRequests():
		fmt.Printf("Stopping AgentShell (%s)...\n", reason)
		chatRunner.Close()
		manager.Close()
		runtimeLifecycle.MarkStopped()
		_ = instance.Close()
		ctx, cancel := context.WithTimeout(context.Background(), *grace+5*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	case e := <-errCh:
		if errors.Is(e, http.ErrServerClosed) {
			return nil
		}
		return e
	}
}

// sessionBell açık sohbeti mesajla, kapalı olanı arka planda sürdürerek uyandırır.
type sessionBell struct {
	*chat.Bell
	runner  *chat.Runner
	manager *runtimepkg.Manager
}

func (b sessionBell) Resume(ctx context.Context, sessionID, text string) error {
	if mode := b.manager.UserPermissionMode(ctx, sessionID); mode != "" {
		if _, err := b.runner.SetMode(ctx, sessionID, mode); err != nil {
			return err
		}
	}
	return b.runner.Wake(ctx, sessionID, text)
}

func (b sessionBell) Ring(ctx context.Context, sessionID, text string) error {
	if b.runner.Running(sessionID) {
		return b.runner.Wake(ctx, sessionID, text)
	}
	return b.Bell.Ring(ctx, sessionID, text)
}

func mcpCommand(args []string) error {
	f := flag.NewFlagSet("mcp", flag.ContinueOnError)
	runtimeURL := f.String("runtime-url", "", "AgentShell Runtime URL (normally discovered automatically)")
	dataDir := f.String("data-dir", defaultDataDir(), "AgentShell state directory")
	clientName := f.String("client-name", os.Getenv("AGENTSHELL_MCP_CLIENT_NAME"), "name shown for this MCP bridge")
	workspaceRoot := f.String("workspace-root", os.Getenv("AGENTSHELL_WORKSPACE_ROOT"), "explicit workspace root exposed to the AI client")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return errors.New("usage: agentshell mcp [-runtime-url URL] [-data-dir PATH] [-client-name NAME] [-workspace-root PATH]")
	}
	if *runtimeURL == "" {
		if configured := os.Getenv("AGENTSHELL_URL"); configured != "" {
			*runtimeURL = strings.TrimRight(configured, "/")
		} else {
			record, err := runtimeinstance.Discover(context.Background(), *dataDir)
			if err != nil {
				return err
			}
			*runtimeURL = record.APIURL
		}
	}
	return mcpserver.RunStdio(context.Background(), mcpserver.Config{BaseURL: *runtimeURL, ClientName: *clientName, ClientPID: os.Getpid(), Version: version, WorkspaceRoot: *workspaceRoot})
}

func runCommand(args []string) error {
	f := flag.NewFlagSet("run", flag.ContinueOnError)
	cwd := f.String("cwd", ".", "working directory")
	name := f.String("name", "", "run label")
	port := f.Int("port", 0, "expected TCP port")
	shell := f.String("shell", "", "shell path")
	kind := f.String("kind", "service", "command kind: service or task")
	if e := f.Parse(args); e != nil {
		return e
	}
	command := strings.Join(f.Args(), " ")
	if command == "" {
		return errors.New("command is required (place it after --)")
	}
	if *kind != "service" && *kind != "task" {
		return errors.New("kind must be service or task")
	}
	spec := domain.StartSpec{Command: command, Cwd: *cwd, Label: *name, Shell: *shell, Kind: *kind, Source: "cli"}
	if *port > 0 {
		spec.ExpectedPorts = []domain.ExpectedPort{{Port: *port, Protocol: "http"}}
	}
	return apiPrint(http.MethodPost, "/api/runs", spec)
}
func logsCommand(args []string) error {
	f := flag.NewFlagSet("logs", flag.ContinueOnError)
	stream := f.String("stream", "combined", "combined, stdout, or stderr")
	tail := f.Int("tail", 200, "line count")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 1 {
		return errors.New("usage: agentshell logs [flags] RUN_ID")
	}
	var result struct {
		Content string          `json:"content"`
		Lessons []lessons.Match `json:"lessons"`
	}
	if e := api(http.MethodGet, "/api/runs/"+f.Arg(0)+"/logs?stream="+*stream+"&tail="+strconv.Itoa(*tail), nil, &result); e != nil {
		return e
	}
	fmt.Println(result.Content)
	for _, known := range result.Lessons { // stderr: çıktıyı başka komuta bağlayan bozulmasın
		fmt.Fprintf(os.Stderr, "\nBilinen hata: %s\nÇözüm: %s\n", known.Title, known.Fix)
		if known.Doc != "" {
			fmt.Fprintf(os.Stderr, "Ders: %s\n", known.Doc)
		}
	}
	return nil
}

func baseURL() (string, error) {
	if v := os.Getenv("AGENTSHELL_URL"); v != "" {
		return strings.TrimRight(v, "/"), nil
	}
	record, err := runtimeinstance.Discover(context.Background(), defaultDataDir())
	if err != nil {
		return "", err
	}
	return record.APIURL, nil
}

// apiTimeout istemcinin daemon'u bekleme süresidir. Worktree çalışmasını yeniden başlatmak 60 sn'ye kadar süren
// precheck'i bekler; diğer istekler 30 sn'de kalır.
func apiTimeout(path string) time.Duration {
	if strings.HasPrefix(path, "/api/lounge/wait") {
		return 6 * time.Minute
	}
	if path == "/api/usage" {
		return 5 * time.Second // bildirim `ask`i bekletmesin
	}
	if strings.HasSuffix(path, "/restart") {
		return 90 * time.Second
	}
	return 30 * time.Second
}

func api(method, path string, body, out any) error {
	runtimeURL, err := baseURL()
	if err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		reader = bytes.NewReader(b)
	}
	req, e := http.NewRequest(method, runtimeURL+path, reader)
	if e != nil {
		return e
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Timeout: apiTimeout(path)}
	resp, e := client.Do(req)
	if e != nil {
		return fmt.Errorf("AgentShell Runtime is unavailable at %s: %w", runtimeURL, e)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("Runtime returned %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}
func apiPrint(method, path string, body any) error {
	var raw json.RawMessage
	if e := api(method, path, body, &raw); e != nil {
		return e
	}
	var pretty bytes.Buffer
	if e := json.Indent(&pretty, raw, "", "  "); e != nil {
		return e
	}
	fmt.Println(pretty.String())
	return nil
}
