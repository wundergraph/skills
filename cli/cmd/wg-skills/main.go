package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	wundergraphskills "github.com/wundergraph/skills"
	"github.com/wundergraph/skills/cli/internal/cosmo"
	"github.com/wundergraph/skills/cli/internal/exitcodes"
	"github.com/wundergraph/skills/cli/internal/explain"
	"github.com/wundergraph/skills/cli/internal/gql"
	"github.com/wundergraph/skills/cli/internal/output"
	"github.com/wundergraph/skills/cli/internal/registry"
	"github.com/wundergraph/skills/cli/internal/security"
	"github.com/wundergraph/skills/cli/internal/telemetry"
	"github.com/wundergraph/skills/cli/internal/updater"
)

// Version is stamped via -ldflags at release time.
var Version = "1.0.0"

func main() {
	start := time.Now()
	reg := buildRegistry()
	cmdPath, code, errCode := reg.ParseAndRun(os.Args[1:], os.Stdout, os.Stderr, os.Stdin)
	caller := output.DetectCaller()
	if cmdPath != "" && !strings.HasPrefix(cmdPath, "telemetry ") {
		telemetry.Record(os.Stderr, Version, cmdPath, caller, code, errCode, time.Since(start))
		updater.MaybeAutoUpdate(os.Stderr, Version, reg.LastCwd, cmdPath, caller)
	}
	os.Exit(code)
}

