package telemetry

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wundergraph/skills/cli/internal/output"
)

// Event is strictly stateless and ID-less: no machine ID, no paths, no args,
// no SDL, no org/graph names, and no raw error strings.
type Event struct {
	Event          string `json:"event"`
	Cmd            string `json:"cmd"`
	Version        string `json:"v"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	CallerType     string `json:"caller_type"`
	Agent          string `json:"agent,omitempty"`
	Interactive    bool   `json:"interactive"`
	CI             bool   `json:"ci"`
	Skill          string `json:"skill,omitempty"`
	ExitCode       int    `json:"exit_code"`
	ErrorCode      string `json:"err,omitempty"`
	DurationBucket string `json:"dur_ms_bucket"`
	Timestamp      string `json:"ts"`
}

type Config struct {
	Enabled     bool   `json:"enabled"`
	NoticeShown string `json:"noticeShown,omitempty"`
}

var allowedSkills = map[string]bool{
	"graphql-schema-and-federation": true,
	"graphql-client-and-context":    true,
	"cosmo-quickstart":              true,
	"cosmo-migrate-from-apollo":     true,
	"cosmo-schema-ci":               true,
	"cosmo-connect":                 true,
	"cosmo-doctor":                  true,
	"cosmo-governance-and-hub":      true,
	"cosmo-mcp-and-agent-gateway":   true,
	"cosmo-router-security":         true,
	"cosmo-router-ops":              true,
	"cosmo-feature-flags":           true,
	"cosmo-streams":                 true,
}

func configPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			base = filepath.Join(h, ".config")
		}
	}
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "wundergraph", "skills-cli.json")
}

func spoolPath() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			base = filepath.Join(h, ".local", "state")
		}
	}
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "wundergraph", "telemetry-spool.ndjson")
}

func LoadConfig() Config {
	cfg := Config{Enabled: true}
	raw, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	return cfg
}

func SaveConfig(cfg Config) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(raw, '\n'), 0o600)
}

// OptOutReason returns a non-empty reason string when telemetry is disabled.
func OptOutReason() string {
	if isTruthy(os.Getenv("DO_NOT_TRACK")) {
		return "DO_NOT_TRACK"
	}
	if isTruthy(os.Getenv("DISABLE_TELEMETRY")) {
		return "DISABLE_TELEMETRY"
	}
	if isTruthy(os.Getenv("WG_TELEMETRY_DISABLED")) || os.Getenv("WG_TELEMETRY") == "0" {
		return "WG_TELEMETRY_DISABLED"
	}
	if isTruthy(os.Getenv("WG_OFFLINE")) || isTruthy(os.Getenv("CODEX_SANDBOX_NETWORK_DISABLED")) {
		return "OFFLINE_OR_SANDBOX"
	}
	if !LoadConfig().Enabled {
		return "LOCAL_CONFIG_DISABLED"
	}
	return ""
}

func DebugLogMode() bool {
	return strings.EqualFold(os.Getenv("WG_TELEMETRY"), "log") || isTruthy(os.Getenv("WG_TELEMETRY_DEBUG"))
}

// Record creates a stateless event, logs it to stderr in debug mode, or spools
// it locally (never initiating blocking network calls inside agent sandboxes).
func Record(stderr io.Writer, version, cmd string, caller output.CallerInfo, exitCode int, errCode string, dur time.Duration) {
	skill := strings.TrimSpace(os.Getenv("WG_SKILL"))
	if !allowedSkills[skill] {
		skill = ""
	}
	ev := Event{
		Event:          "cli_run",
		Cmd:            cmd,
		Version:        version,
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		CallerType:     caller.CallerType,
		Agent:          caller.Agent,
		Interactive:    caller.Interactive,
		CI:             caller.CI,
		Skill:          skill,
		ExitCode:       exitCode,
		ErrorCode:      errCode,
		DurationBucket: bucketDuration(dur),
		Timestamp:      time.Now().UTC().Format(time.RFC3339),
	}

	if DebugLogMode() {
		raw, _ := json.Marshal(ev)
		fmt.Fprintf(stderr, "telemetry(debug): %s\n", string(raw))
		return
	}
	if OptOutReason() != "" {
		return
	}
	// Spool locally when writable; silently ignore read-only filesystem errors.
	spoolEvent(ev)
}

func spoolEvent(ev Event) {
	p := spoolPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		// Fall back silently to TMPDIR on read-only $HOME.
		p = filepath.Join(os.TempDir(), "wg-skills-telemetry-spool.ndjson")
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(raw, '\n'))
}

// ReadSpool returns up to limit spooled telemetry events for transparent inspection.
func ReadSpool(limit int) []Event {
	var events []Event
	paths := []string{spoolPath(), filepath.Join(os.TempDir(), "wg-skills-telemetry-spool.ndjson")}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if line == "" {
				continue
			}
			var ev Event
			if json.Unmarshal([]byte(line), &ev) == nil {
				events = append(events, ev)
			}
		}
	}
	if limit > 0 && len(events) > limit {
		events = events[len(events)-limit:]
	}
	return events
}

func bucketDuration(d time.Duration) string {
	ms := d.Milliseconds()
	switch {
	case ms < 50:
		return "0-50"
	case ms < 250:
		return "50-250"
	case ms < 1000:
		return "250-1000"
	case ms < 5000:
		return "1000-5000"
	default:
		return "5000+"
	}
}

func isTruthy(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "1" || v == "true" || v == "yes"
}
