package registry

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/wundergraph/skills/cli/internal/exitcodes"
	"github.com/wundergraph/skills/cli/internal/output"
	"github.com/wundergraph/skills/cli/internal/security"
)

type SideEffect string

const (
	SideEffectReadOnly    SideEffect = "read-only"
	SideEffectMutating    SideEffect = "mutating"
	SideEffectDestructive SideEffect = "destructive"
)

type FlagSpec struct {
	Name        string `json:"name"`
	Type        string `json:"type"` // "string" | "bool" | "int" | "stringSlice"
	Default     any    `json:"default,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description"`
}

type CommandSpec struct {
	Path         string         `json:"path"` // space-separated e.g. "router compose"
	Summary      string         `json:"summary"`
	SideEffect   SideEffect     `json:"sideEffect"`
	SupportsDry  bool           `json:"supportsDryRun"`
	Flags        []FlagSpec     `json:"flags"`
	ExitCodes    []int          `json:"exitCodes"`
	Example      string         `json:"example"`
	OutputSchema map[string]any `json:"outputSchema,omitempty"`
	Handler      HandlerFunc    `json:"-"`
}

type Context struct {
	Cwd            string
	ConfigPath     string
	DryRun         bool
	Yes            bool
	NonInteractive bool
	Limit          int
	Cursor         string
	Fields         []string
	Format         output.Format
	Out            string
	Quiet          bool
	NoColor        bool
	Caller         output.CallerInfo
	Flags          map[string]any
	Args           []string
	InputJSON      map[string]any
	Registry       *Registry
}

func (c *Context) String(name string) string {
	if v, ok := c.Flags[name]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	if c.InputJSON != nil {
		if s, ok := c.InputJSON[name].(string); ok {
			return s
		}
	}
	return ""
}

func (c *Context) Bool(name string) bool {
	if v, ok := c.Flags[name]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	if c.InputJSON != nil {
		if b, ok := c.InputJSON[name].(bool); ok {
			return b
		}
	}
	return false
}

func (c *Context) Int(name string, def int) int {
	if v, ok := c.Flags[name]; ok {
		if n, ok := v.(int); ok {
			return n
		}
	}
	if c.InputJSON != nil {
		if f, ok := c.InputJSON[name].(float64); ok {
			return int(f)
		}
	}
	return def
}

func (c *Context) StringSlice(name string) []string {
	if v, ok := c.Flags[name]; ok {
		if s, ok := v.([]string); ok {
			return s
		}
	}
	if c.InputJSON != nil {
		if raw, ok := c.InputJSON[name].([]any); ok {
			out := make([]string, 0, len(raw))
			for _, elem := range raw {
				if s, ok := elem.(string); ok {
					out = append(out, s)
				}
			}
			return out
		}
	}
	return nil
}

type Result struct {
	Data     any
	Meta     *output.Meta
	Warnings []output.Warning
}

type HandlerFunc func(ctx *Context) (*Result, error)

// GlobalFlags are accepted by every command in the registry.
var GlobalFlags = []FlagSpec{
	{Name: "json", Type: "bool", Default: false, Description: "Emit structured JSON on stdout (and JSON errors on stderr)"},
	{Name: "format", Type: "string", Default: "", Description: "Output format: json, ndjson, or text"},
	{Name: "fields", Type: "string", Default: "", Description: "Comma-separated field projection mask"},
	{Name: "limit", Type: "int", Default: 50, Description: "Maximum number of items/diagnostics to return"},
	{Name: "cursor", Type: "string", Default: "", Description: "Pagination cursor from a previous response"},
	{Name: "dry-run", Type: "bool", Default: false, Description: "Preview changes without modifying files or remote state"},
	{Name: "yes", Type: "bool", Default: false, Description: "Acknowledge confirmation non-interactively"},
	{Name: "non-interactive", Type: "bool", Default: false, Description: "Never prompt on stdin or open browsers/pagers"},
	{Name: "cwd", Type: "string", Default: ".", Description: "Workspace root directory"},
	{Name: "config", Type: "string", Default: "", Description: "Explicit configuration file path"},
	{Name: "input", Type: "string", Default: "", Description: "Structured JSON input file path or '-' for stdin"},
	{Name: "out", Type: "string", Default: "", Description: "Write large output payload to file and return a compact receipt"},
	{Name: "quiet", Type: "bool", Default: false, Description: "Suppress human text output"},
	{Name: "no-color", Type: "bool", Default: false, Description: "Disable ANSI color escape sequences"},
	{Name: "help", Type: "bool", Default: false, Description: "Show command help"},
}

