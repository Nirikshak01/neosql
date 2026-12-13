package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/Nirikshak01/neosql-ui/demo"
	"github.com/Nirikshak01/neosql-ui/internal/agent"
	"github.com/Nirikshak01/neosql-ui/internal/connectors"
	"github.com/Nirikshak01/neosql-ui/internal/mcp"
	"github.com/Nirikshak01/neosql-ui/internal/secrets"
	"github.com/Nirikshak01/neosql-ui/internal/tui"
	"github.com/spf13/cobra"
)

var version = "0.1.0"

var (
	flagBaseURL        string
	flagModel          string
	flagAPIKeyEnv      string
	flagIncludeSamples bool
	flagInsecureTLS    bool
	flagReadOnly       bool
	flagOffline        bool
)

func main() {
	rootCmd := &cobra.Command{
		Use:     "neosql [database-url]",
		Version: version,
		Short:   "Pure terminal database studio + OpenUI Lang renderer",
		Long:    "NeoSQL (neosql-ui) is a clean, keyboard-first terminal database studio for Postgres, MySQL, SQLite, MongoDB, and CSV with an optional OpenUI AI pane.",
		Args:    cobra.MaximumNArgs(1),
		RunE:    runRoot,
	}

	rootCmd.PersistentFlags().StringVar(&flagBaseURL, "base-url", envOrDefault("NEOSQL_BASE_URL", envOrDefault("EMBER_BASE_URL", "")), "OpenAI-compatible API base URL")
	rootCmd.PersistentFlags().StringVar(&flagModel, "model", envOrDefault("NEOSQL_MODEL", envOrDefault("EMBER_MODEL", "")), "Model ID")
	rootCmd.PersistentFlags().StringVar(&flagAPIKeyEnv, "api-key-env", "OPENAI_API_KEY", "Environment variable holding the LLM API key")
	rootCmd.PersistentFlags().BoolVar(&flagIncludeSamples, "include-samples", false, "Opt in to sending sample rows to the LLM (default off)")
	rootCmd.PersistentFlags().BoolVar(&flagInsecureTLS, "insecure-tls", false, "Disable TLS certificate verification on remote DBs (unsafe)")
	rootCmd.PersistentFlags().BoolVar(&flagReadOnly, "read-only", false, "Disable all write/apply operations globally")

	demoCmd := &cobra.Command{
		Use:   "demo",
		Short: "Launch NeoSQL TUI with a seeded SQLite shop database (zero config)",
		RunE:  runDemo,
	}
	demoCmd.Flags().BoolVar(&flagOffline, "offline", false, "Enable offline demo AI mode (no LLM key required)")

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

	mcpCmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run a stdio MCP server exposing list_sources, describe, query, propose_change",
		RunE:  runMCP,
	}

	rootCmd.AddCommand(demoCmd, connectCmd, askCmd, mcpCmd)

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func neosqlDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".neosql")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func runRoot(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	if len(args) == 1 {
		dsn := args[0]
		name := deriveSourceName(dsn)
		conn, err := connectors.OpenWithTLS(ctx, name, dsn, flagReadOnly, flagInsecureTLS)
		if err != nil {
			return err
		}
		reg := connectors.NewRegistry()
		reg.Add(conn)
		defer reg.CloseAll()
		return launchTUI(ctx, cmd, reg, name)
	}

	sources, _ := loadSavedSources()
	if len(sources) == 0 {
		fmt.Println("Welcome to neosql — Pure Terminal Database Studio + OpenUI.")
		fmt.Print("Paste a database URL / CSV path (or press Enter for zero-config demo): ")
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			return runDemo(cmd, args)
		}
		return runRoot(cmd, []string{line})
	}

	reg, err := openConfiguredRegistry(ctx)
	if err != nil {
		return err
	}
	defer reg.CloseAll()
	list := reg.List()
	if len(list) == 0 {
		return fmt.Errorf("no sources connected; run `neosql <database-url>` or `neosql demo`")
	}
	return launchTUI(ctx, cmd, reg, list[0].Name)
}

func deriveSourceName(dsnOrFile string) string {
	if u, err := url.Parse(dsnOrFile); err == nil && u.Scheme != "" {
		db := strings.Trim(u.Path, "/")
		if db != "" {
			return filepath.Base(db)
		}
		if u.Host != "" {
			return u.Host
		}
	}
	base := filepath.Base(dsnOrFile)
	if idx := strings.Index(base, "?"); idx != -1 {
		base = base[:idx]
	}
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if name == "" || strings.Contains(name, ":") {
		return "primary"
	}
	return name
}

func runDemo(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	reg := connectors.NewRegistry()
	defer reg.CloseAll()

	dataDir, err := neosqlDataDir()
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
	return launchTUI(ctx, cmd, reg, "demo")
}