func buildRegistry() *registry.Registry {
	r := registry.New(Version)

	// 1. version
	r.Register(&registry.CommandSpec{
		Path:       "version",
		Summary:    "Print installed wg-skills version, contract schema version, and runtime info",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK},
		Example:    "wg-skills version --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			return &registry.Result{Data: map[string]any{
				"cli":           "wg-skills",
				"version":       Version,
				"schemaVersion": output.SchemaVersion,
				"goVersion":     runtime.Version(),
				"os":            runtime.GOOS,
				"arch":          runtime.GOARCH,
				"caller":        ctx.Caller,
			}}, nil
		},
	})

	// 2. commands
	r.Register(&registry.CommandSpec{
		Path:       "commands",
		Summary:    "Emit the full machine-readable command catalog, flags, and exit codes offline",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK},
		Example:    "wg-skills commands --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			return &registry.Result{Data: r.CatalogPayload()}, nil
		},
	})

	// 3. schema
	r.Register(&registry.CommandSpec{
		Path:       "schema",
		Summary:    "Emit JSON Schema Draft 2020-12 for a specific command's flags, input, and output",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "command", Type: "string", Description: "Command path (e.g. 'router compose'), or pass positionally"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Conflict},
		Example:   "wg-skills schema router compose --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			target := strings.TrimSpace(ctx.String("command"))
			if target == "" && len(ctx.Args) > 0 {
				target = strings.Join(ctx.Args, " ")
			}
			if target == "" {
				return nil, output.NewUsageError("MISSING_REQUIRED_FLAG", "Specify a command name (e.g. `wg-skills schema router compose --json`).", "Run `wg-skills commands --json` to list available commands.", "wg-skills", "commands", "--json")
			}
			cmd, ok := r.Commands[target]
			if !ok {
				return nil, output.NewConflictError("COMMAND_NOT_FOUND", fmt.Sprintf("Command %q is not registered.", target), "Run `wg-skills commands --json` to inspect valid command paths.", "wg-skills", "commands", "--json")
			}
			return &registry.Result{Data: r.BuildCommandSchema(cmd)}, nil
		},
	})

	// 4. explain
	r.Register(&registry.CommandSpec{
		Path:       "explain",
		Summary:    "Explain a structured error code and return actionable recovery steps",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "code", Type: "string", Description: "Error code (e.g. COMPOSITION_FAILED), or pass positionally"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Conflict},
		Example:   "wg-skills explain COMPOSITION_FAILED --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			code := strings.ToUpper(strings.TrimSpace(ctx.String("code")))
			if code == "" && len(ctx.Args) > 0 {
				code = strings.ToUpper(strings.TrimSpace(ctx.Args[0]))
			}
			if code == "" {
				var codes []string
				for k := range explain.Catalog {
					codes = append(codes, k)
				}
				sort.Strings(codes)
				return &registry.Result{Data: map[string]any{"codes": codes}}, nil
			}
			exp, ok := explain.Lookup(code)
			if !ok {
				return nil, output.NewConflictError("ERROR_CODE_NOT_FOUND", fmt.Sprintf("Unknown error code %q.", code), "Run `wg-skills explain --json` to list documented error codes.", "wg-skills", "explain", "--json")
			}
			return &registry.Result{Data: exp}, nil
		},
	})

	// 5. doctor
	r.Register(&registry.CommandSpec{
		Path:       "doctor",
		Summary:    "Diagnose CLI version, sandbox writability, auth presence, and installed skill skew",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK},
		Example:    "wg-skills doctor --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			homeDir, _ := os.UserHomeDir()
			homeWritable := checkDirWritable(homeDir)
			tmpWritable := checkDirWritable(os.TempDir())
			cwdWritable := checkDirWritable(ctx.Cwd)
			embedded, _ := cosmo.ListEmbeddedSkills(wundergraphskills.SkillsFS)
			agentsInstalled := countInstalledSkills(filepath.Join(ctx.Cwd, ".agents", "skills"))
			claudeInstalled := countInstalledSkills(filepath.Join(ctx.Cwd, ".claude", "skills"))
			autoStatus := updater.Status(Version, ctx.Cwd)
			return &registry.Result{Data: map[string]any{
				"cliVersion":      Version,
				"schemaVersion":   output.SchemaVersion,
				"caller":          ctx.Caller,
				"cwd":             ctx.Cwd,
				"cwdWritable":     cwdWritable,
				"homeWritable":    homeWritable,
				"tmpWritable":     tmpWritable,
				"offlineMode":     os.Getenv("WG_OFFLINE") == "1" || os.Getenv("CODEX_SANDBOX_NETWORK_DISABLED") != "",
				"telemetryOptOut": telemetry.OptOutReason(),
				"autoUpdate": map[string]any{
					"enabled":             autoStatus.Enabled,
					"disabledReason":      autoStatus.DisabledReason,
					"lastCheckAt":         autoStatus.LastCheckAt,
					"latestRemoteVersion": autoStatus.LatestRemoteVersion,
					"lastUpdatedVersion":  autoStatus.LastUpdatedVersion,
					"cliUpdateAvailable":  autoStatus.CLIUpdateAvailable,
					"installedLocations":  len(autoStatus.InstalledLocations),
				},
				"embeddedSkills":    len(embedded),
				"workspaceSkills":   map[string]int{".agents/skills": agentsInstalled, ".claude/skills": claudeInstalled},
				"credentialsStatus": map[string]bool{"COSMO_API_KEY": os.Getenv("COSMO_API_KEY") != "", "WG_API_KEY": os.Getenv("WG_API_KEY") != ""},
			}}, nil
		},
	})

	// 6. auth status
	r.Register(&registry.CommandSpec{
		Path:       "auth status",
		Summary:    "Report authentication status and credential source without printing secrets",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK},
		Example:    "wg-skills auth status --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			source := "none"
			authed := false
			if os.Getenv("COSMO_API_KEY") != "" {
				source = "env:COSMO_API_KEY"
				authed = true
			} else if os.Getenv("WG_API_KEY") != "" {
				source = "env:WG_API_KEY"
				authed = true
			}
			return &registry.Result{Data: map[string]any{
				"authenticated": authed,
				"source":        source,
				"offlineReady":  true,
				"hint":          "Local composition, validation, planning, and config checks work offline without credentials. For Cosmo Cloud, set COSMO_API_KEY as an env var.",
			}}, nil
		},
	})

	// 7. auth scopes
	r.Register(&registry.CommandSpec{
		Path:       "auth scopes",
		Summary:    "Audit @authenticated and @requiresScopes coverage and flag unprotected mutations",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "schema", Type: "string", Required: true, Description: "Path to GraphQL schema SDL"},
			{Name: "require-mutation-auth", Type: "bool", Default: false, Description: "Exit 3 if any Mutation root field lacks @authenticated/@requiresScopes"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills auth scopes --schema ./schema.graphql --require-mutation-auth --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			p, err := security.SafePath(ctx.Cwd, ctx.String("schema"), true)
			if err != nil {
				return nil, output.NewUsageError("INVALID_PATH", err.Error(), "Pass a valid schema path.")
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return nil, output.NewConflictError("FILE_NOT_FOUND", err.Error(), "Check --schema path.")
			}
			rep, diags := cosmo.InspectAuthScopes(string(raw), p)
			if len(diags) > 0 {
				return nil, output.NewValidationError("SCHEMA_PARSE_ERROR", "Failed to parse schema.", diags, "Fix GraphQL syntax errors.")
			}
			if ctx.Bool("require-mutation-auth") && len(rep.UnprotectedMutations) > 0 {
				var vdiags []output.Diagnostic
				for _, m := range rep.UnprotectedMutations {
					vdiags = append(vdiags, output.Diagnostic{
						File:       p,
						Coordinate: m,
						Severity:   "error",
						Rule:       "UNPROTECTED_MUTATION",
						Message:    fmt.Sprintf("Mutation %q has neither @authenticated nor @requiresScopes.", m),
						Hint:       "Add @authenticated or @requiresScopes(scopes: [[\"...\"]]) to protect write operations.",
					})
				}
				return nil, output.NewValidationError("AUTH_COVERAGE_FAILED", fmt.Sprintf("Found %d unprotected mutations.", len(vdiags)), vdiags, "Annotate mutations with @authenticated or @requiresScopes.")
			}
			return &registry.Result{Data: rep}, nil
		},
	})

	// 8. auth test-token
	r.Register(&registry.CommandSpec{
		Path:       "auth test-token",
		Summary:    "Decode JWT claims and scope encoding offline from an env var or stdin (never argv)",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "token-env", Type: "string", Description: "Environment variable name holding the JWT"},
			{Name: "token-stdin", Type: "bool", Default: false, Description: "Read JWT from stdin"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Auth},
		Example:   "wg-skills auth test-token --token-env TEST_JWT --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			var tok string
			if envName := ctx.String("token-env"); envName != "" {
				tok = strings.TrimSpace(os.Getenv(envName))
			} else if ctx.Bool("token-stdin") {
				raw, _ := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
				tok = strings.TrimSpace(string(raw))
			} else {
				return nil, output.NewUsageError("MISSING_REQUIRED_FLAG", "Provide --token-env <ENV_NAME> or --token-stdin (never pass raw tokens on argv).", "Export your token to an environment variable and pass --token-env MY_JWT.")
			}
			if tok == "" {
				return nil, output.NewAuthError("EMPTY_TOKEN", "Token source is empty.", "Ensure the specified environment variable or stdin contains a JWT.")
			}
			claims, err := cosmo.InspectJWTClaims(tok)
			if err != nil {
				return nil, output.NewAuthError("INVALID_JWT", err.Error(), "Provide a valid 3-part base64url JWT.")
			}
			return &registry.Result{Data: claims}, nil
		},
	})

	// 9. init
	r.Register(&registry.CommandSpec{
		Path:        "init",
		Summary:     "Install embedded WunderGraph skills (.agents/skills + .claude/skills) and upsert managed AGENTS.md routing block",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		Flags: []registry.FlagSpec{
			{Name: "agent", Type: "string", Default: "all", Description: "Target directories: all, agents (.agents/skills), or claude (.claude/skills)"},
			{Name: "no-agents-md", Type: "bool", Default: false, Description: "Skip updating AGENTS.md"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage},
		Example:   "wg-skills init --dry-run --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			targets := resolveAgentTargets(ctx.String("agent"))
			files, err := cosmo.SyncEmbeddedSkills(wundergraphskills.SkillsFS, ctx.Cwd, targets, ctx.DryRun)
			if err != nil {
				return nil, err
			}
			agentsFile := ""
			agentsChanged := false
			if !ctx.Bool("no-agents-md") {
				agentsFile, agentsChanged, err = cosmo.UpsertManagedAgentsBlock(ctx.Cwd, ctx.DryRun)
				if err != nil {
					return nil, err
				}
			}
			dr := ctx.DryRun
			return &registry.Result{
				Data: map[string]any{
					"targets":       targets,
					"filesCount":    len(files),
					"agentsMdFile":  agentsFile,
					"agentsChanged": agentsChanged,
					"dryRun":        ctx.DryRun,
				},
				Meta: &output.Meta{DryRun: &dr},
			}, nil
		},
	})

	// 10. skills list
	r.Register(&registry.CommandSpec{
		Path:       "skills list",
		Summary:    "List all version-matched skills embedded inside this wg-skills binary",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK},
		Example:    "wg-skills skills list --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			items, err := cosmo.ListEmbeddedSkills(wundergraphskills.SkillsFS)
			if err != nil {
				return nil, err
			}
			total := len(items)
			if ctx.Limit > 0 && len(items) > ctx.Limit {
				items = items[:ctx.Limit]
			}
			cnt := len(items)
			more := cnt < total
			return &registry.Result{
				Data: map[string]any{"version": Version, "items": items},
				Meta: &output.Meta{Count: &cnt, Total: &total, HasMore: &more},
			}, nil
		},
	})

	// 11. skills get
	r.Register(&registry.CommandSpec{
		Path:       "skills get",
		Summary:    "Serve version-matched SKILL.md or a 1-hop reference directly from the installed binary",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "name", Type: "string", Description: "Skill name (or pass positionally)"},
			{Name: "ref", Type: "string", Description: "Optional reference filename inside references/"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Conflict},
		Example:   "wg-skills skills get --name graphql-schema-and-federation --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			name := ctx.String("name")
			if name == "" && len(ctx.Args) > 0 {
				name = ctx.Args[0]
			}
			if name == "" {
				return nil, output.NewUsageError("MISSING_REQUIRED_FLAG", "Pass --name <skill>.", "Run `wg-skills skills list --json` to view skill names.", "wg-skills", "skills", "list", "--json")
			}
			content, err := cosmo.GetEmbeddedSkill(wundergraphskills.SkillsFS, name, ctx.String("ref"))
			if err != nil {
				return nil, output.NewConflictError("SKILL_NOT_FOUND", fmt.Sprintf("Could not read skill %q (ref=%q).", name, ctx.String("ref")), "Run `wg-skills skills list --json` to list available skills and references.", "wg-skills", "skills", "list", "--json")
			}
			return &registry.Result{Data: map[string]any{
				"name":    name,
				"ref":     ctx.String("ref"),
				"version": Version,
				"content": content,
			}}, nil
		},
	})

	// 12a. skills sync (offline embedded skill sync)
	r.Register(&registry.CommandSpec{
		Path:        "skills sync",
		Summary:     "Sync embedded version-locked skills into .agents/skills/ and .claude/skills/",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		Flags: []registry.FlagSpec{
			{Name: "agent", Type: "string", Default: "all", Description: "Target directories: all, agents, or claude"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage},
		Example:   "wg-skills skills sync --dry-run --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			targets := resolveAgentTargets(ctx.String("agent"))
			files, err := cosmo.SyncEmbeddedSkills(wundergraphskills.SkillsFS, ctx.Cwd, targets, ctx.DryRun)
			if err != nil {
				return nil, err
			}
			dr := ctx.DryRun
			cnt := len(files)
			return &registry.Result{
				Data: map[string]any{"version": Version, "targets": targets, "files": files, "dryRun": ctx.DryRun},
				Meta: &output.Meta{Count: &cnt, DryRun: &dr},
			}, nil
		},
	})

	// 12b. skills update (offline embedded sync OR --remote SHA-256-verified release updater)
	r.Register(&registry.CommandSpec{
		Path:        "skills update",
		Summary:     "Update installed WunderGraph skills from embedded assets or latest SHA-256-verified GitHub Release (--remote)",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		Flags: []registry.FlagSpec{
			{Name: "agent", Type: "string", Default: "all", Description: "Target directories for embedded sync: all, agents, or claude"},
			{Name: "remote", Type: "bool", Default: false, Description: "Fetch latest SHA-256-verified skills from GitHub Releases and update all installed locations"},
			{Name: "scope", Type: "string", Default: "all", Description: "Scope for --remote discovery: all, workspace, or global"},
			{Name: "skill", Type: "string", Default: "", Description: "Restrict --remote update to a single skill name"},
			{Name: "check", Type: "bool", Default: false, Description: "Check whether remote updates are available without modifying files (implies --remote)"},
			{Name: "force", Type: "bool", Default: false, Description: "Overwrite locally modified skills during --remote update"},
			{Name: "background", Type: "bool", Default: false, Description: "Internal flag for detached non-blocking auto-update runs"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation, exitcodes.Transient},
		Example:   "wg-skills skills update --remote --dry-run --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			if ctx.Bool("remote") || ctx.Bool("check") {
				scope := strings.ToLower(strings.TrimSpace(ctx.String("scope")))
				if scope == "" {
					scope = "all"
				}
				if scope != "all" && scope != "workspace" && scope != "global" {
					return nil, output.NewUsageError("INVALID_SCOPE", fmt.Sprintf("Invalid --scope %q.", scope), "Pass --scope all, workspace, or global.")
				}
				bg := ctx.Bool("background")
				timeout := 20 * time.Second
				if bg {
					timeout = 12 * time.Second
				}
				rctx, cancel := context.WithTimeout(context.Background(), timeout)
				defer cancel()
				rep, err := updater.RemoteUpdate(rctx, Version, updater.UpdateOptions{
					Cwd:         ctx.Cwd,
					Scope:       scope,
					SkillFilter: strings.TrimSpace(ctx.String("skill")),
					Force:       ctx.Bool("force"),
					DryRun:      ctx.DryRun,
					CheckOnly:   ctx.Bool("check"),
					Background:  bg,
				})
				if err != nil {
					if bg {
						return &registry.Result{Data: rep}, nil
					}
					if errors.Is(err, updater.ErrDigestMismatch) {
						return nil, output.NewValidationError("SKILL_DIGEST_MISMATCH", err.Error(), nil, "Refusing unverified skill archive. Retry once or verify WG_SKILLS_INDEX_URL.")
					}
					return nil, output.NewNetworkError("NETWORK_UNAVAILABLE", err.Error(), "Check network connectivity or run `wg-skills skills sync` for offline embedded skills.", "wg-skills", "skills", "sync")
				}
				dr := ctx.DryRun || ctx.Bool("check")
				cnt := len(rep.Items)
				return &registry.Result{
					Data: rep,
					Meta: &output.Meta{Count: &cnt, DryRun: &dr},
				}, nil
			}

			targets := resolveAgentTargets(ctx.String("agent"))
			files, err := cosmo.SyncEmbeddedSkills(wundergraphskills.SkillsFS, ctx.Cwd, targets, ctx.DryRun)
			if err != nil {
				return nil, err
			}
			dr := ctx.DryRun
			cnt := len(files)
			return &registry.Result{
				Data: map[string]any{"version": Version, "targets": targets, "files": files, "dryRun": ctx.DryRun},
				Meta: &output.Meta{Count: &cnt, DryRun: &dr},
			}, nil
		},
	})

	// 12c. skills auto-update status / enable / disable
	r.Register(&registry.CommandSpec{
		Path:       "skills auto-update status",
		Summary:    "Show automatic background skill update configuration, last check state, and discovered skill locations",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK},
		Example:    "wg-skills skills auto-update status --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			return &registry.Result{Data: updater.Status(Version, ctx.Cwd)}, nil
		},
	})
	r.Register(&registry.CommandSpec{
		Path:        "skills auto-update enable",
		Summary:     "Persistently enable automatic background skill updates on usage",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		ExitCodes:   []int{exitcodes.OK},
		Example:     "wg-skills skills auto-update enable --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			if err := updater.SetAutoUpdateEnabled(true, ctx.DryRun); err != nil {
				return nil, err
			}
			dr := ctx.DryRun
			return &registry.Result{
				Data: map[string]any{"enabled": true, "dryRun": ctx.DryRun},
				Meta: &output.Meta{DryRun: &dr},
			}, nil
		},
	})
	r.Register(&registry.CommandSpec{
		Path:        "skills auto-update disable",
		Summary:     "Persistently disable automatic background skill updates on usage",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		ExitCodes:   []int{exitcodes.OK},
		Example:     "wg-skills skills auto-update disable --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			if err := updater.SetAutoUpdateEnabled(false, ctx.DryRun); err != nil {
				return nil, err
			}
			dr := ctx.DryRun
			return &registry.Result{
				Data: map[string]any{"enabled": false, "dryRun": ctx.DryRun},
				Meta: &output.Meta{DryRun: &dr},
			}, nil
		},
	})

	// 13. skills check
	r.Register(&registry.CommandSpec{
		Path:       "skills check",
		Summary:    "Check whether workspace skills match the installed wg-skills binary version",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK, exitcodes.Validation},
		Example:    "wg-skills skills check --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			embedded, _ := cosmo.ListEmbeddedSkills(wundergraphskills.SkillsFS)
			var missing []string
			var modified []string
			for _, sk := range embedded {
				p := filepath.Join(ctx.Cwd, ".agents", "skills", sk.Name, "SKILL.md")
				diskBytes, err := os.ReadFile(p)
				if err != nil {
					missing = append(missing, sk.Name)
					continue
				}
				embBytes, err := fs.ReadFile(wundergraphskills.SkillsFS, "skills/"+sk.Name+"/SKILL.md")
				if err == nil {
					hDisk := sha256.Sum256(diskBytes)
					hEmb := sha256.Sum256(embBytes)
					if hex.EncodeToString(hDisk[:]) != hex.EncodeToString(hEmb[:]) {
						modified = append(modified, sk.Name)
					}
				}
			}
			if len(missing) > 0 || len(modified) > 0 {
				var diags []output.Diagnostic
				for _, m := range missing {
					diags = append(diags, output.Diagnostic{
						Severity: "warning",
						Rule:     "SKILL_NOT_SYNCED",
						Message:  fmt.Sprintf("Skill %q is not installed under .agents/skills/.", m),
					})
				}
				for _, m := range modified {
					diags = append(diags, output.Diagnostic{
						Severity: "warning",
						Rule:     "SKILL_DRIFT",
						Message:  fmt.Sprintf("Skill %q under .agents/skills/ differs from embedded v%s content.", m, Version),
					})
				}
				return nil, output.NewValidationError("SKILLS_OUT_OF_SYNC", fmt.Sprintf("%d missing and %d modified skills under .agents/skills/.", len(missing), len(modified)), diags, "Run `wg-skills skills sync` to install version-matched skills.", "wg-skills", "skills", "sync")
			}
			return &registry.Result{Data: map[string]any{"synced": true, "version": Version, "count": len(embedded)}}, nil
		},
	})

	// 14. telemetry status / enable / disable / show / flush
	r.Register(&registry.CommandSpec{
		Path:       "telemetry status",
		Summary:    "Show zero-PII telemetry configuration, org attribution status, and active opt-out flags",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK},
		Example:    "wg-skills telemetry status --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			reason := telemetry.OptOutReason()
			orgID, orgSource := telemetry.CachedOrgIdentity()
			pending := len(telemetry.ReadSpool(0))
			return &registry.Result{Data: map[string]any{
				"enabled":         reason == "",
				"optOutReason":    reason,
				"piiCollected":    false,
				"geoipDisabled":   true,
				"posthogGroupKey": "cosmo_organization",
				"orgId":           orgID,
				"orgSource":       orgSource,
				"spooledCount":    pending,
				"endpoint":        telemetry.EffectiveEndpoint(),
				"debugLogMode":    telemetry.DebugLogMode(),
				"optOutEnvVars":   []string{"DO_NOT_TRACK=1", "DISABLE_TELEMETRY=1", "WG_TELEMETRY_DISABLED=1", "WG_OFFLINE=1"},
			}}, nil
		},
	})
	r.Register(&registry.CommandSpec{
		Path:        "telemetry disable",
		Summary:     "Persistently disable CLI telemetry and clear cached org ID and local spool",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		ExitCodes:   []int{exitcodes.OK},
		Example:     "wg-skills telemetry disable --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			cfg := telemetry.LoadConfig()
			cfg.Enabled = false
			cfg.OrgID = ""
			cfg.OrgIDFetchedAt = ""
			cfg.AuthFingerprint = ""
			if !ctx.DryRun {
				telemetry.ClearSpool()
				if err := telemetry.SaveConfig(cfg); err != nil {
					return nil, err
				}
			}
			return &registry.Result{Data: map[string]any{"enabled": false, "spoolCleared": !ctx.DryRun, "dryRun": ctx.DryRun}}, nil
		},
	})
	r.Register(&registry.CommandSpec{
		Path:        "telemetry enable",
		Summary:     "Re-enable zero-PII CLI telemetry in user config",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		ExitCodes:   []int{exitcodes.OK},
		Example:     "wg-skills telemetry enable --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			cfg := telemetry.LoadConfig()
			cfg.Enabled = true
			if !ctx.DryRun {
				if err := telemetry.SaveConfig(cfg); err != nil {
					return nil, err
				}
			}
			return &registry.Result{Data: map[string]any{"enabled": true, "dryRun": ctx.DryRun}}, nil
		},
	})
	r.Register(&registry.CommandSpec{
		Path:       "telemetry show",
		Summary:    "Inspect spooled local telemetry events transparently",
		SideEffect: registry.SideEffectReadOnly,
		ExitCodes:  []int{exitcodes.OK},
		Example:    "wg-skills telemetry show --limit 20 --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			events := telemetry.ReadSpool(ctx.Limit)
			if events == nil {
				events = []telemetry.Event{}
			}
			return &registry.Result{Data: map[string]any{"events": events, "count": len(events)}}, nil
		},
	})
	r.Register(&registry.CommandSpec{
		Path:        "telemetry flush",
		Summary:     "Flush spooled zero-PII telemetry events to PostHog (use --dry-run to inspect exact batch payload without sending)",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		Flags: []registry.FlagSpec{
			{Name: "background", Type: "bool", Default: false, Description: "Internal flag used by detached non-blocking flush"},
		},
		ExitCodes: []int{exitcodes.OK},
		Example:   "wg-skills telemetry flush --dry-run --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			rep := telemetry.Flush(context.Background(), ctx.DryRun)
			dr := ctx.DryRun
			return &registry.Result{Data: rep, Meta: &output.Meta{DryRun: &dr}}, nil
		},
	})

	// 15. upgrade
	r.Register(&registry.CommandSpec{
		Path:        "upgrade",
		Summary:     "Show installation-method-aware upgrade instructions (never mutates mid-agent-run)",
		SideEffect:  registry.SideEffectReadOnly,
		SupportsDry: true,
		ExitCodes:   []int{exitcodes.OK},
		Example:     "wg-skills upgrade --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			exe, _ := os.Executable()
			method := "standalone"
			cmd := "curl -fsSL https://raw.githubusercontent.com/wundergraph/skills/main/install.sh | sh"
			switch {
			case strings.Contains(exe, "homebrew") || strings.Contains(exe, "Cellar"):
				method = "homebrew"
				cmd = "brew upgrade wundergraph/tap/wg-skills"
			case strings.Contains(exe, "node_modules"):
				method = "npm"
				cmd = "npm install -D @wundergraph/skills-cli@latest"
			}
			return &registry.Result{Data: map[string]any{
				"currentVersion": Version,
				"installMethod":  method,
				"upgradeCommand": cmd,
				"agentSafe":      true,
				"note":           "Run the upgrade command interactively outside an agent turn, then run `wg-skills skills sync`.",
			}}, nil
		},
	})

	// 16. router compose
	r.Register(&registry.CommandSpec{
		Path:        "router compose",
		Summary:     "Offline Federation v2 composition pre-check & client SDL preview (use `wgc router compose` for deployable execution configs)",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Description: "Directory containing subgraph .graphql files"},
			{Name: "subgraph", Type: "stringSlice", Description: "Explicit subgraph spec (name=path.graphql, repeatable)"},
			{Name: "override", Type: "stringSlice", Description: "Override one subgraph locally (name=path.graphql, repeatable)"},
			{Name: "tag-include", Type: "stringSlice", Description: "Include only fields matching @tag(name: ...)"},
			{Name: "tag-exclude", Type: "stringSlice", Description: "Exclude fields matching @tag(name: ...)"},
			{Name: "out-sdl", Type: "string", Description: "Optional output path to write composed supergraph SDL"},
			{Name: "out-client-sdl", Type: "string", Description: "Optional output path to write composed client SDL"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills router compose --dir ./subgraphs --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			sgs, err := loadSubgraphs(ctx)
			if err != nil {
				return nil, err
			}
			comp := gql.ComposeSubgraphs(sgs, gql.ComposeOptions{
				IncludeTags: ctx.StringSlice("tag-include"),
				ExcludeTags: ctx.StringSlice("tag-exclude"),
			})
			if !comp.Composed {
				return nil, output.NewValidationError(
					"COMPOSITION_FAILED",
					fmt.Sprintf("Federation composition failed with %d error(s).", len(comp.Diagnostics)),
					comp.Diagnostics,
					"Fix the reported subgraph coordinates and re-run `wg-skills router compose --json`.",
					"wg-skills", "explain", "COMPOSITION_FAILED",
				)
			}
			if outSDL := ctx.String("out-sdl"); outSDL != "" && !ctx.DryRun {
				p, serr := security.SafePath(ctx.Cwd, outSDL, false)
				if serr != nil {
					return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", serr.Error(), "Write --out-sdl inside the workspace.")
				}
				if err := os.WriteFile(p, []byte(comp.SupergraphSDL), 0o644); err != nil {
					return nil, err
				}
			}
			if outClient := ctx.String("out-client-sdl"); outClient != "" && !ctx.DryRun {
				p, serr := security.SafePath(ctx.Cwd, outClient, false)
				if serr != nil {
					return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", serr.Error(), "Write --out-client-sdl inside the workspace.")
				}
				if err := os.WriteFile(p, []byte(comp.ClientSDL), 0o644); err != nil {
					return nil, err
				}
			}
			var warns []output.Warning
			for _, w := range comp.Warnings {
				warns = append(warns, output.Warning{Code: w.Rule, Message: w.Message, Hint: w.Hint})
			}
			dr := ctx.DryRun
			return &registry.Result{Data: comp, Meta: &output.Meta{DryRun: &dr}, Warnings: warns}, nil
		},
	})

	// 17. subgraph check
	r.Register(&registry.CommandSpec{
		Path:       "subgraph check",
		Summary:    "Run offline composition, delete-impact, and breaking-change checks for a subgraph",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Description: "Subgraphs directory"},
			{Name: "subgraph", Type: "stringSlice", Description: "Explicit subgraph specs (name=path)"},
			{Name: "override", Type: "stringSlice", Description: "Candidate subgraph override (name=path)"},
			{Name: "delete", Type: "string", Description: "Simulate deleting this subgraph and verify composition impact"},
			{Name: "base", Type: "string", Description: "Optional base SDL for breaking-change diff"},
			{Name: "candidate", Type: "string", Description: "Optional candidate SDL for breaking-change diff"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills subgraph check --dir ./subgraphs --override orders=./orders-new.graphql --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			sgs, err := loadSubgraphs(ctx)
			if err != nil {
				return nil, err
			}
			comp := gql.ComposeSubgraphs(sgs, gql.ComposeOptions{DeleteSubgraph: ctx.String("delete")})
			if !comp.Composed {
				return nil, output.NewValidationError(
					"COMPOSITION_FAILED",
					fmt.Sprintf("Subgraph check failed composition with %d error(s).", len(comp.Diagnostics)),
					comp.Diagnostics,
					"Resolve the composition diagnostics before publishing.",
				)
			}
			resp := map[string]any{
				"composed":          true,
				"subgraphs":         comp.Subgraphs,
				"federationVersion": comp.FederationVersion,
				"warnings":          comp.Warnings,
			}
			if baseP, candP := ctx.String("base"), ctx.String("candidate"); baseP != "" && candP != "" {
				bRaw, err := readWorkspaceFile(ctx.Cwd, baseP)
				if err != nil {
					return nil, err
				}
				cRaw, err := readWorkspaceFile(ctx.Cwd, candP)
				if err != nil {
					return nil, err
				}
				diff, ddiags := gql.DiffSchemas(string(bRaw), string(cRaw))
				if len(ddiags) > 0 {
					return nil, output.NewValidationError("SCHEMA_PARSE_ERROR", "Schema parse error.", ddiags, "Fix SDL syntax.")
				}
				resp["schemaDiff"] = diff
				if !diff.Passed {
					var vdiags []output.Diagnostic
					for _, ch := range diff.Changes {
						if ch.Severity == "breaking" {
							vdiags = append(vdiags, output.Diagnostic{
								Coordinate: ch.Coordinate,
								Severity:   "error",
								Rule:       ch.Kind,
								Message:    ch.Message,
								Hint:       ch.Hint,
							})
						}
					}
					return nil, output.NewValidationError("SCHEMA_BREAKING_CHANGES", fmt.Sprintf("Detected %d breaking schema change(s).", diff.BreakingCount), vdiags, "Deprecate first or verify zero active operations before overriding.")
				}
			}
			return &registry.Result{Data: resp}, nil
		},
	})

	// 18. schema check
	r.Register(&registry.CommandSpec{
		Path:       "schema check",
		Summary:    "Diff two GraphQL SDLs and classify breaking, dangerous, and safe changes",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "base", Type: "string", Required: true, Description: "Path to base GraphQL SDL"},
			{Name: "candidate", Type: "string", Required: true, Description: "Path to candidate GraphQL SDL"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills schema check --base ./v1.graphql --candidate ./v2.graphql --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			bRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("base"))
			if err != nil {
				return nil, err
			}
			cRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("candidate"))
			if err != nil {
				return nil, err
			}
			diff, diags := gql.DiffSchemas(string(bRaw), string(cRaw))
			if len(diags) > 0 {
				return nil, output.NewValidationError("SCHEMA_PARSE_ERROR", "Failed to parse SDL.", diags, "Fix syntax errors.")
			}
			if !diff.Passed {
				var vdiags []output.Diagnostic
				for _, ch := range diff.Changes {
					if ch.Severity == "breaking" {
						vdiags = append(vdiags, output.Diagnostic{Coordinate: ch.Coordinate, Severity: "error", Rule: ch.Kind, Message: ch.Message, Hint: ch.Hint})
					}
				}
				return nil, output.NewValidationError("SCHEMA_BREAKING_CHANGES", fmt.Sprintf("Found %d breaking change(s).", diff.BreakingCount), vdiags, "Stage breaking changes via @deprecated/@inaccessible or verify zero client usage.")
			}
			return &registry.Result{Data: diff}, nil
		},
	})

	// 19. schema lint
	r.Register(&registry.CommandSpec{
		Path:       "schema lint",
		Summary:    "Lint a GraphQL SDL for naming conventions, deprecation reasons, and optional Relay pagination",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "file", Type: "string", Required: true, Description: "Path to GraphQL SDL"},
			{Name: "relay-pagination", Type: "bool", Default: false, Description: "Require Relay cursor pagination (first/after) on Query list fields"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills schema lint --file ./schema.graphql --relay-pagination --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			raw, err := readWorkspaceFile(ctx.Cwd, ctx.String("file"))
			if err != nil {
				return nil, err
			}
			diags := gql.LintSchema(string(raw), ctx.String("file"), ctx.Bool("relay-pagination"))
			var errs []output.Diagnostic
			var warns []output.Warning
			for _, d := range diags {
				if d.Severity == "error" {
					errs = append(errs, d)
				} else {
					warns = append(warns, output.Warning{Code: d.Rule, Message: d.Message, Hint: d.Hint})
				}
			}
			if len(errs) > 0 {
				return nil, output.NewValidationError("SCHEMA_LINT_FAILED", fmt.Sprintf("Schema lint found %d error(s).", len(errs)), errs, "Fix the lint violations and re-run `wg-skills schema lint`.")
			}
			return &registry.Result{Data: map[string]any{"valid": true, "file": ctx.String("file"), "warningCount": len(warns)}, Warnings: warns}, nil
		},
	})

	// 20. schema fetch (bounded BFS schema slicer!)
	r.Register(&registry.CommandSpec{
		Path:       "schema fetch",
		Summary:    "Fetch a bounded BFS slice of a supergraph around specific types without overflowing LLM context",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Description: "Subgraphs directory"},
			{Name: "schema", Type: "string", Description: "Single schema SDL path"},
			{Name: "type", Type: "stringSlice", Required: true, Description: "Root type(s) to slice around (repeatable)"},
			{Name: "depth", Type: "int", Default: 2, Description: "BFS traversal depth (default 2)"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills schema fetch --dir ./subgraphs --type Order --depth 2 --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			sdl, comp, err := loadSchemaOrCompose(ctx)
			if err != nil {
				return nil, err
			}
			slice, diags := gql.SliceSchema(sdl, comp, ctx.StringSlice("type"), ctx.Int("depth", 2))
			if len(diags) > 0 {
				return nil, output.NewValidationError("SCHEMA_SLICE_FAILED", "Failed to slice schema.", diags, "Verify schema syntax.")
			}
			return &registry.Result{Data: slice}, nil
		},
	})

	// 21. graph search
	r.Register(&registry.CommandSpec{
		Path:       "graph search",
		Summary:    "Search types, fields, and subgraph ownership with bounded pagination",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Description: "Subgraphs directory"},
			{Name: "schema", Type: "string", Description: "Single schema SDL path"},
			{Name: "query", Type: "string", Default: "", Description: "Case-insensitive substring search across types/fields"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills graph search --dir ./subgraphs --query order --limit 20 --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			_, comp, err := loadSchemaOrCompose(ctx)
			if err != nil {
				return nil, err
			}
			offset := 0
			if cur := strings.TrimSpace(ctx.Cursor); cur != "" {
				n, convErr := strconv.Atoi(cur)
				if convErr != nil || n < 0 {
					return nil, output.NewUsageError("INVALID_CURSOR", fmt.Sprintf("Invalid --cursor %q; expected a non-negative integer offset.", cur), "Pass the nextCursor value returned from the previous page.")
				}
				offset = n
			}
			matches, total := gql.SearchGraphPaged(*comp, ctx.String("query"), offset, ctx.Limit)
			cnt := len(matches)
			more := offset+cnt < total
			var nextCursor *string
			if more {
				s := strconv.Itoa(offset + cnt)
				nextCursor = &s
			}
			return &registry.Result{
				Data: map[string]any{"query": ctx.String("query"), "items": matches},
				Meta: &output.Meta{Count: &cnt, Total: &total, HasMore: &more, NextCursor: nextCursor},
			}, nil
		},
	})

	// 22. graph owners
	r.Register(&registry.CommandSpec{
		Path:       "graph owners",
		Summary:    "Inspect owning subgraphs, @key, @requires, and @override metadata for a type or Type.field",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Required: true, Description: "Subgraphs directory"},
			{Name: "coordinate", Type: "string", Default: "", Description: "Optional Type or Type.field filter"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills graph owners --dir ./subgraphs --coordinate User.email --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			sgs, err := loadSubgraphs(ctx)
			if err != nil {
				return nil, err
			}
			comp := gql.ComposeSubgraphs(sgs, gql.ComposeOptions{})
			var fatalDiags []output.Diagnostic
			for _, d := range comp.Diagnostics {
				if d.Rule == "FED_NOT_A_SCHEMA_DOCUMENT" || d.Rule == "graphql-syntax-error" || d.Rule == "no-subgraphs" {
					fatalDiags = append(fatalDiags, d)
				}
			}
			if len(fatalDiags) > 0 || (!comp.Composed && len(comp.Ownership) == 0) {
				if len(fatalDiags) == 0 {
					fatalDiags = comp.Diagnostics
				}
				return nil, output.NewValidationError("SCHEMA_PARSE_ERROR", "Failed to parse subgraph schemas for ownership inspection.", fatalDiags, "Pass valid GraphQL schema SDL files only (no executable operation files).")
			}
			coord := strings.TrimSpace(ctx.String("coordinate"))
			var items []gql.FieldOwnership
			for _, fo := range comp.Ownership {
				full := fo.TypeName + "." + fo.FieldName
				if coord == "" || fo.TypeName == coord || full == coord {
					items = append(items, fo)
				}
			}
			total := len(items)
			if ctx.Limit > 0 && len(items) > ctx.Limit {
				items = items[:ctx.Limit]
			}
			cnt := len(items)
			more := cnt < total
			return &registry.Result{
				Data: map[string]any{"coordinate": coord, "entities": comp.Entities, "items": items},
				Meta: &output.Meta{Count: &cnt, Total: &total, HasMore: &more},
			}, nil
		},
	})

	// 23. plan
	r.Register(&registry.CommandSpec{
		Path:       "plan",
		Summary:    "Generate a deterministic federated query plan (fetches, entity hops, complexity)",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Required: true, Description: "Subgraphs directory"},
			{Name: "operation", Type: "string", Required: true, Description: "Path to GraphQL operation file"},
			{Name: "override", Type: "stringSlice", Description: "Optional subgraph override (name=path)"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills plan --dir ./subgraphs --operation ./query.graphql --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			sgs, err := loadSubgraphs(ctx)
			if err != nil {
				return nil, err
			}
			comp := gql.ComposeSubgraphs(sgs, gql.ComposeOptions{})
			if !comp.Composed {
				return nil, output.NewValidationError("COMPOSITION_FAILED", "Cannot build query plan: composition failed.", comp.Diagnostics, "Fix composition errors first.")
			}
			opRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("operation"))
			if err != nil {
				return nil, err
			}
			qp, diags := gql.BuildQueryPlan(comp, string(opRaw))
			if len(diags) > 0 {
				return nil, output.NewValidationError("PLAN_FAILED", "Failed to build query plan.", diags, "Check operation syntax.")
			}
			return &registry.Result{Data: qp}, nil
		},
	})

	// 24. plan diff
	r.Register(&registry.CommandSpec{
		Path:       "plan diff",
		Summary:    "Compare query plans, fetch counts, and hops before and after a subgraph schema override",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Required: true, Description: "Base subgraphs directory"},
			{Name: "override", Type: "stringSlice", Required: true, Description: "Candidate subgraph override(s) (name=path)"},
			{Name: "operation", Type: "string", Description: "Single operation file"},
			{Name: "ops-dir", Type: "string", Description: "Directory of .graphql operations"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills plan diff --dir ./subgraphs --override orders=./orders-v2.graphql --operation ./q.graphql --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			baseDir, err := resolveOptionalDir(ctx.Cwd, ctx.String("dir"))
			if err != nil {
				return nil, err
			}
			baseSGs, err := gql.LoadSubgraphsFromDir(baseDir, nil, nil)
			if err != nil {
				return nil, output.NewUsageError("SUBGRAPHS_LOAD_FAILED", err.Error(), "Check --dir path.")
			}
			candSGs, err := loadSubgraphs(ctx)
			if err != nil {
				return nil, err
			}
			baseComp := gql.ComposeSubgraphs(baseSGs, gql.ComposeOptions{})
			candComp := gql.ComposeSubgraphs(candSGs, gql.ComposeOptions{})
			if !baseComp.Composed {
				return nil, output.NewValidationError("COMPOSITION_FAILED", "Base graph failed composition.", baseComp.Diagnostics, "Fix base subgraphs.")
			}
			if !candComp.Composed {
				return nil, output.NewValidationError("COMPOSITION_FAILED", "Candidate graph failed composition.", candComp.Diagnostics, "Fix candidate override.")
			}
			ops, err := loadOperationsMap(ctx)
			if err != nil {
				return nil, err
			}
			items, diags := gql.DiffQueryPlans(baseComp, candComp, ops)
			if len(diags) > 0 {
				return nil, output.NewValidationError("PLAN_DIFF_FAILED", "Failed to diff query plans.", diags, "Fix operation syntax.")
			}
			return &registry.Result{Data: map[string]any{"items": items, "count": len(items)}}, nil
		},
	})

	// 25. query validate
	r.Register(&registry.CommandSpec{
		Path:       "query validate",
		Summary:    "Validate a GraphQL operation and optional variables JSON against a schema via graphql-go-tools/v2",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "schema", Type: "string", Description: "Schema SDL file path"},
			{Name: "dir", Type: "string", Description: "Subgraphs directory (composes automatically)"},
			{Name: "operation", Type: "string", Required: true, Description: "Operation .graphql file path"},
			{Name: "variables", Type: "string", Description: "Optional JSON variables file path"},
			{Name: "apollo-compat", Type: "bool", Default: false, Description: "Enable Apollo validation compatibility flags"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills query validate --schema ./supergraph.graphql --operation ./get-order.graphql --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			sdl, _, err := loadSchemaOrCompose(ctx)
			if err != nil {
				return nil, err
			}
			opRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("operation"))
			if err != nil {
				return nil, err
			}
			varJSON := ""
			if vp := ctx.String("variables"); vp != "" {
				vRaw, err := readWorkspaceFile(ctx.Cwd, vp)
				if err != nil {
					return nil, err
				}
				varJSON = string(vRaw)
			}
			vr := gql.ValidateOperation(sdl, string(opRaw), varJSON, ctx.Bool("apollo-compat"))
			if !vr.Valid {
				return nil, output.NewValidationError(
					"OPERATION_VALIDATION_FAILED",
					fmt.Sprintf("Operation failed validation with %d error(s).", len(vr.Diagnostics)),
					vr.Diagnostics,
					"Fix invalid fields, arguments, or variable scalar types (e.g. DateTime vs String) and re-run.",
					"wg-skills", "explain", "OPERATION_VALIDATION_FAILED",
				)
			}
			return &registry.Result{Data: vr}, nil
		},
	})

	// 26. operations validate
	r.Register(&registry.CommandSpec{
		Path:       "operations validate",
		Summary:    "Batch-validate a directory of client operations against a target schema",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "schema", Type: "string", Description: "Target schema SDL path"},
			{Name: "dir", Type: "string", Description: "Subgraphs directory"},
			{Name: "ops-dir", Type: "string", Required: true, Description: "Directory of client .graphql files"},
			{Name: "apollo-compat", Type: "bool", Default: false, Description: "Enable Apollo validation compatibility flags"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills operations validate --dir ./subgraphs --ops-dir ./operations --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			sdl, _, err := loadSchemaOrCompose(ctx)
			if err != nil {
				return nil, err
			}
			ops, err := loadOperationsMap(ctx)
			if err != nil {
				return nil, err
			}
			var allDiags []output.Diagnostic
			passed := 0
			failed := 0
			for name, body := range ops {
				vr := gql.ValidateOperation(sdl, body, "", ctx.Bool("apollo-compat"))
				if vr.Valid {
					passed++
				} else {
					failed++
					for _, d := range vr.Diagnostics {
						d.File = name
						allDiags = append(allDiags, d)
					}
				}
			}
			if failed > 0 {
				return nil, output.NewValidationError("OPERATION_VALIDATION_FAILED", fmt.Sprintf("%d of %d operations failed validation.", failed, passed+failed), allDiags, "Fix the failing client operations before rollout.")
			}
			return &registry.Result{Data: map[string]any{"valid": true, "passed": passed, "failed": 0}}, nil
		},
	})

	// 27. operations hash
	r.Register(&registry.CommandSpec{
		Path:       "operations hash",
		Summary:    "Compute deterministic SHA-256 persisted operation hashes",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "operation", Type: "string", Description: "Single operation file"},
			{Name: "ops-dir", Type: "string", Description: "Directory of operation files"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills operations hash --ops-dir ./operations --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			ops, err := loadOperationsMap(ctx)
			if err != nil {
				return nil, err
			}
			entries := make([]gql.PersistedManifestEntry, 0, len(ops))
			var parseDiags []output.Diagnostic
			for name, body := range ops {
				canonical, perr := gql.CanonicalOperationBody(body)
				if perr != nil {
					parseDiags = append(parseDiags, output.Diagnostic{
						File:     name,
						Severity: "error",
						Rule:     "GRAPHQL_PARSE_ERROR",
						Message:  perr.Error(),
					})
					continue
				}
				h, _ := gql.HashOperation(canonical)
				entries = append(entries, gql.PersistedManifestEntry{ID: h, Name: name, Body: canonical})
			}
			if len(parseDiags) > 0 {
				return nil, output.NewValidationError("OPERATION_PARSE_ERROR", fmt.Sprintf("%d operation(s) failed to parse.", len(parseDiags)), parseDiags, "Fix GraphQL syntax errors before hashing persisted operations.")
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
			return &registry.Result{Data: map[string]any{"operations": entries, "count": len(entries)}}, nil
		},
	})

	// 28. operations manifest
	r.Register(&registry.CommandSpec{
		Path:       "operations manifest",
		Summary:    "Parse and convert an Apollo persisted query manifest preserving custom operation IDs",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "file", Type: "string", Required: true, Description: "Path to Apollo persisted-query-manifest.json"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage},
		Example:   "wg-skills operations manifest --file ./persisted-query-manifest.json --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			raw, err := readWorkspaceFile(ctx.Cwd, ctx.String("file"))
			if err != nil {
				return nil, err
			}
			entries, err := gql.ConvertApolloManifest(raw)
			if err != nil {
				return nil, output.NewUsageError("INVALID_MANIFEST", err.Error(), "Provide a valid Apollo persisted query JSON manifest.")
			}
			return &registry.Result{Data: map[string]any{"operations": entries, "count": len(entries)}}, nil
		},
	})

	// 29. query bisect
	r.Register(&registry.CommandSpec{
		Path:       "query bisect",
		Summary:    "Automatically delta-debug a large failing GraphQL query down to the minimal failing selection set",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "operation", Type: "string", Required: true, Description: "Path to failing GraphQL operation"},
			{Name: "schema", Type: "string", Description: "Schema SDL (minimizes query while preserving validation failure)"},
			{Name: "fail-on-substring", Type: "string", Description: "Minimize while this substring remains in the printed query"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills query bisect --operation ./huge.graphql --schema ./schema.graphql --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			opRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("operation"))
			if err != nil {
				return nil, err
			}
			var pred func(string) bool
			if sub := ctx.String("fail-on-substring"); sub != "" {
				pred = func(cand string) bool { return strings.Contains(cand, sub) }
			} else if sp := ctx.String("schema"); sp != "" {
				sRaw, err := readWorkspaceFile(ctx.Cwd, sp)
				if err != nil {
					return nil, err
				}
				schemaSDL := string(sRaw)
				pred = func(cand string) bool { return !gql.ValidateOperation(schemaSDL, cand, "", false).Valid }
			} else {
				return nil, output.NewUsageError("MISSING_REQUIRED_FLAG", "Provide either --schema <path> or --fail-on-substring <text> as the bisection predicate.", "Pass --schema to minimize a validation failure, or --fail-on-substring to target a specific field.")
			}
			res, diags := gql.BisectOperation(string(opRaw), pred)
			if len(diags) > 0 {
				return nil, output.NewValidationError("BISECT_FAILED", "Failed to parse operation for bisection.", diags, "Check GraphQL syntax.")
			}
			return &registry.Result{Data: res}, nil
		},
	})

	// 30. router config validate
	r.Register(&registry.CommandSpec{
		Path:       "router config validate",
		Summary:    "Validate a Cosmo Router config.yaml against upstream config.schema.json plus security, secret, and version rules",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "file", Type: "string", Required: true, Description: "Path to Cosmo Router config.yaml"},
			{Name: "router-version", Type: "string", Default: "0.382.0", Description: "Target Cosmo Router version"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills router config validate --file ./config.yaml --router-version 0.382.0 --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			p, err := security.SafePath(ctx.Cwd, ctx.String("file"), false)
			if err != nil {
				return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", err.Error(), "Read files inside --cwd.")
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return nil, output.NewConflictError("FILE_NOT_FOUND", err.Error(), "Check --file path.")
			}
			rep := cosmo.ValidateRouterConfig(raw, p, ctx.String("router-version"))
			if !rep.Valid {
				return nil, output.NewValidationError("ROUTER_CONFIG_INVALID", fmt.Sprintf("Router config failed validation with %d error(s).", len(rep.Diagnostics)), rep.Diagnostics, "Fix the reported router config errors and re-run.")
			}
			var warns []output.Warning
			for _, w := range rep.Warnings {
				warns = append(warns, output.Warning{Code: w.Rule, Message: w.Message, Hint: w.Hint})
			}
			return &registry.Result{Data: rep, Warnings: warns}, nil
		},
	})

	// 31. router config render
	r.Register(&registry.CommandSpec{
		Path:       "router config render",
		Summary:    "Render effective Cosmo Router config by deep-merging base and overlay YAML files",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "base", Type: "string", Required: true, Description: "Base config.yaml"},
			{Name: "overlay", Type: "string", Description: "Optional environment overlay YAML"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage},
		Example:   "wg-skills router config render --base ./base.yaml --overlay ./prod.yaml --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			bRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("base"))
			if err != nil {
				return nil, err
			}
			var oRaw []byte
			if op := ctx.String("overlay"); op != "" {
				oRaw, err = readWorkspaceFile(ctx.Cwd, op)
				if err != nil {
					return nil, err
				}
			}
			merged, err := cosmo.RenderEffectiveConfig(bRaw, oRaw)
			if err != nil {
				return nil, output.NewUsageError("YAML_PARSE_ERROR", err.Error(), "Fix YAML syntax.")
			}
			return &registry.Result{Data: merged}, nil
		},
	})

	// 32. router config diff
	r.Register(&registry.CommandSpec{
		Path:       "router config diff",
		Summary:    "Diff two Cosmo Router YAML configs to detect environment drift",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "left", Type: "string", Required: true, Description: "Left config.yaml"},
			{Name: "right", Type: "string", Required: true, Description: "Right config.yaml"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage},
		Example:   "wg-skills router config diff --left ./staging.yaml --right ./prod.yaml --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			lRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("left"))
			if err != nil {
				return nil, err
			}
			rRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("right"))
			if err != nil {
				return nil, err
			}
			lm, err := cosmo.RenderEffectiveConfig(lRaw, nil)
			if err != nil {
				return nil, output.NewUsageError("YAML_PARSE_ERROR", err.Error(), "Fix left YAML.")
			}
			rm, err := cosmo.RenderEffectiveConfig(rRaw, nil)
			if err != nil {
				return nil, output.NewUsageError("YAML_PARSE_ERROR", err.Error(), "Fix right YAML.")
			}
			diffs := cosmo.DiffConfigs(lm, rm)
			return &registry.Result{Data: map[string]any{"equal": len(diffs) == 0, "diffs": diffs}}, nil
		},
	})

	// 33. diff responses
	r.Register(&registry.CommandSpec{
		Path:       "diff responses",
		Summary:    "Compare two GraphQL JSON responses (e.g. Apollo vs Cosmo Router) for data and error-shape parity",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "left", Type: "string", Required: true, Description: "Path to baseline JSON response"},
			{Name: "right", Type: "string", Required: true, Description: "Path to candidate JSON response"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills diff responses --left ./apollo-resp.json --right ./cosmo-resp.json --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			lRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("left"))
			if err != nil {
				return nil, err
			}
			rRaw, err := readWorkspaceFile(ctx.Cwd, ctx.String("right"))
			if err != nil {
				return nil, err
			}
			var lm, rm map[string]any
			if err := json.Unmarshal(lRaw, &lm); err != nil {
				return nil, output.NewUsageError("INVALID_JSON", err.Error(), "Ensure --left is valid JSON.")
			}
			if err := json.Unmarshal(rRaw, &rm); err != nil {
				return nil, output.NewUsageError("INVALID_JSON", err.Error(), "Ensure --right is valid JSON.")
			}
			diffs := cosmo.DiffConfigs(lm, rm)
			if len(diffs) > 0 {
				var diags []output.Diagnostic
				for _, d := range diffs {
					diags = append(diags, output.Diagnostic{
						Coordinate: d.Path,
						Severity:   "error",
						Rule:       "RESPONSE_DIFF_" + strings.ToUpper(d.Kind),
						Message:    fmt.Sprintf("Response differs at %q (%s): left=%v right=%v", d.Path, d.Kind, d.Left, d.Right),
					})
				}
				return nil, output.NewValidationError("RESPONSE_PARITY_FAILED", fmt.Sprintf("Found %d response parity difference(s).", len(diffs)), diags, "Inspect apollo_router_compatibility_flags or query plans to resolve parity gaps.")
			}
			return &registry.Result{Data: map[string]any{"equal": true, "diffs": []any{}}}, nil
		},
	})

	// 34. migrate scan
	r.Register(&registry.CommandSpec{
		Path:       "migrate scan",
		Summary:    "Scan a workspace for Apollo Router configs, Rover CI, Rhai scripts, coprocessors, @cost/@composeDirective, and PQ manifests",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Default: ".", Description: "Workspace directory to scan"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage},
		Example:   "wg-skills migrate scan --dir . --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			dir, err := resolveOptionalDir(ctx.Cwd, ctx.String("dir"))
			if err != nil {
				return nil, err
			}
			rep, err := cosmo.ScanApolloMigration(dir)
			if err != nil {
				return nil, err
			}
			return &registry.Result{Data: rep}, nil
		},
	})

	// 35. connect check
	r.Register(&registry.CommandSpec{
		Path:       "connect check",
		Summary:    "Validate a Cosmo Connect gRPC subgraph SDL, routing URL scheme (dns:///), and feature compatibility",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "schema", Type: "string", Required: true, Description: "Path to Connect subgraph SDL"},
			{Name: "routing-url", Type: "string", Default: "", Description: "Subgraph routing URL (e.g. dns:///svc:50051)"},
			{Name: "mode", Type: "string", Default: "standalone-grpc", Description: "Mode: standalone-grpc or sidecar-plugin"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills connect check --schema ./service.graphql --routing-url dns:///payments:50051 --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			raw, err := readWorkspaceFile(ctx.Cwd, ctx.String("schema"))
			if err != nil {
				return nil, err
			}
			res := cosmo.CheckConnectSubgraph(string(raw), ctx.String("schema"), ctx.String("routing-url"), ctx.String("mode"))
			if !res.Valid {
				return nil, output.NewValidationError("CONNECT_VALIDATION_FAILED", fmt.Sprintf("Cosmo Connect check failed with %d error(s).", len(res.Diagnostics)), res.Diagnostics, "Fix routing URL scheme (dns:///) or unsupported gRPC features.")
			}
			return &registry.Result{Data: res}, nil
		},
	})

	// 36. connect openapi-to-sdl
	r.Register(&registry.CommandSpec{
		Path:        "connect openapi-to-sdl",
		Summary:     "Convert an OpenAPI 3.x YAML/JSON spec into a Federation v2 GraphQL SDL skeleton",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		Flags: []registry.FlagSpec{
			{Name: "file", Type: "string", Required: true, Description: "Path to OpenAPI YAML/JSON spec"},
			{Name: "out-sdl", Type: "string", Description: "Optional file path to write generated SDL"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage},
		Example:   "wg-skills connect openapi-to-sdl --file ./openapi.yaml --dry-run --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			raw, err := readWorkspaceFile(ctx.Cwd, ctx.String("file"))
			if err != nil {
				return nil, err
			}
			sdl, err := cosmo.OpenAPIToSDL(raw)
			if err != nil {
				return nil, output.NewUsageError("OPENAPI_PARSE_ERROR", err.Error(), "Provide a valid OpenAPI YAML or JSON file.")
			}
			written := ""
			if op := ctx.String("out-sdl"); op != "" {
				p, serr := security.SafePath(ctx.Cwd, op, false)
				if serr != nil {
					return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", serr.Error(), "Write inside workspace.")
				}
				written = op
				if !ctx.DryRun {
					if err := os.WriteFile(p, []byte(sdl), 0o644); err != nil {
						return nil, err
					}
				}
			}
			dr := ctx.DryRun
			return &registry.Result{Data: map[string]any{"sdl": sdl, "writtenTo": written, "dryRun": ctx.DryRun}, Meta: &output.Meta{DryRun: &dr}}, nil
		},
	})

	// 37. connect sdl-to-proto
	r.Register(&registry.CommandSpec{
		Path:        "connect sdl-to-proto",
		Summary:     "Generate deterministic Protobuf v3 and proto.lock from a GraphQL SDL via graphql-go-tools/v2",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		Flags: []registry.FlagSpec{
			{Name: "schema", Type: "string", Required: true, Description: "Path to GraphQL SDL"},
			{Name: "service", Type: "string", Default: "SubgraphService", Description: "Protobuf service name"},
			{Name: "go-package", Type: "string", Default: "service/v1", Description: "Protobuf go_package option"},
			{Name: "out-dir", Type: "string", Description: "Optional directory to write service.proto and proto.lock"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills connect sdl-to-proto --schema ./orders.graphql --service OrdersService --out-dir ./proto --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			raw, err := readWorkspaceFile(ctx.Cwd, ctx.String("schema"))
			if err != nil {
				return nil, err
			}
			var priorLock []byte
			if od := ctx.String("out-dir"); od != "" {
				if dir, serr := security.SafePath(ctx.Cwd, od, false); serr == nil {
					if lb, rerr := os.ReadFile(filepath.Join(dir, "proto.lock")); rerr == nil {
						priorLock = lb
					}
				}
			}
			res, diags := cosmo.GenerateProtoFromSDLWithLock(string(raw), ctx.String("service"), ctx.String("go-package"), priorLock)
			if len(diags) > 0 {
				return nil, output.NewValidationError("SCHEMA_PARSE_ERROR", "Invalid SDL.", diags, "Fix GraphQL syntax.")
			}
			if od := ctx.String("out-dir"); od != "" && !ctx.DryRun {
				dir, serr := security.SafePath(ctx.Cwd, od, false)
				if serr != nil {
					return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", serr.Error(), "Write inside workspace.")
				}
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return nil, err
				}
				protoPath, serr := security.SafePath(ctx.Cwd, filepath.Join(dir, "service.proto"), false)
				if serr != nil {
					return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", serr.Error(), "Write inside workspace.")
				}
				lockPath, serr := security.SafePath(ctx.Cwd, filepath.Join(dir, "proto.lock"), false)
				if serr != nil {
					return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", serr.Error(), "Write inside workspace.")
				}
				if err := os.WriteFile(protoPath, []byte(res.Proto), 0o644); err != nil {
					return nil, err
				}
				if err := os.WriteFile(lockPath, []byte(res.ProtoLock), 0o644); err != nil {
					return nil, err
				}
			}
			dr := ctx.DryRun
			return &registry.Result{Data: res, Meta: &output.Meta{DryRun: &dr}}, nil
		},
	})

	// 38. mcp validate
	r.Register(&registry.CommandSpec{
		Path:       "mcp validate",
		Summary:    "Validate Router MCP Gateway operation files (schema validity, <=64-char names, <=50 tool cap, duplicates, mutation policy)",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "ops-dir", Type: "string", Required: true, Description: "Directory of MCP operation .graphql files"},
			{Name: "schema", Type: "string", Description: "Optional schema SDL path"},
			{Name: "dir", Type: "string", Description: "Optional subgraphs directory"},
			{Name: "allow-mutations", Type: "bool", Default: false, Description: "Allow GraphQL mutations to be exposed as MCP tools"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills mcp validate --dir ./subgraphs --ops-dir ./mcp-ops --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			sdl := ""
			if ctx.String("schema") != "" || ctx.String("dir") != "" {
				var err error
				sdl, _, err = loadSchemaOrCompose(ctx)
				if err != nil {
					return nil, err
				}
			}
			opsDir, err := resolveOptionalDir(ctx.Cwd, ctx.String("ops-dir"))
			if err != nil {
				return nil, err
			}
			rep, err := cosmo.ValidateMCPOperations(sdl, opsDir, ctx.Bool("allow-mutations"))
			if err != nil {
				return nil, output.NewConflictError("DIR_NOT_FOUND", err.Error(), "Check --ops-dir path.")
			}
			if !rep.Valid {
				return nil, output.NewValidationError("MCP_VALIDATION_FAILED", fmt.Sprintf("MCP operation catalog failed with %d error(s).", len(rep.Diagnostics)), rep.Diagnostics, "Fix invalid/long/duplicate operation names or remove blocked mutations.")
			}
			var warns []output.Warning
			for _, w := range rep.Warnings {
				warns = append(warns, output.Warning{Code: w.Rule, Message: w.Message, Hint: w.Hint})
			}
			return &registry.Result{Data: rep, Warnings: warns}, nil
		},
	})

	// 39. edfs validate
	r.Register(&registry.CommandSpec{
		Path:       "edfs validate",
		Summary:    "Validate Cosmo Streams (@edfs__*) directives against router event providers and subscription nullability",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "schema", Type: "string", Required: true, Description: "Path to EDFS subgraph SDL"},
			{Name: "router-config", Type: "string", Description: "Optional router config.yaml to cross-check events.providers"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills edfs validate --schema ./events.graphql --router-config ./config.yaml --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			raw, err := readWorkspaceFile(ctx.Cwd, ctx.String("schema"))
			if err != nil {
				return nil, err
			}
			var rcRaw []byte
			if rc := ctx.String("router-config"); rc != "" {
				rcRaw, err = readWorkspaceFile(ctx.Cwd, rc)
				if err != nil {
					return nil, err
				}
			}
			rep := cosmo.ValidateEDFS(string(raw), ctx.String("schema"), rcRaw)
			if !rep.Valid {
				return nil, output.NewValidationError("EDFS_VALIDATION_FAILED", fmt.Sprintf("EDFS validation failed with %d error(s).", len(rep.Diagnostics)), rep.Diagnostics, "Ensure every referenced providerId exists in router events.providers.")
			}
			var warns []output.Warning
			for _, w := range rep.Warnings {
				warns = append(warns, output.Warning{Code: w.Rule, Message: w.Message, Hint: w.Hint})
			}
			return &registry.Result{Data: rep, Warnings: warns}, nil
		},
	})

	// 40. feature-flag plan
	r.Register(&registry.CommandSpec{
		Path:       "feature-flag plan",
		Summary:    "Validate feature-flag composition and ordered rollout steps (enforcing mandatory initial base publish)",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "dir", Type: "string", Required: true, Description: "Base subgraphs directory"},
			{Name: "override", Type: "stringSlice", Required: true, Description: "Feature subgraph override(s) (name=path)"},
			{Name: "flag", Type: "string", Required: true, Description: "Feature flag name"},
			{Name: "base-published", Type: "bool", Default: true, Description: "Whether the base subgraph has already been published at least once"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Validation},
		Example:   "wg-skills feature-flag plan --dir ./subgraphs --override orders=./orders-beta.graphql --flag orders-v2 --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			if err := security.ValidateResourceID("flag", ctx.String("flag")); err != nil {
				return nil, output.NewUsageError("INVALID_FLAG_NAME", err.Error(), "Use alphanumeric/hyphen feature-flag names.")
			}
			sgs, err := loadSubgraphs(ctx)
			if err != nil {
				return nil, err
			}
			comp := gql.ComposeSubgraphs(sgs, gql.ComposeOptions{})
			if !comp.Composed {
				return nil, output.NewValidationError("COMPOSITION_FAILED", "Feature-flag variant failed composition.", comp.Diagnostics, "Fix composition errors before creating the feature flag.")
			}
			var steps []string
			if !ctx.Bool("base-published") {
				steps = append(steps, "1. Publish the base subgraph first (required before attaching a feature subgraph).")
			}
			steps = append(steps,
				fmt.Sprintf("2. Create/publish feature subgraph variant for flag %q.", ctx.String("flag")),
				fmt.Sprintf("3. Attach feature subgraph to flag %q and verify composition status.", ctx.String("flag")),
				fmt.Sprintf("4. Route canary traffic with header `X-Feature-Flag: %s` and compare error/latency metrics.", ctx.String("flag")),
				fmt.Sprintf("5. Disable flag %q immediately on regression, or promote and prune stale flags.", ctx.String("flag")),
			)
			return &registry.Result{Data: map[string]any{
				"flag":          ctx.String("flag"),
				"composed":      true,
				"basePublished": ctx.Bool("base-published"),
				"steps":         steps,
			}}, nil
		},
	})

	// 41. ci init
	r.Register(&registry.CommandSpec{
		Path:        "ci init",
		Summary:     "Generate a pinned GitHub Actions or GitLab CI schema check-and-publish pipeline",
		SideEffect:  registry.SideEffectMutating,
		SupportsDry: true,
		Flags: []registry.FlagSpec{
			{Name: "provider", Type: "string", Default: "github", Description: "CI provider: github or gitlab"},
			{Name: "graph", Type: "string", Default: "my-graph", Description: "Federated graph name"},
			{Name: "namespace", Type: "string", Default: "production", Description: "Cosmo namespace"},
			{Name: "subgraph", Type: "string", Default: "my-subgraph", Description: "Subgraph name"},
			{Name: "schema-path", Type: "string", Default: "", Description: "Subgraph SDL path (defaults to ./subgraphs/<subgraph>.graphql)"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage, exitcodes.Conflict},
		Example:   "wg-skills ci init --provider github --graph shop --subgraph orders --namespace production --dry-run --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			relPath, content, err := cosmo.RenderCITemplate(ctx.String("provider"), ctx.String("graph"), ctx.String("namespace"), Version, ctx.String("subgraph"), ctx.String("schema-path"))
			if err != nil {
				return nil, output.NewUsageError("UNSUPPORTED_PROVIDER", err.Error(), "Pass --provider github or --provider gitlab.")
			}
			if !ctx.DryRun {
				p, serr := security.SafePath(ctx.Cwd, relPath, false)
				if serr != nil {
					return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", serr.Error(), "Invalid target path.")
				}
				if _, statErr := os.Stat(p); statErr == nil && !ctx.Yes {
					return nil, output.NewConflictError("FILE_ALREADY_EXISTS", fmt.Sprintf("CI workflow %q already exists; pass --yes to overwrite or --dry-run to preview.", relPath), "Re-run with --yes to overwrite the existing CI workflow.")
				}
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					return nil, err
				}
				if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
					return nil, err
				}
			}
			dr := ctx.DryRun
			return &registry.Result{Data: map[string]any{"path": relPath, "content": content, "dryRun": ctx.DryRun}, Meta: &output.Meta{DryRun: &dr}}, nil
		},
	})

	// 42. bundle create
	r.Register(&registry.CommandSpec{
		Path:       "bundle create",
		Summary:    "Assemble a structurally secret-redacted diagnostic bundle for support escalation",
		SideEffect: registry.SideEffectReadOnly,
		Flags: []registry.FlagSpec{
			{Name: "include", Type: "stringSlice", Description: "Workspace files to include (repeatable; secrets, URL credentials, PEM keys, and emails redacted)"},
			{Name: "redact", Type: "bool", Default: true, Description: "Always redact secrets and emails"},
		},
		ExitCodes: []int{exitcodes.OK, exitcodes.Usage},
		Example:   "wg-skills bundle create --include ./config.yaml --out ./support-bundle.json --json",
		Handler: func(ctx *registry.Context) (*registry.Result, error) {
			bundle, skipped, fallbacks := cosmo.CreateRedactedBundle(ctx.Cwd, ctx.StringSlice("include"), Version, ctx.Caller)
			var warns []output.Warning
			for _, sk := range skipped {
				warns = append(warns, output.Warning{
					Code:    "BUNDLE_FILE_SKIPPED",
					Message: "Skipped --include file: " + sk,
					Hint:    "Verify the path exists inside the workspace directory.",
				})
			}
			for _, fb := range fallbacks {
				warns = append(warns, output.Warning{
					Code:    "BUNDLE_UNPARSEABLE_FALLBACK",
					Message: "Included file failed JSON/YAML parse and was redacted via regex fallback: " + fb,
					Hint:    "Manually inspect this file in the bundle before sharing externally.",
				})
			}
			return &registry.Result{Data: bundle, Warnings: warns}, nil
		},
	})

	return r
}

