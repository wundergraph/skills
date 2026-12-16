package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"github.com/wundergraph/skills/cli/internal/exitcodes"
	"github.com/wundergraph/skills/cli/internal/security"
)

const SchemaVersion = 1

type Format string

const (
	FormatJSON   Format = "json"
	FormatNDJSON Format = "ndjson"
	FormatText   Format = "text"
)

// CallerInfo describes who invoked the CLI for UX adaptation and telemetry.
type CallerInfo struct {
	CallerType  string `json:"callerType"`  // "human" | "agent" | "ci"
	Agent       string `json:"agent"`       // normalized slug or ""
	Interactive bool   `json:"interactive"` // stdout & stdin TTY
	CI          bool   `json:"ci"`
	NoColor     bool   `json:"noColor"`
}

// DetectCaller implements the layered agent/CI/TTY detection cascade.
func DetectCaller() CallerInfo {
	stdoutTTY := isTTY(os.Stdout)
	stdinTTY := isTTY(os.Stdin)
	interactive := stdoutTTY && stdinTTY
	ci := envTruthy("CI") || os.Getenv("GITHUB_ACTIONS") != "" || os.Getenv("GITLAB_CI") != "" || os.Getenv("BUILDKITE") != ""
	noColor := !stdoutTTY || os.Getenv("NO_COLOR") != "" || strings.EqualFold(os.Getenv("TERM"), "dumb") || ci

	agent := detectAgent(stdoutTTY)
	callerType := "human"
	if agent != "" {
		callerType = "agent"
	} else if ci {
		callerType = "ci"
	} else if !stdoutTTY && !stdinTTY {
		callerType = "agent"
		agent = "unknown-agent"
	}

	return CallerInfo{
		CallerType:  callerType,
		Agent:       agent,
		Interactive: interactive && agent == "" && !ci,
		CI:          ci,
		NoColor:     noColor,
	}
}

func detectAgent(stdoutTTY bool) string {
	// Priority 1: Explicit cross-vendor AI_AGENT (take prefix before first "_")
	if v := strings.TrimSpace(os.Getenv("AI_AGENT")); v != "" {
		if idx := strings.IndexByte(v, '_'); idx > 0 {
			v = v[:idx]
		}
		return sanitizeSlug(v)
	}
	if v := strings.TrimSpace(os.Getenv("WG_AGENT")); v != "" {
		return sanitizeSlug(v)
	}
	// Priority 2: Strict allowlist on generic AGENT
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("AGENT"))); v != "" {
		switch v {
		case "amp", "goose", "crush", "claude-code", "codex", "cursor", "antigravity", "opencode", "copilot":
			return v
		case "1", "true":
			return "unknown-agent"
		}
	}
	// Priority 3: Vendor-specific markers (never CURSOR_TRACE_ID, set for humans too)
	switch {
	case os.Getenv("CLAUDECODE") != "" || os.Getenv("CLAUDE_CODE_ENTRYPOINT") != "" || os.Getenv("CLAUDE_CODE_SESSION_ID") != "":
		return "claude-code"
	case os.Getenv("CODEX_SANDBOX") != "" || os.Getenv("CODEX_CI") != "" || os.Getenv("CODEX_THREAD_ID") != "":
		return "codex"
	case os.Getenv("ANTIGRAVITY_AGENT") != "" || os.Getenv("AGY_SESSION") != "":
		return "antigravity"
	case os.Getenv("GEMINI_CLI") != "":
		return "gemini-cli"
	case os.Getenv("CURSOR_AGENT") != "" || os.Getenv("CURSOR_EXTENSION_HOST_ROLE") == "agent-exec":
		return "cursor"
	case os.Getenv("OPENCODE") != "" || os.Getenv("OPENCODE_CLIENT") != "":
		return "opencode"
	case os.Getenv("COPILOT_CLI") != "" || os.Getenv("COPILOT_MODEL") != "":
		return "copilot"
	case os.Getenv("CLINE_ACTIVE") != "":
		return "cline"
	case os.Getenv("ROO_ACTIVE") != "":
		return "roo"
	case strings.EqualFold(os.Getenv("TERM_PROGRAM"), "kiro") && !stdoutTTY:
		return "kiro"
	}
	return ""
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for i := 0; i < len(s) && i < 40; i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteByte(c)
		} else if c == '_' || c == ' ' {
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "unknown-agent"
	}
	return b.String()
}

func isTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	st, err := f.Stat()
	if err != nil {
		return false
	}
	return (st.Mode() & os.ModeCharDevice) != 0
}

func envTruthy(k string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(k)))
	return v == "1" || v == "true" || v == "yes"
}

type Diagnostic struct {
	File       string `json:"file,omitempty"`
	Line       int    `json:"line,omitempty"`
	Column     int    `json:"column,omitempty"`
	Subgraph   string `json:"subgraph,omitempty"`
	Coordinate string `json:"coordinate,omitempty"`
	Severity   string `json:"severity,omitempty"` // "error" | "warning" | "info"
	Rule       string `json:"rule"`
	Message    string `json:"message"`
	Hint       string `json:"hint,omitempty"`
}

type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

type Meta struct {
	Count      *int    `json:"count,omitempty"`
	Total      *int    `json:"total,omitempty"`
	HasMore    *bool   `json:"hasMore,omitempty"`
	NextCursor *string `json:"nextCursor,omitempty"`
	DryRun     *bool   `json:"dryRun,omitempty"`
	WrittenTo  string  `json:"writtenTo,omitempty"`
	Bytes      int     `json:"bytes,omitempty"`
}

type SuccessEnvelope struct {
	OK            bool      `json:"ok"`
	SchemaVersion int       `json:"schemaVersion"`
	Data          any       `json:"data"`
	Meta          *Meta     `json:"meta,omitempty"`
	Warnings      []Warning `json:"warnings,omitempty"`
}

type ErrorBody struct {
	Code             string       `json:"code"`
	Message          string       `json:"message"`
	Retryable        bool         `json:"retryable"`
	RetryAfterMs     int          `json:"retryAfterMs,omitempty"`
	DidYouMean       []string     `json:"didYouMean,omitempty"`
	Diagnostics      []Diagnostic `json:"diagnostics,omitempty"`
	Hint             string       `json:"hint,omitempty"`
	SuggestedCommand []string     `json:"suggestedCommand,omitempty"`
	Docs             string       `json:"docs,omitempty"`
}

type ErrorEnvelope struct {
	OK            bool      `json:"ok"`
	SchemaVersion int       `json:"schemaVersion"`
	Error         ErrorBody `json:"error"`
}

// CLIError is a structured, agent-actionable error bound to a semantic exit code.
type CLIError struct {
	ExitCode         int
	Code             string
	Message          string
	Retryable        bool
	RetryAfterMs     int
	DidYouMean       []string
	Diagnostics      []Diagnostic
	Hint             string
	SuggestedCommand []string
}

