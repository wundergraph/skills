package telemetry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/wundergraph/skills/cli/internal/output"
)

const (
	// DefaultCosmoCloudURL is the only control-plane origin eligible for passive
	// org-ID resolution (self-hosted and air-gapped deployments are never contacted).
	DefaultCosmoCloudURL = "https://cosmo-cp.wundergraph.com"

	// DefaultPostHogHost is WunderGraph's EU PostHog ingest origin (matches wgc).
	DefaultPostHogHost = "https://eu.i.posthog.com"

	// DefaultPostHogPublicKey is WunderGraph's public write-only PostHog project
	// capture key (identical to the public key in wundergraph/cosmo CLI).
	DefaultPostHogPublicKey = "phc_CEnvoyw3KcTuC5E1seDPrgvAamgGRDLfzPi1e7RU1G1"

	maxSpooledEvents   = 200
	orgCacheTTL        = 24 * time.Hour
	flushCooldownOK    = 5 * time.Minute
	flushCooldownRetry = 15 * time.Minute
)

var reSafeOrgID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Event is strictly zero-PII: no user email, no hostname, no machine ID, no IP/GeoIP,
// no paths, no args, no SDL, and no raw error strings. When authenticated against
// Cosmo Cloud (or opted in via COSMO_ORG_ID), it attaches only the opaque
// cosmo_organization ID for org-level PostHog group analytics.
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
	OrgID          string `json:"cosmo_organization,omitempty"`
	ExitCode       int    `json:"exit_code"`
	ErrorCode      string `json:"err,omitempty"`
	DurationBucket string `json:"dur_ms_bucket"`
	Timestamp      string `json:"ts"`
}

type Config struct {
	Enabled            bool   `json:"enabled"`
	NoticeShown        string `json:"noticeShown,omitempty"`
	OrgID              string `json:"orgId,omitempty"`
	OrgIDFetchedAt     string `json:"orgIdFetchedAt,omitempty"`
	AuthFingerprint    string `json:"authFingerprint,omitempty"`
	LastFlushAttemptAt string `json:"lastFlushAttemptAt,omitempty"`
	LastFlushOKAt      string `json:"lastFlushOkAt,omitempty"`
	LastFlushFailed    bool   `json:"lastFlushFailed,omitempty"`
}

// PostHogBatchPayload is the exact JSON schema sent to PostHog /batch/.
type PostHogBatchPayload struct {
	APIKey string             `json:"api_key"`
	Batch  []PostHogBatchItem `json:"batch"`
}

type PostHogBatchItem struct {
	Event      string         `json:"event"`
	DistinctID string         `json:"distinct_id"`
	Timestamp  string         `json:"timestamp"`
	Properties map[string]any `json:"properties"`
}

type FlushReport struct {
	Flushed    int                  `json:"flushed"`
	Pending    int                  `json:"pending"`
	OrgID      string               `json:"orgId,omitempty"`
	OrgSource  string               `json:"orgSource"`
	Endpoint   string               `json:"endpoint"`
	DryRun     bool                 `json:"dryRun"`
	Skipped    bool                 `json:"skipped,omitempty"`
	SkipReason string               `json:"skipReason,omitempty"`
	HTTPStatus int                  `json:"httpStatus,omitempty"`
	Payload    *PostHogBatchPayload `json:"payload,omitempty"`
}