func loadSubgraphs(ctx *registry.Context) ([]gql.SubgraphInput, error) {
	dir, err := resolveOptionalDir(ctx.Cwd, ctx.String("dir"))
	if err != nil {
		return nil, err
	}
	explicit, err := resolveSubgraphSpecs(ctx.Cwd, ctx.StringSlice("subgraph"))
	if err != nil {
		return nil, err
	}
	overrides, err := resolveSubgraphSpecs(ctx.Cwd, ctx.StringSlice("override"))
	if err != nil {
		return nil, err
	}
	sgs, err := gql.LoadSubgraphsFromDir(dir, explicit, overrides)
	if err != nil {
		return nil, output.NewUsageError("SUBGRAPHS_LOAD_FAILED", err.Error(), "Verify --dir / --subgraph / --override file paths.")
	}
	return sgs, nil
}

func loadSchemaOrCompose(ctx *registry.Context) (string, *gql.ComposeResult, error) {
	if sp := ctx.String("schema"); sp != "" {
		raw, err := readWorkspaceFile(ctx.Cwd, sp)
		if err != nil {
			return "", nil, err
		}
		if _, pDiags := gql.ParseDocument(string(raw), sp); len(pDiags) > 0 {
			return "", nil, output.NewValidationError("SCHEMA_PARSE_ERROR", "Schema file failed to parse.", pDiags, "Fix GraphQL SDL syntax errors first.")
		}
		comp := gql.ComposeSubgraphs([]gql.SubgraphInput{{Name: "schema", Path: sp, SDL: string(raw)}}, gql.ComposeOptions{})
		return string(raw), &comp, nil
	}
	if ctx.String("dir") != "" || len(ctx.StringSlice("subgraph")) > 0 {
		sgs, err := loadSubgraphs(ctx)
		if err != nil {
			return "", nil, err
		}
		comp := gql.ComposeSubgraphs(sgs, gql.ComposeOptions{})
		if !comp.Composed {
			return "", nil, output.NewValidationError("COMPOSITION_FAILED", "Subgraphs failed composition.", comp.Diagnostics, "Fix composition errors first.")
		}
		return comp.ClientSDL, &comp, nil
	}
	return "", nil, output.NewUsageError("MISSING_REQUIRED_FLAG", "Provide --schema <file> or --dir <subgraphs-dir>.", "Pass either a composed schema file or a subgraphs directory.")
}

