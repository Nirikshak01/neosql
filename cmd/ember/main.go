package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/ember-db/ember/demo"
	"github.com/ember-db/ember/internal/agent"
	"github.com/ember-db/ember/internal/connectors"
	"github.com/ember-db/ember/internal/mcp"
	"github.com/ember-db/ember/internal/server"
	"github.com/spf13/cobra"
)

type SavedSource struct {
	Name     string `json:"name"`
	DSN      string `json:"dsn"`
	ReadOnly bool   `json:"read_only"`
}

var (
	flagHost      string
	flagPort      int
	flagBaseURL   string
	flagModel     string
	flagAPIKeyEnv string
	flagNoSamples bool
	flagReadOnly  bool
	flagNoOpen    bool
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "ember",
		Short: "Talk to any data. Get the right screen.",
		Long:  "Ember turns any database into live charts, tables, dashboards, and editable grids powered by OpenUI.",
		RunE:  runRootWizard,
	}

	rootCmd.PersistentFlags().StringVar(&flagHost, "host", "127.0.0.1", "Host interface to bind")
	rootCmd.PersistentFlags().IntVar(&flagPort, "port", 7777, "HTTP port")
	rootCmd.PersistentFlags().StringVar(&flagBaseURL, "base-url", "https://api.openai.com/v1", "OpenAI-compatible API base URL")
	rootCmd.PersistentFlags().StringVar(&flagModel, "model", "gpt-4o-mini", "Model ID")
	rootCmd.PersistentFlags().StringVar(&flagAPIKeyEnv, "api-key-env", "OPENAI_API_KEY", "Environment variable holding the LLM API key")
	rootCmd.PersistentFlags().BoolVar(&flagNoSamples, "no-samples", false, "Do not send sample rows to the LLM")
	rootCmd.PersistentFlags().BoolVar(&flagReadOnly, "read-only", false, "Disable all write/apply operations globally")
	rootCmd.PersistentFlags().BoolVar(&flagNoOpen, "no-open", false, "Do not automatically open the browser")

	demoCmd := &cobra.Command{
		Use:   "demo",
		Short: "Launch Ember with a seeded SQLite shop database (zero config)",
		RunE:  runDemo,
	}

	var connName string
	var connRO bool
	connectCmd := &cobra.Command{
		Use:   "connect <dsn|file>",
		Short: "Save a Postgres, MySQL, SQLite, MongoDB, or CSV connection",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConnect(cmd.Context(), args[0], connName, connRO)
		},
	}
	connectCmd.Flags().StringVar(&connName, "name", "", "Name for this source")
	connectCmd.Flags().BoolVar(&connRO, "read-only", false, "Mark this source read-only")

	serveCmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve configured data sources over HTTP",
		RunE:  runServe,
	}

	var askSource, askFormat string
	askCmd := &cobra.Command{
		Use:   "ask <question>",
		Short: "Ask a question from the terminal and print table, JSON, or OpenUI Lang",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAsk(cmd.Context(), args[0], askSource, askFormat)
		},
	}
	askCmd.Flags().StringVar(&askSource, "source", "", "Source name")
	askCmd.Flags().StringVar(&askFormat, "format", "table", "Output format: table | json | ui")

	tokenCmd := buildTokenCmd()

	var embedSource, embedOrigin, embedHost string
	var embedAllowEdit bool
	embedCmd := &cobra.Command{
		Use:   "embed",
		Short: "Print a script tag for embedding Ember in any website",
		RunE: func(cmd *cobra.Command, args []string) error {
			dataDir, err := server.EmberDataDir()
			if err != nil {
				return err
			}
			ts, err := server.NewTokenStore(dataDir)
			if err != nil {
				return err
			}
			if embedSource == "" {
				embedSource = "demo"
			}
			raw, _, err := ts.Create(embedSource, !embedAllowEdit, embedOrigin, 30*24*time.Hour)
			if err != nil {
				return err
			}
			fmt.Printf("<script src='%s/embed.js' data-token='%s' data-theme='auto'></script>\n", strings.TrimRight(embedHost, "/"), raw)
			return nil
		},
	}
	embedCmd.Flags().StringVar(&embedSource, "source", "demo", "Target source")
	embedCmd.Flags().StringVar(&embedOrigin, "origin", "*", "Allowed origin")
	embedCmd.Flags().BoolVar(&embedAllowEdit, "allow-edit", false, "Allow write proposals/applies")
	embedCmd.Flags().StringVar(&embedHost, "url", "http://127.0.0.1:7777", "Public base URL of your Ember server")

	mcpCmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run a stdio MCP server exposing list_sources, describe, query, propose_change",
		RunE:  runMCP,
	}

	rootCmd.AddCommand(demoCmd, connectCmd, serveCmd, askCmd, tokenCmd, embedCmd, mcpCmd)

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runRootWizard(cmd *cobra.Command, args []string) error {
	sources, _ := loadSavedSources()
	if len(sources) == 0 {
		fmt.Println("Welcome to ember — Talk to any data. Get the right screen.")
		fmt.Print("Paste a database DSN / CSV path (or press Enter for zero-config demo): ")
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			return runDemo(cmd, args)
		}
		if err := runConnect(cmd.Context(), line, "", flagReadOnly); err != nil {
			return err
		}
	}
	return runServe(cmd, args)
}