type Registry struct {
	Version  string
	Commands map[string]*CommandSpec
	LastCwd  string
}

func New(version string) *Registry {
	return &Registry{
		Version:  version,
		Commands: make(map[string]*CommandSpec),
	}
}

func (r *Registry) Register(spec *CommandSpec) {
	if len(spec.ExitCodes) == 0 {
		spec.ExitCodes = []int{exitcodes.OK, exitcodes.Usage, exitcodes.Internal}
	}
	r.Commands[spec.Path] = spec
}

func (r *Registry) List() []*CommandSpec {
	out := make([]*CommandSpec, 0, len(r.Commands))
	for _, c := range r.Commands {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// Match finds the longest matching registered command path prefix in argv.
func (r *Registry) Match(argv []string) (*CommandSpec, []string) {
	var nonFlags []string
	for _, a := range argv {
		if strings.HasPrefix(a, "-") {
			break
		}
		nonFlags = append(nonFlags, a)
	}
	for n := len(nonFlags); n >= 1; n-- {
		cand := strings.Join(nonFlags[:n], " ")
		if cmd, ok := r.Commands[cand]; ok {
			return cmd, argv[n:]
		}
	}
	return nil, argv
}

// ParseAndRun resolves the command, enforces strict flag/input contracts,
// invokes the handler, and writes output via the central Responder.
func (r *Registry) ParseAndRun(argv []string, stdout, stderr io.Writer, stdin io.Reader) (string, int, string) {
	caller := output.DetectCaller()
	preFormat := detectPreFormat(argv, caller)

	if len(argv) == 0 || (len(argv) == 1 && (argv[0] == "-h" || argv[0] == "--help" || argv[0] == "help")) {
		if preFormat == output.FormatJSON {
			resp := &output.Responder{Stdout: stdout, Stderr: stderr, Format: output.FormatJSON}
			_ = resp.WriteSuccess(r.CatalogPayload(), nil, nil)
			return "help", exitcodes.OK, ""
		}
		fmt.Fprint(stdout, r.RenderRootHelp())
		return "help", exitcodes.OK, ""
	}
	if len(argv) == 1 && (argv[0] == "--version" || argv[0] == "-v") {
		argv = []string{"version"}
	}

	cmd, rest := r.Match(argv)
	if cmd == nil {
		resp := &output.Responder{Stdout: stdout, Stderr: stderr, Format: preFormat}
		tried := firstToken(argv)
		ce := output.NewUsageError(
			"UNKNOWN_COMMAND",
			fmt.Sprintf("Unknown command %q.", tried),
			"Run `wg-skills commands --json` or `wg-skills --help` to list valid commands.",
			"wg-skills", "commands", "--json",
		)
		ce.DidYouMean = r.suggestCommands(tried)
		return "<unknown>", resp.WriteError(ce), ce.Code
	}

	// Check for command-scoped --help or --describe before executing.
	for _, tok := range rest {
		if tok == "--help" || tok == "-h" {
			if preFormat == output.FormatJSON {
				resp := &output.Responder{Stdout: stdout, Stderr: stderr, Format: output.FormatJSON}
				_ = resp.WriteSuccess(cmd, nil, nil)
				return cmd.Path, exitcodes.OK, ""
			}
			fmt.Fprint(stdout, r.RenderCommandHelp(cmd))
			return cmd.Path, exitcodes.OK, ""
		}
		if tok == "--describe" {
			resp := &output.Responder{Stdout: stdout, Stderr: stderr, Format: output.FormatJSON}
			_ = resp.WriteSuccess(r.BuildCommandSchema(cmd), nil, nil)
			return cmd.Path, exitcodes.OK, ""
		}
	}

	ctx, err := r.parseFlags(cmd, rest, caller, stdin)
	resp := &output.Responder{Stdout: stdout, Stderr: stderr, Format: preFormat}
	if err != nil {
		code := ""
		if ce, ok := err.(*output.CLIError); ok {
			code = ce.Code
		}
		return cmd.Path, resp.WriteError(err), code
	}

	r.LastCwd = ctx.Cwd
	resp.Format = ctx.Format
	resp.Fields = ctx.Fields
	if !ctx.DryRun {
		resp.Out = ctx.Out
	}
	resp.Quiet = ctx.Quiet

	// Enforce --yes for destructive commands when non-interactive (unless --dry-run).
	if cmd.SideEffect == SideEffectDestructive && !ctx.DryRun && !ctx.Yes {
		ce := output.NewUsageError(
			"CONFIRMATION_REQUIRED",
			fmt.Sprintf("Command %q is destructive and requires explicit confirmation.", cmd.Path),
			"Re-run with --dry-run to preview first, or pass --yes once confirmed.",
			append([]string{"wg-skills"}, append(strings.Fields(cmd.Path), "--dry-run", "--json")...)...,
		)
		return cmd.Path, resp.WriteError(ce), ce.Code
	}

	res, err := cmd.Handler(ctx)
	if err != nil {
		code := ""
		if ce, ok := err.(*output.CLIError); ok {
			code = ce.Code
		}
		return cmd.Path, resp.WriteError(err), code
	}
	if res == nil {
		res = &Result{Data: map[string]any{}}
	}
	if err := resp.WriteSuccess(res.Data, res.Meta, res.Warnings); err != nil {
		return cmd.Path, resp.WriteError(err), "OUTPUT_WRITE_FAILED"
	}
	return cmd.Path, exitcodes.OK, ""
}

func (r *Registry) parseFlags(cmd *CommandSpec, args []string, caller output.CallerInfo, stdin io.Reader) (*Context, error) {
	specMap := make(map[string]FlagSpec)
	var allNames []string
	for _, f := range GlobalFlags {
		specMap[f.Name] = f
		allNames = append(allNames, f.Name)
	}
	for _, f := range cmd.Flags {
		specMap[f.Name] = f
		allNames = append(allNames, f.Name)
	}

	vals := make(map[string]any)
	explicit := make(map[string]bool)

	var positional []string
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if err := security.RejectControlChars("argument", tok); err != nil {
			return nil, output.NewUsageError("INVALID_INPUT", err.Error(), "Remove control characters from CLI arguments.")
		}
		if tok == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(tok, "--") {
			if strings.HasPrefix(tok, "-") && len(tok) > 1 {
				return nil, output.NewUsageError(
					"UNKNOWN_FLAG",
					fmt.Sprintf("Unknown short flag %q.", tok),
					fmt.Sprintf("Use full --flag names. Run `wg-skills %s --help`.", cmd.Path),
					append([]string{"wg-skills"}, append(strings.Fields(cmd.Path), "--help")...)...,
				)
			}
			positional = append(positional, tok)
			continue
		}

		name := strings.TrimPrefix(tok, "--")
		hasEq := false
		eqVal := ""
		if idx := strings.IndexByte(name, '='); idx >= 0 {
			eqVal = name[idx+1:]
			name = name[:idx]
			hasEq = true
		}
		fs, ok := specMap[name]
		if !ok {
			ce := output.NewUsageError(
				"UNKNOWN_FLAG",
				fmt.Sprintf("Unknown flag --%s for command %q.", name, cmd.Path),
				fmt.Sprintf("Run `wg-skills schema %s --json` to inspect valid flags.", cmd.Path),
				"wg-skills", "schema", cmd.Path, "--json",
			)
			ce.DidYouMean = suggestClosest(name, allNames, "--")
			return nil, ce
		}

		explicit[name] = true
		switch fs.Type {
		case "bool":
			if hasEq {
				b, err := strconv.ParseBool(eqVal)
				if err != nil {
					return nil, output.NewUsageError("INVALID_FLAG_VALUE", fmt.Sprintf("Flag --%s expects a boolean, got %q.", name, eqVal), "Use --"+name+" or --"+name+"=true|false.")
				}
				vals[name] = b
			} else {
				vals[name] = true
			}
		case "int":
			v := eqVal
			if !hasEq {
				if i+1 >= len(args) {
					return nil, output.NewUsageError("MISSING_FLAG_VALUE", fmt.Sprintf("Flag --%s requires an integer value.", name), fmt.Sprintf("Pass --%s <number>.", name))
				}
				i++
				v = args[i]
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, output.NewUsageError("INVALID_FLAG_VALUE", fmt.Sprintf("Flag --%s expects an integer, got %q.", name, v), fmt.Sprintf("Pass a valid integer to --%s.", name))
			}
			vals[name] = n
		case "stringSlice":
			v := eqVal
			if !hasEq {
				if i+1 >= len(args) {
					return nil, output.NewUsageError("MISSING_FLAG_VALUE", fmt.Sprintf("Flag --%s requires a value.", name), fmt.Sprintf("Pass --%s <value>.", name))
				}
				i++
				v = args[i]
			}
			cur, _ := vals[name].([]string)
			vals[name] = append(cur, v)
		default: // string
			v := eqVal
			if !hasEq {
				if i+1 >= len(args) {
					return nil, output.NewUsageError("MISSING_FLAG_VALUE", fmt.Sprintf("Flag --%s requires a value.", name), fmt.Sprintf("Pass --%s <value>.", name))
				}
				i++
				v = args[i]
			}
			vals[name] = v
		}
	}

	cwd := "."
	if s, ok := vals["cwd"].(string); ok && s != "" {
		cwd = s
	}
	absCwd, err := os.Getwd()
	if err == nil && cwd != "." {
		if resolved, rerr := security.SafePath(absCwd, cwd, true); rerr == nil {
			cwd = resolved
		}
	} else if err == nil {
		cwd = absCwd
	}

	// Optional structured --input <file|->
	var inputJSON map[string]any
	if inp, ok := vals["input"].(string); ok && inp != "" {
		var raw []byte
		if inp == "-" {
			raw, err = io.ReadAll(io.LimitReader(stdin, 5<<20))
		} else {
			p, perr := security.SafePath(cwd, inp, false)
			if perr != nil {
				return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", perr.Error(), "Pass a JSON input file inside --cwd (or use `--input -` for stdin).")
			}
			raw, err = os.ReadFile(p)
		}
		if err != nil {
			return nil, output.NewUsageError("INPUT_READ_FAILED", fmt.Sprintf("Failed to read --input %q: %v", inp, err), "Check file existence and permissions.")
		}
		if err := json.Unmarshal(raw, &inputJSON); err != nil {
			return nil, output.NewUsageError("INVALID_JSON_INPUT", fmt.Sprintf("Malformed JSON in --input: %v", err), "Provide a valid JSON object matching `wg-skills schema "+cmd.Path+" --json`.")
		}
		// Merge validated JSON input for any flag not explicitly overridden on CLI.
		for k, v := range inputJSON {
			fs, ok := specMap[k]
			if !ok {
				ce := output.NewUsageError(
					"UNKNOWN_FLAG",
					fmt.Sprintf("Unknown field %q in --input JSON for command %q.", k, cmd.Path),
					fmt.Sprintf("Run `wg-skills schema %s --json` to inspect valid input fields.", cmd.Path),
					"wg-skills", "schema", cmd.Path, "--json",
				)
				ce.DidYouMean = suggestClosest(k, allNames, "")
				return nil, ce
			}
			if explicit[k] {
				continue
			}
			switch fs.Type {
			case "bool":
				b, ok := v.(bool)
				if !ok {
					return nil, output.NewUsageError("INVALID_JSON_INPUT", fmt.Sprintf("Field %q in --input must be a boolean (got %T).", k, v), fmt.Sprintf("Pass JSON boolean true/false for %q (not a string).", k))
				}
				vals[k] = b
			case "int":
				fnum, ok := v.(float64)
				if !ok || fnum != float64(int(fnum)) {
					return nil, output.NewUsageError("INVALID_JSON_INPUT", fmt.Sprintf("Field %q in --input must be an integer (got %T).", k, v), fmt.Sprintf("Pass a JSON integer for %q.", k))
				}
				vals[k] = int(fnum)
			case "string":
				s, ok := v.(string)
				if !ok {
					return nil, output.NewUsageError("INVALID_JSON_INPUT", fmt.Sprintf("Field %q in --input must be a string (got %T).", k, v), fmt.Sprintf("Pass a JSON string for %q.", k))
				}
				vals[k] = s
			case "stringSlice":
				if arr, ok := v.([]any); ok {
					ss := make([]string, 0, len(arr))
					for _, item := range arr {
						s, ok := item.(string)
						if !ok {
							return nil, output.NewUsageError("INVALID_JSON_INPUT", fmt.Sprintf("Every element of %q in --input must be a string (got %T).", k, item), fmt.Sprintf("Pass string elements for %q.", k))
						}
						ss = append(ss, s)
					}
					vals[k] = ss
				} else if s, ok := v.(string); ok {
					vals[k] = []string{s}
				} else {
					return nil, output.NewUsageError("INVALID_JSON_INPUT", fmt.Sprintf("Field %q in --input must be an array of strings (got %T).", k, v), fmt.Sprintf("Pass a JSON array of strings for %q.", k))
				}
			default:
				vals[k] = v
			}
		}
	}

	// Apply flag defaults ONLY for flags not supplied via CLI or --input JSON.
	for _, f := range specMap {
		if _, set := vals[f.Name]; !set && f.Default != nil {
			vals[f.Name] = f.Default
		}
	}

	// Check required flags.
	for _, f := range cmd.Flags {
		if !f.Required {
			continue
		}
		present := false
		if v, ok := vals[f.Name]; ok && v != nil {
			switch x := v.(type) {
			case string:
				present = x != ""
			case []string:
				present = len(x) > 0
			default:
				present = true
			}
		}
		if !present && inputJSON != nil {
			if _, ok := inputJSON[f.Name]; ok {
				present = true
			}
		}
		if !present {
			return nil, output.NewUsageError(
				"MISSING_REQUIRED_FLAG",
				fmt.Sprintf("Missing required flag --%s for %q.", f.Name, cmd.Path),
				fmt.Sprintf("Pass --%s <%s>. Run `wg-skills %s --help` for examples.", f.Name, f.Type, cmd.Path),
				append([]string{"wg-skills"}, append(strings.Fields(cmd.Path), "--help")...)...,
			)
		}
	}

	format := detectFormatFromVals(vals, caller)
	var fields []string
	if fs, ok := vals["fields"].(string); ok && fs != "" {
		for _, p := range strings.Split(fs, ",") {
			if t := strings.TrimSpace(p); t != "" {
				fields = append(fields, t)
			}
		}
	}

	limit := 50
	if l, ok := vals["limit"].(int); ok && l > 0 {
		limit = l
	}

	outPath := ""
	if o, ok := vals["out"].(string); ok && o != "" {
		safeOut, serr := security.SafePath(cwd, o, false)
		if serr != nil {
			return nil, output.NewUsageError("PATH_OUTSIDE_WORKSPACE", serr.Error(), "Write --out inside the workspace directory.")
		}
		outPath = safeOut
	}

	ctx := &Context{
		Cwd:            cwd,
		ConfigPath:     strVal(vals["config"]),
		DryRun:         boolVal(vals["dry-run"]),
		Yes:            boolVal(vals["yes"]),
		NonInteractive: boolVal(vals["non-interactive"]) || !caller.Interactive || caller.CI || caller.CallerType == "agent",
		Limit:          limit,
		Cursor:         strVal(vals["cursor"]),
		Fields:         fields,
		Format:         format,
		Out:            outPath,
		Quiet:          boolVal(vals["quiet"]),
		NoColor:        boolVal(vals["no-color"]) || caller.NoColor,
		Caller:         caller,
		Flags:          vals,
		Args:           positional,
		InputJSON:      inputJSON,
		Registry:       r,
	}
	return ctx, nil
}

func detectPreFormat(argv []string, caller output.CallerInfo) output.Format {
	for i, a := range argv {
		if a == "--json" || a == "--json=true" {
			return output.FormatJSON
		}
		if a == "--format" && i+1 < len(argv) {
			return parseFormat(argv[i+1])
		}
		if strings.HasPrefix(a, "--format=") {
			return parseFormat(strings.TrimPrefix(a, "--format="))
		}
	}
	if strings.EqualFold(os.Getenv("WG_OUTPUT"), "json") || !caller.Interactive {
		return output.FormatJSON
	}
	return output.FormatText
}

func detectFormatFromVals(vals map[string]any, caller output.CallerInfo) output.Format {
	if s := strVal(vals["format"]); s != "" {
		return parseFormat(s)
	}
	if boolVal(vals["json"]) {
		return output.FormatJSON
	}
	if strings.EqualFold(os.Getenv("WG_OUTPUT"), "json") || !caller.Interactive {
		return output.FormatJSON
	}
	return output.FormatText
}

func parseFormat(s string) output.Format {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ndjson":
		return output.FormatNDJSON
	case "text":
		return output.FormatText
	default:
		return output.FormatJSON
	}
}