func (e *CLIError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func NewUsageError(code, msg, hint string, suggested ...string) *CLIError {
	return &CLIError{
		ExitCode:         exitcodes.Usage,
		Code:             code,
		Message:          security.RedactSecrets(msg),
		Retryable:        false,
		Hint:             security.RedactSecrets(hint),
		SuggestedCommand: suggested,
	}
}

func NewValidationError(code, msg string, diags []Diagnostic, hint string, suggested ...string) *CLIError {
	return &CLIError{
		ExitCode:         exitcodes.Validation,
		Code:             code,
		Message:          security.RedactSecrets(msg),
		Retryable:        false,
		Diagnostics:      diags,
		Hint:             security.RedactSecrets(hint),
		SuggestedCommand: suggested,
	}
}

func NewConflictError(code, msg, hint string, suggested ...string) *CLIError {
	return &CLIError{
		ExitCode:         exitcodes.Conflict,
		Code:             code,
		Message:          security.RedactSecrets(msg),
		Retryable:        false,
		Hint:             security.RedactSecrets(hint),
		SuggestedCommand: suggested,
	}
}

func NewAuthError(code, msg, hint string, suggested ...string) *CLIError {
	return &CLIError{
		ExitCode:         exitcodes.Auth,
		Code:             code,
		Message:          security.RedactSecrets(msg),
		Retryable:        false,
		Hint:             security.RedactSecrets(hint),
		SuggestedCommand: suggested,
	}
}

func NewNetworkError(code, msg, hint string, suggested ...string) *CLIError {
	return &CLIError{
		ExitCode:         exitcodes.Transient,
		Code:             code,
		Message:          security.RedactSecrets(msg),
		Retryable:        true,
		Hint:             security.RedactSecrets(hint),
		SuggestedCommand: suggested,
	}
}

type Responder struct {
	Stdout io.Writer
	Stderr io.Writer
	Format Format
	Fields []string
	Out    string
	Quiet  bool
}

// WriteSuccess serializes data according to Format, supporting --fields projection
// and --out artifact spill receipts.
func (r *Responder) WriteSuccess(data any, meta *Meta, warnings []Warning) error {
	if len(r.Fields) > 0 {
		data = ProjectFields(data, r.Fields)
	}

	if r.Out != "" {
		raw, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(r.Out, append(raw, '\n'), 0o644); err != nil {
			return err
		}
		receipt := map[string]any{
			"writtenTo": r.Out,
			"bytes":     len(raw) + 1,
		}
		if meta == nil {
			meta = &Meta{}
		}
		meta.WrittenTo = r.Out
		meta.Bytes = len(raw) + 1
		data = receipt
	}

	switch r.Format {
	case FormatNDJSON:
		return r.writeNDJSON(data, meta, warnings)
	case FormatText:
		if r.Quiet {
			return nil
		}
		return r.writeTextSuccess(data, meta, warnings)
	default:
		env := SuccessEnvelope{
			OK:            true,
			SchemaVersion: SchemaVersion,
			Data:          data,
			Meta:          meta,
			Warnings:      warnings,
		}
		enc := json.NewEncoder(r.Stdout)
		enc.SetEscapeHTML(false)
		return enc.Encode(env)
	}
}

func (r *Responder) writeNDJSON(data any, meta *Meta, warnings []Warning) error {
	enc := json.NewEncoder(r.Stdout)
	enc.SetEscapeHTML(false)

	rv := reflect.ValueOf(data)
	if rv.IsValid() && rv.Kind() == reflect.Slice {
		for i := 0; i < rv.Len(); i++ {
			if err := enc.Encode(map[string]any{
				"type":          "item",
				"schemaVersion": SchemaVersion,
				"data":          rv.Index(i).Interface(),
			}); err != nil {
				return err
			}
		}
	} else {
		if err := enc.Encode(map[string]any{
			"type":          "data",
			"schemaVersion": SchemaVersion,
			"data":          data,
		}); err != nil {
			return err
		}
	}
	for _, w := range warnings {
		_ = enc.Encode(map[string]any{
			"type":          "warning",
			"schemaVersion": SchemaVersion,
			"warning":       w,
		})
	}
	return enc.Encode(map[string]any{
		"type":          "done",
		"schemaVersion": SchemaVersion,
		"meta":          meta,
	})
}

func (r *Responder) writeTextSuccess(data any, meta *Meta, warnings []Warning) error {
	if s, ok := data.(string); ok {
		_, err := fmt.Fprintln(r.Stdout, s)
		return err
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(r.Stdout, string(raw)); err != nil {
		return err
	}
	for _, w := range warnings {
		fmt.Fprintf(r.Stderr, "warning [%s]: %s\n", w.Code, w.Message)
	}
	if meta != nil && meta.HasMore != nil && *meta.HasMore && meta.NextCursor != nil {
		fmt.Fprintf(r.Stderr, "more results available: pass --cursor %s\n", *meta.NextCursor)
	}
	return nil
}

// WriteError emits strictly 0 bytes to stdout and writes structured JSON to stderr
// when Format is json/ndjson, or clean concise diagnostics in text mode.
func (r *Responder) WriteError(err error) int {
	ce, ok := err.(*CLIError)
	if !ok {
		ce = &CLIError{
			ExitCode:  exitcodes.Internal,
			Code:      "INTERNAL_ERROR",
			Message:   security.RedactSecrets(err.Error()),
			Retryable: false,
			Hint:      "Run `wg-skills doctor --json` to inspect environment state.",
		}
	}
	if ce.ExitCode == 0 {
		ce.ExitCode = exitcodes.Internal
	}
	docs := ""
	if ce.Code != "" {
		docs = "wg-skills explain " + ce.Code
	}
	safeSuggested := make([]string, len(ce.SuggestedCommand))
	for i, arg := range ce.SuggestedCommand {
		safeSuggested[i] = security.RedactSecrets(arg)
	}

	safeDiags := make([]Diagnostic, len(ce.Diagnostics))
	for i, d := range ce.Diagnostics {
		d.Message = security.RedactSecrets(d.Message)
		d.Hint = security.RedactSecrets(d.Hint)
		safeDiags[i] = d
	}

	if r.Format == FormatText {
		fmt.Fprintf(r.Stderr, "error [%s]: %s\n", ce.Code, security.RedactSecrets(ce.Message))
		for _, d := range safeDiags {
			loc := d.File
			if d.Line > 0 {
				loc = fmt.Sprintf("%s:%d", loc, d.Line)
			}
			if d.Coordinate != "" {
				loc = d.Coordinate
			}
			if loc != "" {
				fmt.Fprintf(r.Stderr, "  - [%s] %s: %s\n", d.Rule, loc, d.Message)
			} else {
				fmt.Fprintf(r.Stderr, "  - [%s] %s\n", d.Rule, d.Message)
			}
		}
		if ce.Hint != "" {
			fmt.Fprintf(r.Stderr, "hint: %s\n", security.RedactSecrets(ce.Hint))
		}
		if len(safeSuggested) > 0 {
			fmt.Fprintf(r.Stderr, "next: %s\n", strings.Join(safeSuggested, " "))
		}
		return ce.ExitCode
	}

	env := ErrorEnvelope{
		OK:            false,
		SchemaVersion: SchemaVersion,
		Error: ErrorBody{
			Code:             ce.Code,
			Message:          security.RedactSecrets(ce.Message),
			Retryable:        ce.Retryable,
			RetryAfterMs:     ce.RetryAfterMs,
			DidYouMean:       ce.DidYouMean,
			Diagnostics:      safeDiags,
			Hint:             security.RedactSecrets(ce.Hint),
			SuggestedCommand: safeSuggested,
			Docs:             docs,
		},
	}
	enc := json.NewEncoder(r.Stderr)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(env)
	return ce.ExitCode
}

// ProjectFields filters maps or slices of maps (round-tripped via JSON) to requested keys.
func ProjectFields(data any, fields []string) any {
	if len(fields) == 0 {
		return data
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return data
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return data
	}
	allow := make(map[string]bool, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			allow[f] = true
		}
	}
	return filterValue(generic, allow)
}

func filterValue(v any, allow map[string]bool) any {
	switch x := v.(type) {
	case map[string]any:
		// If map wraps an "items" slice and none of the allow keys match top-level, filter items.
		if items, ok := x["items"].([]any); ok {
			topMatch := false
			for k := range x {
				if allow[k] {
					topMatch = true
					break
				}
			}
			if !topMatch {
				out := make(map[string]any, len(x))
				for k, val := range x {
					if k == "items" {
						out[k] = filterValue(items, allow)
					} else {
						out[k] = val
					}
				}
				return out
			}
		}
		out := make(map[string]any)
		for k, val := range x {
			if allow[k] {
				out[k] = val
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = filterValue(elem, allow)
		}
		return out
	default:
		return v
	}
}