func runDemo(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	reg := connectors.NewRegistry()
	defer reg.CloseAll()

	dataDir, err := server.EmberDataDir()
	if err != nil {
		return err
	}
	dbPath := filepath.Join(dataDir, "demo.db")
	needsSeed := false
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		needsSeed = true
	}

	conn, err := connectors.NewSQLiteConnector("demo", dbPath, flagReadOnly)
	if err != nil {
		return err
	}
	if needsSeed {
		if err := conn.ExecInit(ctx, demo.ShopSQL); err != nil {
			return fmt.Errorf("seed demo db: %w", err)
		}
	}
	reg.Add(conn)
	return startHTTPServer(ctx, reg, dataDir)
}

func runConnect(ctx context.Context, dsnOrFile, name string, readOnly bool) error {
	if name == "" {
		base := filepath.Base(dsnOrFile)
		if idx := strings.Index(base, "?"); idx != -1 {
			base = base[:idx]
		}
		name = strings.TrimSuffix(base, filepath.Ext(base))
		if name == "" || strings.Contains(name, ":") {
			name = "primary"
		}
	}

	conn, err := connectors.Open(ctx, name, dsnOrFile, readOnly)
	if err != nil {
		return err
	}
	_ = conn.Close()

	sources, _ := loadSavedSources()
	var updated []SavedSource
	for _, s := range sources {
		if s.Name != name {
			updated = append(updated, s)
		}
	}
	updated = append(updated, SavedSource{Name: name, DSN: dsnOrFile, ReadOnly: readOnly})
	if err := saveSources(updated); err != nil {
		return err
	}
	fmt.Printf("Connected source %q (%s)\n", name, dsnOrFile)
	return nil
}

func runServe(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	dataDir, err := server.EmberDataDir()
	if err != nil {
		return err
	}
	reg, err := openConfiguredRegistry(ctx)
	if err != nil {
		return err
	}
	defer reg.CloseAll()

	if len(reg.List()) == 0 {
		return fmt.Errorf("no sources connected; run `ember demo` or `ember connect <dsn>`")
	}
	return startHTTPServer(ctx, reg, dataDir)
}

func openConfiguredRegistry(ctx context.Context) (*connectors.Registry, error) {
	reg := connectors.NewRegistry()
	sources, _ := loadSavedSources()
	for _, s := range sources {
		c, err := connectors.Open(ctx, s.Name, s.DSN, s.ReadOnly || flagReadOnly)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not open source %q: %v\n", s.Name, err)
			continue
		}
		reg.Add(c)
	}
	return reg, nil
}