func launchTUI(ctx context.Context, cmd *cobra.Command, reg *connectors.Registry, sourceName string) error {
	settingsPath, _ := tui.DefaultSettingsPath()
	saved, _ := tui.LoadSettings(settingsPath)

	effBaseURL := flagBaseURL
	if effBaseURL == "" {
		effBaseURL = saved.BaseURL
	}
	effModel := flagModel
	if effModel == "" {
		effModel = saved.Model
	}
	effIncludeSamples := flagIncludeSamples || saved.IncludeSamples
	effReadOnly := flagReadOnly || saved.ReadOnly

	savedAPIKey, _ := secrets.ResolveAPIKey(effBaseURL, saved.APIKeyHost, saved.APIKeyStorage, saved.APIKeyEncrypted, nil)

	proposals := connectors.NewProposalStore()
	runner := &agent.ToolRunner{Registry: reg, Proposals: proposals, NoSamples: !effIncludeSamples}
	ag := agent.NewAgent(runner, agent.LLMConfig{
		BaseURL:      effBaseURL,
		Model:        effModel,
		APIKeyEnv:    flagAPIKeyEnv,
		APIKey:       savedAPIKey,
		Offline:      flagOffline,
		MaxToolSteps: saved.MaxToolSteps,
	})

	m, err := tui.New(ctx, reg, sourceName, ag, proposals, effReadOnly)
	if err != nil {
		return err
	}
	ov := tui.RuntimeOverrides{
		FlagReadOnly:       flagReadOnly,
		FlagIncludeSamples: flagIncludeSamples,
	}
	if cmd != nil && cmd.Flags().Changed("base-url") {
		ov.FlagBaseURL = flagBaseURL
	}
	if cmd != nil && cmd.Flags().Changed("model") {
		ov.FlagModel = flagModel
	}
	m.ApplyRuntimeSettings(ov, saved, settingsPath)

	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err = p.Run()
	return err
}

func promptPassphrase() (string, error) {
	fmt.Print("OS keyring unavailable. Enter passphrase for AES-256-GCM encryption: ")
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func runConnect(ctx context.Context, dsnOrFile, name string, readOnly bool) error {
	if name == "" {
		name = deriveSourceName(dsnOrFile)
	}

	conn, err := connectors.OpenWithTLS(ctx, name, dsnOrFile, readOnly, flagInsecureTLS)
	if err != nil {
		return err
	}
	_ = conn.Close()

	saved, err := secrets.StoreSourceDSN(name, dsnOrFile, readOnly, promptPassphrase)
	if err != nil {
		return err
	}

	sources, _ := loadSavedSources()
	var updated []secrets.SavedSource
	for _, s := range sources {
		if s.Name != name {
			updated = append(updated, s)
		}
	}
	updated = append(updated, saved)
	if err := saveSources(updated); err != nil {
		return err
	}
	fmt.Printf("Connected source %q (%s) [storage: %s]\n", name, saved.DSNRedacted, saved.Storage)
	return nil
}

func openConfiguredRegistry(ctx context.Context) (*connectors.Registry, error) {
	reg := connectors.NewRegistry()
	sources, _ := loadSavedSources()
	for _, s := range sources {
		dsn, err := secrets.ResolveSourceDSN(s, promptPassphrase)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not unlock source %q: %v\n", s.Name, err)
			continue
		}
		c, err := connectors.OpenWithTLS(ctx, s.Name, dsn, s.ReadOnly || flagReadOnly, flagInsecureTLS)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not open source %q: %s\n", s.Name, secrets.RedactSecrets(err.Error()))
			continue
		}
		reg.Add(c)
	}
	return reg, nil
}

func runAsk(ctx context.Context, question, source, format string) error {
	reg, err := openConfiguredRegistry(ctx)
	if err != nil {
		return err
	}
	defer reg.CloseAll()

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

	runner := &agent.ToolRunner{Registry: reg, Proposals: connectors.NewProposalStore(), NoSamples: !flagIncludeSamples}
	ag := agent.NewAgent(runner, agent.LLMConfig{
		BaseURL:   flagBaseURL,
		Model:     flagModel,
		APIKeyEnv: flagAPIKeyEnv,
		Offline:   flagOffline,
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
			NoSamples: !flagIncludeSamples,
		},
	}
	return srv.Serve(ctx, os.Stdin, os.Stdout)
}

func sourcesFilePath() (string, error) {
	dir, err := neosqlDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sources.json"), nil
}

func loadSavedSources() ([]secrets.SavedSource, error) {
	p, err := sourcesFilePath()
	if err != nil {
		return nil, err
	}
	return secrets.ReadSavedSources(p)
}

func saveSources(list []secrets.SavedSource) error {
	p, err := sourcesFilePath()
	if err != nil {
		return err
	}
	return secrets.WriteSavedSources(p, list)
}