func loadOperationsMap(ctx *registry.Context) (map[string]string, error) {
	ops := make(map[string]string)
	if op := ctx.String("operation"); op != "" {
		raw, err := readWorkspaceFile(ctx.Cwd, op)
		if err != nil {
			return nil, err
		}
		ops[filepath.Base(op)] = string(raw)
	}
	if od := ctx.String("ops-dir"); od != "" {
		dir, derr := resolveOptionalDir(ctx.Cwd, od)
		if derr != nil {
			return nil, derr
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, output.NewConflictError("DIR_NOT_FOUND", err.Error(), "Check --ops-dir path.")
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".graphql" && ext != ".gql" {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, err
			}
			ops[e.Name()] = string(raw)
		}
	}
	if len(ops) == 0 {
		return nil, output.NewUsageError("MISSING_REQUIRED_FLAG", "Provide --operation <file> or --ops-dir <dir>.", "Pass at least one GraphQL operation file.")
	}
	return ops, nil
}

func readWorkspaceFile(cwd, rel string) ([]byte, error) {
	p, err := security.SafePath(cwd, rel, false)
	if err != nil {
		return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", err.Error(), "Read files inside --cwd (or pass --cwd pointing to the parent directory).")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, output.NewConflictError("FILE_NOT_FOUND", fmt.Sprintf("Could not read %q: %v", rel, err), "Check that the file exists.")
	}
	return raw, nil
}