func startHTTPServer(ctx context.Context, reg *connectors.Registry, dataDir string) error {
	if flagHost != "127.0.0.1" && flagHost != "localhost" && flagHost != "::1" {
		fmt.Fprintln(os.Stderr, "WARNING: Ember is bound to a non-loopback address without global auth. Use scoped embed tokens or a reverse proxy.")
	}

	ts, err := server.NewTokenStore(dataDir)
	if err != nil {
		return err
	}
	vs, err := server.NewViewStore(dataDir)
	if err != nil {
		return err
	}

	proposals := connectors.NewProposalStore()
	runner := &agent.ToolRunner{Registry: reg, Proposals: proposals, NoSamples: flagNoSamples}
	ag := agent.NewAgent(runner, agent.LLMConfig{
		BaseURL:   flagBaseURL,
		Model:     flagModel,
		APIKeyEnv: flagAPIKeyEnv,
	})
	srv := server.NewServer(reg, ag, ts, vs, flagReadOnly)
	srv.Proposals = proposals

	addr := fmt.Sprintf("%s:%d", flagHost, flagPort)
	url := fmt.Sprintf("http://%s", addr)
	httpSrv := &http.Server{
		Addr:    addr,
		Handler: srv.Handler(),
	}

	fmt.Printf("ember listening on %s\n", url)
	if !flagNoOpen {
		go openBrowser(url)
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-ctx.Done():
	case <-sigCh:
	case err := <-errCh:
		return err
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return httpSrv.Shutdown(shutCtx)
}

func runAsk(ctx context.Context, question, source, format string) error {
	reg, err := openConfiguredRegistry(ctx)
	if err != nil {
		return err
	}
	defer reg.CloseAll()

	// Fallback to demo DB if no configured sources
	if len(reg.List()) == 0 {
		conn, err := connectors.NewSQLiteConnector("demo", ":memory:", true)
		if err != nil {
			return err
		}
		if err := conn.ExecInit(ctx, demo.ShopSQL); err != nil {
			return err
		}
		reg.Add(conn)
	}
	if source == "" {
		source = reg.List()[0].Name
	}

	if format == "json" || format == "table" {
		// If question looks like a SELECT, run directly; otherwise invoke agent
		conn, err := reg.Get(source)
		if err != nil {
			return err
		}
		trimmed := strings.TrimSpace(strings.ToUpper(question))
		if strings.HasPrefix(trimmed, "SELECT") || strings.HasPrefix(trimmed, "WITH") {
			res, err := conn.Query(ctx, question)
			if err != nil {
				return err
			}
			return printQueryResult(res, format)
		}
	}

	runner := &agent.ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore(), NoSamples: flagNoSamples}
	ag := agent.NewAgent(runner, agent.LLMConfig{
		BaseURL:   flagBaseURL,
		Model:     flagModel,
		APIKeyEnv: flagAPIKeyEnv,
	})

	out, err := ag.Run(ctx, source, question, nil, nil, func(ev agent.StreamEvent) {
		if format == "ui" && ev.Type == "token" {
			fmt.Print(ev.Content)
		}
	})
	if err != nil {
		return err
	}
	if format == "ui" {
		fmt.Println()
		return nil
	}
	if format == "json" {
		b, _ := json.MarshalIndent(map[string]string{"source": source, "openui": out}, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Println(out)
	return nil
}

func printQueryResult(res *connectors.QueryResult, format string) error {
	if format == "json" {
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(res.Columns, "\t"))
	for _, r := range res.Rows {
		strs := make([]string, len(r))
		for i, v := range r {
			strs[i] = fmt.Sprintf("%v", v)
		}
		fmt.Fprintln(w, strings.Join(strs, "\t"))
	}
	return w.Flush()
}

func runMCP(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	reg, err := openConfiguredRegistry(ctx)
	if err != nil {
		return err
	}
	defer reg.CloseAll()

	if len(reg.List()) == 0 {
		conn, err := connectors.NewSQLiteConnector("demo", ":memory:", flagReadOnly)
		if err == nil {
			_ = conn.ExecInit(ctx, demo.ShopSQL)
			reg.Add(conn)
		}
	}

	srv := &mcp.Server{
		Runner: &agent.ToolRunner{
			Registry:  reg,
			Proposals: connectors.NewProposalStore(),
			NoSamples: flagNoSamples,
		},
	}
	return srv.Serve(ctx, os.Stdin, os.Stdout)
}

func buildTokenCmd() *cobra.Command {
	tokenCmd := &cobra.Command{
		Use:   "token",
		Short: "Manage scoped embed tokens",
	}

	var src, origin, ttlStr string
	var ro, allowEdit bool
	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a scoped embed token",
		RunE: func(cmd *cobra.Command, args []string) error {
			dataDir, err := server.EmberDataDir()
			if err != nil {
				return err
			}
			ts, err := server.NewTokenStore(dataDir)
			if err != nil {
				return err
			}
			ttl := 30 * 24 * time.Hour
			if ttlStr != "" {
				if strings.HasSuffix(ttlStr, "d") {
					var days int
					if _, err := fmt.Sscanf(ttlStr, "%dd", &days); err == nil {
						ttl = time.Duration(days) * 24 * time.Hour
					}
				} else if d, err := time.ParseDuration(ttlStr); err == nil {
					ttl = d
				}
			}
			effectiveRO := true
			if allowEdit && !ro {
				effectiveRO = false
			}
			raw, tok, err := ts.Create(src, effectiveRO, origin, ttl)
			if err != nil {
				return err
			}
			fmt.Printf("ID:        %s\nSource:    %s\nReadOnly:  %v\nOrigin:    %s\nExpiresAt: %s\nToken:     %s\n",
				tok.ID, tok.Source, tok.ReadOnly, tok.Origin, tok.ExpiresAt.Format(time.RFC3339), raw)
			return nil
		},
	}
	createCmd.Flags().StringVar(&src, "source", "demo", "Allowed source")
	createCmd.Flags().BoolVar(&ro, "read-only", true, "Read-only token")
	createCmd.Flags().BoolVar(&allowEdit, "allow-edit", false, "Allow mutations via ConfirmChange")
	createCmd.Flags().StringVar(&origin, "origin", "*", "Allowed origin URL")
	createCmd.Flags().StringVar(&ttlStr, "ttl", "30d", "Token TTL (e.g. 30d, 24h)")

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List issued tokens",
		RunE: func(cmd *cobra.Command, args []string) error {
			dataDir, err := server.EmberDataDir()
			if err != nil {
				return err
			}
			ts, err := server.NewTokenStore(dataDir)
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tSOURCE\tREAD_ONLY\tORIGIN\tREVOKED\tEXPIRES")
			for _, t := range ts.List() {
				fmt.Fprintf(w, "%s\t%s\t%v\t%s\t%v\t%s\n", t.ID, t.Source, t.ReadOnly, t.Origin, t.Revoked, t.ExpiresAt.Format(time.RFC3339))
			}
			return w.Flush()
		},
	}

	revokeCmd := &cobra.Command{
		Use:   "revoke <id>",
		Short: "Revoke a token by ID",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dataDir, err := server.EmberDataDir()
			if err != nil {
				return err
			}
			ts, err := server.NewTokenStore(dataDir)
			if err != nil {
				return err
			}
			if err := ts.Revoke(args[0]); err != nil {
				return err
			}
			fmt.Printf("Revoked %s\n", args[0])
			return nil
		},
	}

	tokenCmd.AddCommand(createCmd, listCmd, revokeCmd)
	return tokenCmd
}

func sourcesFilePath() (string, error) {
	dir, err := server.EmberDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sources.json"), nil
}

func loadSavedSources() ([]SavedSource, error) {
	p, err := sourcesFilePath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var out []SavedSource
	err = json.Unmarshal(b, &out)
	return out, err
}

func saveSources(list []SavedSource) error {
	p, err := sourcesFilePath()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

func openBrowser(url string) {
	time.Sleep(350 * time.Millisecond)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