var allowedSkills = map[string]bool{
	"graphql-schema-and-federation":      true,
	"graphql-client-and-context":         true,
	"graphql-server-resolvers":           true,
	"graphql-performance-and-dataloader": true,
	"graphql-testing":                    true,
	"cosmo-quickstart":                   true,
	"cosmo-migrate-from-apollo":          true,
	"cosmo-schema-ci":                    true,
	"cosmo-connect":                      true,
	"cosmo-doctor":                       true,
	"cosmo-governance-and-hub":           true,
	"cosmo-mcp-and-agent-gateway":        true,
	"cosmo-router-security":              true,
	"cosmo-router-ops":                   true,
	"cosmo-feature-flags":                true,
	"cosmo-streams":                      true,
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

func effectiveSpoolPath() string {
	p := spoolPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err == nil {
		return p
	}
	return filepath.Join(os.TempDir(), "wg-skills-telemetry-spool.ndjson")
}

// ClearSpool removes all pending spooled telemetry events (used on disable and after successful flush).
func ClearSpool() {
	_ = os.Remove(effectiveSpoolPath())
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

// EffectiveEndpoint returns the PostHog /batch/ or custom proxy URL that Flush posts to.
func EffectiveEndpoint() string {
	if custom := strings.TrimSpace(os.Getenv("WG_TELEMETRY_ENDPOINT")); custom != "" {
		return custom
	}
	host := strings.TrimSpace(os.Getenv("WG_POSTHOG_HOST"))
	if host == "" {
		host = DefaultPostHogHost
	}
	return strings.TrimRight(host, "/") + "/batch/"
}

func effectivePostHogKey() string {
	if k := strings.TrimSpace(os.Getenv("WG_POSTHOG_API_KEY")); k != "" {
		return k
	}
	return DefaultPostHogPublicKey
}

// CachedOrgIdentity returns any immediately available org ID (from COSMO_ORG_ID or
// valid 24h local cache) WITHOUT performing network I/O.
func CachedOrgIdentity() (orgID string, source string) {
	if envOrg := strings.TrimSpace(os.Getenv("COSMO_ORG_ID")); envOrg != "" && reSafeOrgID.MatchString(envOrg) {
		return envOrg, "env"
	}
	cfg := LoadConfig()
	if cfg.OrgID == "" || !reSafeOrgID.MatchString(cfg.OrgID) {
		return "", "none"
	}
	fetched, err := time.Parse(time.RFC3339, cfg.OrgIDFetchedAt)
	if err != nil || time.Since(fetched) > orgCacheTTL {
		return "", "expired"
	}
	tok, slug, _ := detectCosmoCloudAuth()
	if tok == "" {
		return "", "none"
	}
	if cfg.AuthFingerprint != "" && cfg.AuthFingerprint != authFingerprint(tok, slug) {
		return "", "stale"
	}
	return cfg.OrgID, "cosmo-cloud-cache"
}

// Record creates a zero-PII event, logs it to stderr in debug mode, or spools it
// locally without ever blocking the CLI on network I/O. If telemetry is enabled and
// the flush cooldown has elapsed, it triggers a detached background flush subprocess.
func Record(stderr io.Writer, version, cmd string, caller output.CallerInfo, exitCode int, errCode string, dur time.Duration) {
	skill := strings.TrimSpace(os.Getenv("WG_SKILL"))
	if !allowedSkills[skill] {
		skill = ""
	}
	orgID, _ := CachedOrgIdentity()

	ev := Event{
		Event:          "skills_cli_run",
		Cmd:            cmd,
		Version:        version,
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		CallerType:     caller.CallerType,
		Agent:          caller.Agent,
		Interactive:    caller.Interactive,
		CI:             caller.CI,
		Skill:          skill,
		OrgID:          orgID,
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

	// Trigger detached background flush if cooldown elapsed (zero latency added to CLI).
	if !strings.HasPrefix(cmd, "telemetry ") && !isTruthy(os.Getenv("WG_TELEMETRY_NO_BG_FLUSH")) {
		maybeSpawnBackgroundFlush()
	}
}

func maybeSpawnBackgroundFlush() {
	cfg := LoadConfig()
	cooldown := flushCooldownOK
	if cfg.LastFlushFailed {
		cooldown = flushCooldownRetry
	}
	if cfg.LastFlushAttemptAt != "" {
		if last, err := time.Parse(time.RFC3339, cfg.LastFlushAttemptAt); err == nil && time.Since(last) < cooldown {
			return
		}
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	// Record attempt timestamp BEFORE spawning to prevent parallel agent calls from racing.
	cfg.LastFlushAttemptAt = time.Now().UTC().Format(time.RFC3339)
	if err := SaveConfig(cfg); err != nil {
		return
	}
	cmd := exec.Command(exe, "telemetry", "flush", "--background")
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Env = append(os.Environ(), "WG_TELEMETRY_NO_BG_FLUSH=1")
	_ = cmd.Start()
}

// Flush sends all locally spooled events to PostHog (or custom WG_TELEMETRY_ENDPOINT)
// with zero PII ($geoip_disable: true, org-only distinct_id & cosmo_organization group).
// When dryRun is true, returns the exact payload without making network calls or clearing spool.
func Flush(ctx context.Context, dryRun bool) FlushReport {
	endpoint := EffectiveEndpoint()
	events := ReadSpool(maxSpooledEvents)
	rep := FlushReport{
		Pending:  len(events),
		Endpoint: endpoint,
		DryRun:   dryRun,
	}

	if reason := OptOutReason(); reason != "" {
		rep.Skipped = true
		rep.SkipReason = reason
		rep.OrgSource = "disabled"
		return rep
	}

	orgID, orgSource := resolveOrgID(ctx, dryRun)
	rep.OrgID = orgID
	rep.OrgSource = orgSource

	if len(events) == 0 {
		rep.Skipped = true
		rep.SkipReason = "EMPTY_SPOOL"
		return rep
	}

	// Build exact PostHog batch payload with zero user PII and GeoIP disabled.
	batch := make([]PostHogBatchItem, 0, len(events))
	for _, ev := range events {
		effOrg := ev.OrgID
		if effOrg == "" {
			effOrg = orgID
		}
		distinctID := "anonymous"
		props := map[string]any{
			"$geoip_disable": true,
			"ip":             "",
			"cmd":            ev.Cmd,
			"cli_version":    ev.Version,
			"os":             ev.OS,
			"arch":           ev.Arch,
			"caller_type":    ev.CallerType,
			"interactive":    ev.Interactive,
			"ci":             ev.CI,
			"exit_code":      ev.ExitCode,
			"dur_ms_bucket":  ev.DurationBucket,
		}
		if ev.Agent != "" {
			props["agent"] = ev.Agent
		}
		if ev.Skill != "" {
			props["skill"] = ev.Skill
		}
		if ev.ErrorCode != "" {
			props["err"] = ev.ErrorCode
		}
		if effOrg != "" {
			distinctID = "org:" + effOrg
			props["cosmo_organization"] = effOrg
			props["$groups"] = map[string]string{
				"cosmo_organization": effOrg,
			}
		}
		batch = append(batch, PostHogBatchItem{
			Event:      ev.Event,
			DistinctID: distinctID,
			Timestamp:  ev.Timestamp,
			Properties: props,
		})
	}

	payload := &PostHogBatchPayload{
		APIKey: effectivePostHogKey(),
		Batch:  batch,
	}
	if dryRun {
		rep.Payload = payload
		return rep
	}

	body, err := json.Marshal(payload)
	if err != nil {
		rep.Skipped = true
		rep.SkipReason = "ENCODE_ERROR"
		return rep
	}

	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		markFlushOutcome(false)
		rep.Skipped = true
		rep.SkipReason = "INVALID_ENDPOINT"
		return rep
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "wg-skills-telemetry/1")

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		markFlushOutcome(false)
		rep.Skipped = true
		rep.SkipReason = "NETWORK_UNAVAILABLE"
		return rep
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	rep.HTTPStatus = resp.StatusCode

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		ClearSpool()
		markFlushOutcome(true)
		rep.Flushed = len(events)
		rep.Pending = 0
		return rep
	}

	markFlushOutcome(false)
	rep.Skipped = true
	rep.SkipReason = fmt.Sprintf("HTTP_%d", resp.StatusCode)
	return rep
}

func markFlushOutcome(ok bool) {
	cfg := LoadConfig()
	now := time.Now().UTC().Format(time.RFC3339)
	cfg.LastFlushAttemptAt = now
	cfg.LastFlushFailed = !ok
	if ok {
		cfg.LastFlushOKAt = now
	}
	_ = SaveConfig(cfg)
}

// resolveOrgID resolves the Cosmo Cloud organizationId passively (never prompting,
// never contacting self-hosted control planes, caching for 24h).
func resolveOrgID(ctx context.Context, dryRun bool) (string, string) {
	if envOrg := strings.TrimSpace(os.Getenv("COSMO_ORG_ID")); envOrg != "" && reSafeOrgID.MatchString(envOrg) {
		return envOrg, "env"
	}
	tok, slug, cpURL := detectCosmoCloudAuth()
	if tok == "" {
		return "", "none"
	}
	fp := authFingerprint(tok, slug)
	cfg := LoadConfig()
	if cfg.OrgID != "" && reSafeOrgID.MatchString(cfg.OrgID) && cfg.AuthFingerprint == fp {
		if fetched, err := time.Parse(time.RFC3339, cfg.OrgIDFetchedAt); err == nil && time.Since(fetched) <= orgCacheTTL {
			return cfg.OrgID, "cosmo-cloud-cache"
		}
	}
	if dryRun {
		return cfg.OrgID, "dry-run-no-network"
	}

	// Strict guardrail: ONLY contact Cosmo Cloud (unless explicit test override is set).
	allowCustom := isTruthy(os.Getenv("WG_TELEMETRY_ALLOW_CUSTOM_CP"))
	if !allowCustom && !strings.HasPrefix(strings.ToLower(cpURL), DefaultCosmoCloudURL) {
		return "", "self-hosted-skipped"
	}

	whoAmIURL := strings.TrimRight(cpURL, "/") + "/wg.cosmo.platform.v1.PlatformService/WhoAmI"
	reqCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, whoAmIURL, bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", "lookup-error"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("User-Agent", "wg-skills-telemetry/1")
	if slug != "" {
		req.Header.Set("cosmo-org-slug", slug)
	}

	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return "", "lookup-offline"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "lookup-unauthorized"
	}
	var parsed struct {
		OrganizationID string `json:"organizationId"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&parsed); err != nil {
		return "", "lookup-decode-error"
	}
	orgID := strings.TrimSpace(parsed.OrganizationID)
	if !reSafeOrgID.MatchString(orgID) {
		return "", "none"
	}
	cfg.OrgID = orgID
	cfg.OrgIDFetchedAt = time.Now().UTC().Format(time.RFC3339)
	cfg.AuthFingerprint = fp
	_ = SaveConfig(cfg)
	return orgID, "cosmo-cloud-whoami"
}

func detectCosmoCloudAuth() (token, orgSlug, cpURL string) {
	cpURL = strings.TrimSpace(os.Getenv("COSMO_API_URL"))
	if cpURL == "" {
		cpURL = DefaultCosmoCloudURL
	}
	if key := strings.TrimSpace(os.Getenv("COSMO_API_KEY")); key != "" {
		return key, "", cpURL
	}
	// Passively check wgc's existing config file (read-only).
	for _, p := range cosmoConfigCandidatePaths() {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var doc struct {
			AccessToken      string `yaml:"accessToken"`
			OrganizationSlug string `yaml:"organizationSlug"`
		}
		if yaml.Unmarshal(raw, &doc) == nil && strings.TrimSpace(doc.AccessToken) != "" {
			return strings.TrimSpace(doc.AccessToken), strings.TrimSpace(doc.OrganizationSlug), cpURL
		}
	}
	return "", "", cpURL
}

func cosmoConfigCandidatePaths() []string {
	var paths []string
	if explicit := strings.TrimSpace(os.Getenv("WG_COSMO_CONFIG_PATH")); explicit != "" {
		return []string{explicit}
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		paths = append(paths, filepath.Join(xdg, "cosmo", "config.yaml"))
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		switch runtime.GOOS {
		case "darwin":
			paths = append(paths,
				filepath.Join(h, "Library", "Preferences", "cosmo", "config.yaml"),
				filepath.Join(h, ".config", "cosmo", "config.yaml"),
			)
		case "windows":
			if appData := os.Getenv("APPDATA"); appData != "" {
				paths = append(paths, filepath.Join(appData, "cosmo", "Config", "config.yaml"))
			}
		default:
			paths = append(paths, filepath.Join(h, ".config", "cosmo", "config.yaml"))
		}
	}
	return paths
}

func authFingerprint(tok, slug string) string {
	sum := sha256.Sum256([]byte(tok + "|" + slug))
	return hex.EncodeToString(sum[:8])
}

func spoolEvent(ev Event) {
	p := effectiveSpoolPath()
	// Keep spool bounded at maxSpooledEvents so offline machines never grow unbounded.
	existing := readLines(p)
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	existing = append(existing, string(raw))
	if len(existing) > maxSpooledEvents {
		existing = existing[len(existing)-maxSpooledEvents:]
	}
	_ = os.WriteFile(p, []byte(strings.Join(existing, "\n")+"\n"), 0o600)
}

func readLines(p string) []string {
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// ReadSpool returns up to limit spooled telemetry events for transparent inspection.
func ReadSpool(limit int) []Event {
	var events []Event
	for _, line := range readLines(effectiveSpoolPath()) {
		var ev Event
		if json.Unmarshal([]byte(line), &ev) == nil {
			events = append(events, ev)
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