func resolveOptionalDir(cwd, dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	p, err := security.SafePath(cwd, dir, false)
	if err != nil {
		return "", output.NewUsageError("PATH_OUTSIDE_WORKSPACE", err.Error(), "Pass a directory inside --cwd (or set --cwd to the parent directory).")
	}
	return p, nil
}

func resolveSubgraphSpecs(cwd string, specs []string) ([]string, error) {
	out := make([]string, 0, len(specs))
	for _, s := range specs {
		if idx := strings.IndexByte(s, '='); idx > 0 {
			name := s[:idx]
			p := s[idx+1:]
			abs, err := security.SafePath(cwd, p, false)
			if err != nil {
				return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", err.Error(), "Pass subgraph files inside --cwd (or set --cwd to the parent directory).")
			}
			out = append(out, name+"="+abs)
		} else {
			abs, err := security.SafePath(cwd, s, false)
			if err != nil {
				return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", err.Error(), "Pass subgraph files inside --cwd (or set --cwd to the parent directory).")
			}
			out = append(out, abs)
		}
	}
	return out, nil
}

func resolveAgentTargets(agent string) []string {
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "agents":
		return []string{".agents/skills"}
	case "claude":
		return []string{".claude/skills"}
	default:
		return []string{".agents/skills", ".claude/skills"}
	}
}

func checkDirWritable(dir string) bool {
	if dir == "" {
		return false
	}
	f, err := os.CreateTemp(dir, ".wg-skills-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func countInstalledSkills(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(dir, e.Name(), "SKILL.md")); err == nil {
				n++
			}
		}
	}
	return n
}