func (r *Registry) CatalogPayload() map[string]any {
	return map[string]any{
		"cli":           "wg-skills",
		"version":       r.Version,
		"schemaVersion": output.SchemaVersion,
		"globalFlags":   GlobalFlags,
		"exitCodes":     exitcodes.Describe(),
		"commands":      r.List(),
	}
}

func (r *Registry) BuildCommandSchema(cmd *CommandSpec) map[string]any {
	props := make(map[string]any)
	required := []string{}
	for _, f := range append(append([]FlagSpec{}, GlobalFlags...), cmd.Flags...) {
		t := "string"
		if f.Type == "bool" {
			t = "boolean"
		} else if f.Type == "int" {
			t = "integer"
		} else if f.Type == "stringSlice" {
			t = "array"
		}
		p := map[string]any{"type": t, "description": f.Description}
		if t == "array" {
			p["items"] = map[string]any{"type": "string"}
		}
		if f.Default != nil {
			p["default"] = f.Default
		}
		props[f.Name] = p
		if f.Required {
			required = append(required, f.Name)
		}
	}
	outSchema := cmd.OutputSchema
	if outSchema == nil {
		outSchema = map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ok":            map[string]any{"type": "boolean"},
				"schemaVersion": map[string]any{"type": "integer"},
				"data":          map[string]any{"type": "object"},
			},
			"required": []string{"ok", "schemaVersion", "data"},
		}
	}
	return map[string]any{
		"$schema":        "https://json-schema.org/draft/2020-12/schema",
		"command":        cmd.Path,
		"summary":        cmd.Summary,
		"sideEffect":     cmd.SideEffect,
		"supportsDryRun": cmd.SupportsDry,
		"exitCodes":      cmd.ExitCodes,
		"example":        cmd.Example,
		"inputSchema": map[string]any{
			"type":                 "object",
			"properties":           props,
			"required":             required,
			"additionalProperties": false,
		},
		"outputSchema": outSchema,
	}
}

func (r *Registry) RenderRootHelp() string {
	var b strings.Builder
	fmt.Fprintf(&b, "wg-skills v%s — Agent-first GraphQL & WunderGraph Cosmo CLI\n\n", r.Version)
	b.WriteString("Usage:\n  wg-skills <command> [flags]\n\nCommands:\n")
	for _, c := range r.List() {
		fmt.Fprintf(&b, "  %-30s %s\n", c.Path, c.Summary)
	}
	b.WriteString("\nIntrospection:\n")
	b.WriteString("  wg-skills commands --json      Machine-readable full command catalog\n")
	b.WriteString("  wg-skills schema <cmd> --json  JSON Schema for flags, input, and output\n")
	b.WriteString("  wg-skills explain <code>       Remediation guide for an error code\n")
	b.WriteString("\nExit Codes: 0=OK 1=INTERNAL 2=USAGE 3=VALIDATION 4=AUTH 5=CONFLICT 6=TRANSIENT\n")
	return b.String()
}

func (r *Registry) RenderCommandHelp(c *CommandSpec) string {
	var b strings.Builder
	fmt.Fprintf(&b, "wg-skills %s — %s\n", c.Path, c.Summary)
	fmt.Fprintf(&b, "Side Effect: %s | Dry-Run: %v | Exit Codes: %v\n\n", c.SideEffect, c.SupportsDry, c.ExitCodes)
	if len(c.Flags) > 0 {
		b.WriteString("Flags:\n")
		for _, f := range c.Flags {
			req := ""
			if f.Required {
				req = " (required)"
			}
			fmt.Fprintf(&b, "  --%-22s %-11s %s%s\n", f.Name, f.Type, f.Description, req)
		}
		b.WriteString("\n")
	}
	b.WriteString("Global Flags: --json, --format, --fields, --limit, --cursor, --dry-run, --yes, --non-interactive, --cwd, --out, --no-color\n")
	if c.Example != "" {
		fmt.Fprintf(&b, "\nExample:\n  %s\n", c.Example)
	}
	return b.String()
}

func (r *Registry) suggestCommands(input string) []string {
	var names []string
	for _, c := range r.List() {
		names = append(names, c.Path)
	}
	return suggestClosest(input, names, "")
}

func suggestClosest(target string, candidates []string, prefix string) []string {
	type pair struct {
		s string
		d int
	}
	var scored []pair
	for _, c := range candidates {
		d := levenshtein(target, c)
		if d <= 4 || strings.Contains(c, target) {
			scored = append(scored, pair{c, d})
		}
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].d != scored[j].d {
			return scored[i].d < scored[j].d
		}
		return scored[i].s < scored[j].s
	})
	var out []string
	for i := 0; i < len(scored) && i < 3; i++ {
		out = append(out, prefix+scored[i].s)
	}
	return out
}

func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			m := prev[j] + 1
			if curr[j-1]+1 < m {
				m = curr[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}

func boolVal(v any) bool {
	b, _ := v.(bool)
	return b
}

func firstToken(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	return argv[0]
}
