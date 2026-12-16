package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/wundergraph/skills/cli/internal/output"
	"github.com/wundergraph/skills/cli/internal/security"
)

const (
	// DefaultIndexURL is the GitHub Release Agent Skills Discovery v0.2.0 index.
	// Using /releases/latest/download/ avoids GitHub REST API rate limits.
	DefaultIndexURL = "https://github.com/wundergraph/skills/releases/latest/download/index.json"

	defaultCheckInterval = 6 * time.Hour
	retryCheckInterval   = 1 * time.Hour
	httpTimeout          = 12 * time.Second
	maxIndexBytes        = 1 << 20 // 1 MiB
	maxArchiveBytes      = 5 << 20 // 5 MiB per skill archive
	maxExtractedFileSize = 2 << 20 // 2 MiB per extracted file
	maxExtractedFiles    = 64
)

var (
	reSemverInURL  = regexp.MustCompile(`(?:/v|-)(\d+\.\d+\.\d+)(?:/|\.tar\.gz)`)
	rePinInWrapper = regexp.MustCompile(`(?m)^PIN="(\d+\.\d+\.\d+)"`)
	reSHA256Digest = regexp.MustCompile(`^sha256:([a-f0-9]{64})$`)
)

// SkillIndex models the Agent Skills Discovery v0.2.0 index.json format.
type SkillIndex struct {
	Schema string            `json:"$schema,omitempty"`
	Skills []SkillIndexEntry `json:"skills"`
}

type SkillIndexEntry struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url"`
	Digest      string `json:"digest"`
}

// SkillRecord tracks the last applied digest for an installed skill directory so we can
// skip redundant downloads and detect local user modifications before overwriting.
type SkillRecord struct {
	Skill         string `json:"skill"`
	Version       string `json:"version,omitempty"`
	ArchiveDigest string `json:"archiveDigest"`
	TreeDigest    string `json:"treeDigest"`
	UpdatedAt     string `json:"updatedAt"`
}

// State is persisted in ~/.config/wundergraph/skills-update.json (or $TMPDIR fallback).
type State struct {
	AutoUpdate          *bool                  `json:"autoUpdate,omitempty"` // nil => enabled by default
	LastCheckAt         string                 `json:"lastCheckAt,omitempty"`
	LastCheckOKAt       string                 `json:"lastCheckOkAt,omitempty"`
	LastCheckFailed     bool                   `json:"lastCheckFailed,omitempty"`
	LastError           string                 `json:"lastError,omitempty"`
	LastETag            string                 `json:"lastETag,omitempty"`
	LatestRemoteVersion string                 `json:"latestRemoteVersion,omitempty"`
	LastUpdatedVersion  string                 `json:"lastUpdatedVersion,omitempty"`
	LastUpdatedAt       string                 `json:"lastUpdatedAt,omitempty"`
	LastUpdatedCount    int                    `json:"lastUpdatedCount,omitempty"`
	LastNotifiedVersion string                 `json:"lastNotifiedVersion,omitempty"`
	Installed           map[string]SkillRecord `json:"installed,omitempty"`
}

// InstalledLocation represents one canonical installed WunderGraph skill directory on disk.
type InstalledLocation struct {
	Skill            string   `json:"skill"`
	RealPath         string   `json:"path"`
	Scope            string   `json:"scope"` // "workspace" or "global"
	Aliases          []string `json:"aliases,omitempty"`
	InstalledVersion string   `json:"installedVersion,omitempty"`
	TreeDigest       string   `json:"treeDigest"`
}

// UpdateItem reports the outcome for a single installed skill location.
type UpdateItem struct {
	Skill         string   `json:"skill"`
	Path          string   `json:"path"`
	Scope         string   `json:"scope"`
	Aliases       []string `json:"aliases,omitempty"`
	FromVersion   string   `json:"fromVersion,omitempty"`
	ToVersion     string   `json:"toVersion,omitempty"`
	Status        string   `json:"status"` // "updated" | "up-to-date" | "update-available" | "skipped-modified" | "skipped-not-in-index" | "error"
	ArchiveDigest string   `json:"archiveDigest,omitempty"`
	Message       string   `json:"message,omitempty"`
}

// UpdateOptions configures RemoteUpdate.
type UpdateOptions struct {
	Cwd         string
	Scope       string // "all" | "workspace" | "global"
	SkillFilter string
	Force       bool
	DryRun      bool
	CheckOnly   bool
	Background  bool
}

// UpdateReport is the machine-readable result of a remote update or check.
type UpdateReport struct {
	IndexURL           string       `json:"indexUrl"`
	RemoteVersion      string       `json:"remoteVersion,omitempty"`
	NotModified        bool         `json:"notModified,omitempty"`
	DryRun             bool         `json:"dryRun"`
	CheckOnly          bool         `json:"checkOnly,omitempty"`
	Discovered         int          `json:"discovered"`
	Updated            int          `json:"updated"`
	UpdatesAvailable   int          `json:"updatesAvailable,omitempty"`
	UpToDate           int          `json:"upToDate"`
	SkippedModified    int          `json:"skippedModified,omitempty"`
	Errors             int          `json:"errors,omitempty"`
	CLIUpdateAvailable bool         `json:"cliUpdateAvailable,omitempty"`
	UpgradeCommand     string       `json:"upgradeCommand,omitempty"`
	Items              []UpdateItem `json:"items"`
}

// StatusReport summarizes auto-update configuration, cached remote state, and discovered skill installs.
type StatusReport struct {
	Enabled             bool                `json:"enabled"`
	DisabledReason      string              `json:"disabledReason,omitempty"`
	Interval            string              `json:"interval"`
	IndexURL            string              `json:"indexUrl"`
	LastCheckAt         string              `json:"lastCheckAt,omitempty"`
	LastCheckOKAt       string              `json:"lastCheckOkAt,omitempty"`
	LastCheckFailed     bool                `json:"lastCheckFailed,omitempty"`
	LastError           string              `json:"lastError,omitempty"`
	LatestRemoteVersion string              `json:"latestRemoteVersion,omitempty"`
	LastUpdatedVersion  string              `json:"lastUpdatedVersion,omitempty"`
	LastUpdatedAt       string              `json:"lastUpdatedAt,omitempty"`
	LastUpdatedCount    int                 `json:"lastUpdatedCount,omitempty"`
	CLIUpdateAvailable  bool                `json:"cliUpdateAvailable"`
	UpgradeCommand      string              `json:"upgradeCommand,omitempty"`
	InstalledLocations  []InstalledLocation `json:"installedLocations"`
	OptOutEnvVars       []string            `json:"optOutEnvVars"`
}

// ErrDigestMismatch signals a cryptographic SHA-256 verification failure.
var ErrDigestMismatch = errors.New("skill archive SHA-256 digest mismatch")

// ErrNetworkUnavailable signals offline mode or unreachable remote index/archive.
var ErrNetworkUnavailable = errors.New("remote skill index unavailable")

func statePath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			base = filepath.Join(h, ".config")
		}
	}
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "wundergraph", "skills-update.json")
}

func fallbackStatePath() string {
	return filepath.Join(os.TempDir(), "wg-skills-update.json")
}

// LoadState reads the persisted updater state, falling back cleanly on read-only $HOME.
func LoadState() State {
	s := State{}
	raw, err := os.ReadFile(statePath())
	if err != nil {
		raw, err = os.ReadFile(fallbackStatePath())
		if err != nil {
			return s
		}
	}
	_ = json.Unmarshal(raw, &s)
	return s
}

// SaveState persists updater state, falling back to $TMPDIR when $HOME is read-only.
func SaveState(s State) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	p := statePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err == nil {
		if werr := writeFileAtomic(p, raw, 0o600); werr == nil {
			return nil
		}
	}
	return writeFileAtomic(fallbackStatePath(), raw, 0o600)
}

func writeFileAtomic(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".wg-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// EffectiveIndexURL returns the active skill discovery index URL.
func EffectiveIndexURL() string {
	if u := strings.TrimSpace(os.Getenv("WG_SKILLS_INDEX_URL")); u != "" {
		return u
	}
	return DefaultIndexURL
}

// CheckInterval returns the configured auto-update check interval.
func CheckInterval() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("WG_AUTO_UPDATE_INTERVAL")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d >= 0 {
			return d
		}
	}
	return defaultCheckInterval
}

// DisabledReason returns a non-empty reason code when automatic background skill updates are disabled.
func DisabledReason() string {
	if isTruthy(os.Getenv("WG_NO_AUTO_UPDATE")) || isFalsy(os.Getenv("WG_AUTO_UPDATE")) {
		return "WG_AUTO_UPDATE_DISABLED"
	}
	if isTruthy(os.Getenv("WG_OFFLINE")) || strings.TrimSpace(os.Getenv("CODEX_SANDBOX_NETWORK_DISABLED")) != "" {
		return "OFFLINE_OR_SANDBOX"
	}
	if isTruthy(os.Getenv("CI")) || isTruthy(os.Getenv("GITHUB_ACTIONS")) || isTruthy(os.Getenv("GITLAB_CI")) {
		return "CI_ENVIRONMENT"
	}
	st := LoadState()
	if st.AutoUpdate != nil && !*st.AutoUpdate {
		return "LOCAL_CONFIG_DISABLED"
	}
	return ""
}

// SetAutoUpdateEnabled persists the user's auto-update preference.
func SetAutoUpdateEnabled(enabled bool, dryRun bool) error {
	if dryRun {
		return nil
	}
	st := LoadState()
	v := enabled
	st.AutoUpdate = &v
	return SaveState(st)
}

// Status returns a complete, offline status summary of auto-update configuration and installed skills.
func Status(cliVersion, cwd string) StatusReport {
	st := LoadState()
	reason := DisabledReason()
	locs := DiscoverInstalledSkills(cwd, "all")
	if locs == nil {
		locs = []InstalledLocation{}
	}
	cliAvail := st.LatestRemoteVersion != "" && CompareSemver(st.LatestRemoteVersion, cliVersion) > 0
	upgradeCmd := ""
	if cliAvail {
		upgradeCmd = DetectUpgradeCommand()
	}
	return StatusReport{
		Enabled:             reason == "",
		DisabledReason:      reason,
		Interval:            CheckInterval().String(),
		IndexURL:            EffectiveIndexURL(),
		LastCheckAt:         st.LastCheckAt,
		LastCheckOKAt:       st.LastCheckOKAt,
		LastCheckFailed:     st.LastCheckFailed,
		LastError:           st.LastError,
		LatestRemoteVersion: st.LatestRemoteVersion,
		LastUpdatedVersion:  st.LastUpdatedVersion,
		LastUpdatedAt:       st.LastUpdatedAt,
		LastUpdatedCount:    st.LastUpdatedCount,
		CLIUpdateAvailable:  cliAvail,
		UpgradeCommand:      upgradeCmd,
		InstalledLocations:  locs,
		OptOutEnvVars:       []string{"WG_NO_AUTO_UPDATE=1", "WG_AUTO_UPDATE=0", "WG_OFFLINE=1", "CI=true"},
	}
}

// MaybeAutoUpdate runs on normal CLI invocations with zero foreground network latency.
// It prints at most one concise notice on stderr in human interactive TTYs when updates
// occurred or a newer CLI is available, and spawns a detached background updater when
// the check cooldown has elapsed.
func MaybeAutoUpdate(stderr io.Writer, cliVersion, cwd, cmdPath string, caller output.CallerInfo) {
	if cmdPath == "" || strings.HasPrefix(cmdPath, "telemetry ") || cmdPath == "skills update" || strings.HasPrefix(cmdPath, "skills auto-update") {
		return
	}

	// Surface cached background update notices ONLY in interactive human TTYs (never agents/CI/JSON).
	if stderr != nil && caller.Interactive && caller.CallerType == "human" && !caller.CI && !isTruthy(os.Getenv("WG_NO_UPDATE_NOTIFIER")) {
		st := LoadState()
		if st.LastUpdatedCount > 0 && st.LastUpdatedVersion != "" && st.LastUpdatedVersion != st.LastNotifiedVersion {
			fmt.Fprintf(stderr, "Notice: Auto-updated %d WunderGraph skill(s) to v%s.\n", st.LastUpdatedCount, st.LastUpdatedVersion)
			st.LastNotifiedVersion = st.LastUpdatedVersion
			_ = SaveState(st)
		} else if st.LatestRemoteVersion != "" && CompareSemver(st.LatestRemoteVersion, cliVersion) > 0 && st.LatestRemoteVersion != st.LastNotifiedVersion {
			fmt.Fprintf(stderr, "Notice: wg-skills v%s is available (installed: v%s). Upgrade via: %s\n", st.LatestRemoteVersion, cliVersion, DetectUpgradeCommand())
			st.LastNotifiedVersion = st.LatestRemoteVersion
			_ = SaveState(st)
		}
	}

	if DisabledReason() != "" || isTruthy(os.Getenv("WG_NO_BG_UPDATE")) {
		return
	}

	st := LoadState()
	interval := CheckInterval()
	if st.LastCheckFailed && interval > retryCheckInterval {
		interval = retryCheckInterval
	}
	if st.LastCheckAt != "" && interval > 0 {
		if last, err := time.Parse(time.RFC3339, st.LastCheckAt); err == nil && time.Since(last) < interval {
			return
		}
	}

	// Fast local check: only spawn if the user actually has installed WunderGraph skills
	// or invoked via a skill (WG_SKILL set).
	if strings.TrimSpace(os.Getenv("WG_SKILL")) == "" && !HasInstalledSkills(cwd) {
		return
	}

	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}

	// Record check timestamp BEFORE spawning so concurrent agent tool calls never race.
	st.LastCheckAt = time.Now().UTC().Format(time.RFC3339)
	if err := SaveState(st); err != nil {
		return
	}

	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	args := []string{"skills", "update", "--remote", "--background"}
	if cwd != "" {
		args = append(args, "--cwd", cwd)
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Env = append(os.Environ(), "WG_NO_BG_UPDATE=1", "WG_TELEMETRY_NO_BG_FLUSH=1")
	_ = cmd.Start()
}

// HasInstalledSkills performs a fast local scan to determine if any WunderGraph skills exist.
func HasInstalledSkills(cwd string) bool {
	return len(DiscoverInstalledSkills(cwd, "all")) > 0
}

// DiscoverInstalledSkills locates all writable, non-package-manager WunderGraph skill
// installations across standard workspace and user-global harness directories.
// Symlinked directories (e.g. .claude/skills/<name> -> .agents/skills/<name>) are
// deduplicated by canonical realpath so each physical directory is updated once cleanly.
func DiscoverInstalledSkills(cwd, scope string) []InstalledLocation {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "all"
	}

	type baseSpec struct {
		dir   string
		scope string
	}
	var bases []baseSpec

	if (scope == "all" || scope == "workspace") && cwd != "" {
		absCwd, err := filepath.Abs(cwd)
		if err == nil && !isSkillsSourceRepo(absCwd) {
			for _, rel := range []string{
				filepath.Join(".agents", "skills"),
				filepath.Join(".claude", "skills"),
				filepath.Join(".cursor", "skills"),
				filepath.Join(".codex", "skills"),
				filepath.Join(".gemini", "skills"),
			} {
				bases = append(bases, baseSpec{dir: filepath.Join(absCwd, rel), scope: "workspace"})
			}
		}
	}

	if scope == "all" || scope == "global" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			for _, rel := range []string{
				filepath.Join(".agents", "skills"),
				filepath.Join(".claude", "skills"),
				filepath.Join(".codex", "skills"),
				filepath.Join(".cursor", "skills"),
				filepath.Join(".gemini", "skills"),
				filepath.Join(".gemini", "antigravity", "skills"),
			} {
				bases = append(bases, baseSpec{dir: filepath.Join(home, rel), scope: "global"})
			}
		}
	}

	byReal := make(map[string]*InstalledLocation)
	var order []string

	for _, b := range bases {
		entries, err := os.ReadDir(b.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if err := security.ValidateResourceID("skill", name); err != nil {
				continue
			}
			cand := filepath.Join(b.dir, name)
			resolved, err := filepath.EvalSymlinks(cand)
			if err != nil {
				continue
			}
			resolved, err = filepath.Abs(resolved)
			if err != nil {
				continue
			}
			info, err := os.Stat(resolved)
			if err != nil || !info.IsDir() {
				continue
			}
			if isProtectedPath(resolved) {
				continue
			}
			if !isWunderGraphSkillDir(resolved, name) {
				continue
			}
			if existing, ok := byReal[resolved]; ok {
				if cand != resolved {
					existing.Aliases = appendUnique(existing.Aliases, cand)
				}
				continue
			}
			td, err := ComputeTreeDigest(resolved)
			if err != nil {
				continue
			}
			loc := &InstalledLocation{
				Skill:            name,
				RealPath:         resolved,
				Scope:            b.scope,
				InstalledVersion: detectInstalledSkillVersion(resolved),
				TreeDigest:       td,
			}
			if cand != resolved {
				loc.Aliases = []string{cand}
			}
			byReal[resolved] = loc
			order = append(order, resolved)
		}
	}

	sort.Strings(order)
	out := make([]InstalledLocation, 0, len(order))
	for _, k := range order {
		out = append(out, *byReal[k])
	}
	return out
}

// RemoteUpdate fetches the latest Agent Skills Discovery index.json, verifies SHA-256
// archive digests, and atomically updates all discovered installed WunderGraph skills.
func RemoteUpdate(ctx context.Context, cliVersion string, opts UpdateOptions) (UpdateReport, error) {
	indexURL := EffectiveIndexURL()
	rep := UpdateReport{
		IndexURL:  indexURL,
		DryRun:    opts.DryRun,
		CheckOnly: opts.CheckOnly,
		Items:     []UpdateItem{},
	}

	if isTruthy(os.Getenv("WG_OFFLINE")) || strings.TrimSpace(os.Getenv("CODEX_SANDBOX_NETWORK_DISABLED")) != "" {
		return rep, fmt.Errorf("%w: offline or network-disabled sandbox", ErrNetworkUnavailable)
	}

	locs := DiscoverInstalledSkills(opts.Cwd, opts.Scope)
	if opts.SkillFilter != "" {
		var filtered []InstalledLocation
		for _, l := range locs {
			if l.Skill == opts.SkillFilter {
				filtered = append(filtered, l)
			}
		}
		locs = filtered
	}
	rep.Discovered = len(locs)

	st := LoadState()
	if st.Installed == nil {
		st.Installed = make(map[string]SkillRecord)
	}

	// Only use If-None-Match during background runs when every discovered location already
	// has a tracked state entry matching its current disk tree (so freshly-installed older
	// skills are never skipped by a 304).
	useETag := ""
	if opts.Background && !opts.Force && st.LastETag != "" && allLocationsTracked(locs, st.Installed) {
		useETag = st.LastETag
	}

	client := &http.Client{Timeout: httpTimeout}
	idx, etag, notModified, err := fetchSkillIndex(ctx, client, indexURL, useETag)
	nowStr := time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		if !opts.DryRun {
			st.LastCheckAt = nowStr
			st.LastCheckFailed = true
			st.LastError = err.Error()
			_ = SaveState(st)
		}
		return rep, err
	}

	if notModified {
		rep.NotModified = true
		rep.RemoteVersion = st.LatestRemoteVersion
		rep.UpToDate = len(locs)
		for _, loc := range locs {
			rep.Items = append(rep.Items, UpdateItem{
				Skill:       loc.Skill,
				Path:        loc.RealPath,
				Scope:       loc.Scope,
				Aliases:     loc.Aliases,
				FromVersion: loc.InstalledVersion,
				ToVersion:   st.LatestRemoteVersion,
				Status:      "up-to-date",
			})
		}
		if st.LatestRemoteVersion != "" && CompareSemver(st.LatestRemoteVersion, cliVersion) > 0 {
			rep.CLIUpdateAvailable = true
			rep.UpgradeCommand = DetectUpgradeCommand()
		}
		if !opts.DryRun {
			st.LastCheckAt = nowStr
			st.LastCheckOKAt = nowStr
			st.LastCheckFailed = false
			st.LastError = ""
			_ = SaveState(st)
		}
		return rep, nil
	}

	byName := make(map[string]SkillIndexEntry, len(idx.Skills))
	remoteVersion := ""
	for _, entry := range idx.Skills {
		byName[entry.Name] = entry
		if remoteVersion == "" {
			if v := extractSemver(entry.URL); v != "" {
				remoteVersion = v
			}
		}
	}
	rep.RemoteVersion = remoteVersion
	if remoteVersion != "" && CompareSemver(remoteVersion, cliVersion) > 0 {
		rep.CLIUpdateAvailable = true
		rep.UpgradeCommand = DetectUpgradeCommand()
	}

	type cachedArchive struct {
		files      map[string]extractedFile
		treeDigest string
	}
	archiveCache := make(map[string]cachedArchive)

	for _, loc := range locs {
		entry, ok := byName[loc.Skill]
		if !ok {
			rep.Items = append(rep.Items, UpdateItem{
				Skill:       loc.Skill,
				Path:        loc.RealPath,
				Scope:       loc.Scope,
				Aliases:     loc.Aliases,
				FromVersion: loc.InstalledVersion,
				Status:      "skipped-not-in-index",
				Message:     "Skill not present in remote index.",
			})
			continue
		}

		entryVer := extractSemver(entry.URL)
		if entryVer == "" {
			entryVer = remoteVersion
		}
		rec, hasRec := st.Installed[loc.RealPath]

		// Fast path: already recorded at this exact archive digest and untouched on disk.
		if !opts.Force && hasRec && rec.ArchiveDigest == entry.Digest && rec.TreeDigest == loc.TreeDigest {
			rep.UpToDate++
			rep.Items = append(rep.Items, UpdateItem{
				Skill:         loc.Skill,
				Path:          loc.RealPath,
				Scope:         loc.Scope,
				Aliases:       loc.Aliases,
				FromVersion:   loc.InstalledVersion,
				ToVersion:     entryVer,
				Status:        "up-to-date",
				ArchiveDigest: entry.Digest,
			})
			continue
		}

		// Protect user-edited skills unless --force is explicitly passed.
		if !opts.Force && hasRec && rec.TreeDigest != "" && rec.TreeDigest != loc.TreeDigest {
			rep.SkippedModified++
			rep.Items = append(rep.Items, UpdateItem{
				Skill:         loc.Skill,
				Path:          loc.RealPath,
				Scope:         loc.Scope,
				Aliases:       loc.Aliases,
				FromVersion:   loc.InstalledVersion,
				ToVersion:     entryVer,
				Status:        "skipped-modified",
				ArchiveDigest: entry.Digest,
				Message:       "Local edits detected; re-run with --force to overwrite.",
			})
			continue
		}

		// For --dry-run / --check, avoid downloading archives when we can already determine
		// whether an update is available from version/digest metadata; if versions match and
		// we have no prior record, download & verify to compare exact tree digests accurately.
		if (opts.DryRun || opts.CheckOnly) && !opts.Force && loc.InstalledVersion != "" && entryVer != "" && CompareSemver(entryVer, loc.InstalledVersion) > 0 {
			rep.UpdatesAvailable++
			rep.Items = append(rep.Items, UpdateItem{
				Skill:         loc.Skill,
				Path:          loc.RealPath,
				Scope:         loc.Scope,
				Aliases:       loc.Aliases,
				FromVersion:   loc.InstalledVersion,
				ToVersion:     entryVer,
				Status:        "update-available",
				ArchiveDigest: entry.Digest,
			})
			continue
		}

		// Download & cryptographically verify the skill archive (cached per skill name).
		ca, cached := archiveCache[loc.Skill]
		if !cached {
			if err := validateArchiveURL(indexURL, entry.URL); err != nil {
				rep.Errors++
				rep.Items = append(rep.Items, UpdateItem{
					Skill:       loc.Skill,
					Path:        loc.RealPath,
					Scope:       loc.Scope,
					Aliases:     loc.Aliases,
					FromVersion: loc.InstalledVersion,
					ToVersion:   entryVer,
					Status:      "error",
					Message:     err.Error(),
				})
				continue
			}
			files, td, derr := downloadAndVerifyArchive(ctx, client, entry.URL, entry.Digest)
			if derr != nil {
				rep.Errors++
				rep.Items = append(rep.Items, UpdateItem{
					Skill:       loc.Skill,
					Path:        loc.RealPath,
					Scope:       loc.Scope,
					Aliases:     loc.Aliases,
					FromVersion: loc.InstalledVersion,
					ToVersion:   entryVer,
					Status:      "error",
					Message:     derr.Error(),
				})
				if errors.Is(derr, ErrDigestMismatch) && !opts.Background {
					return rep, derr
				}
				continue
			}
			ca = cachedArchive{files: files, treeDigest: td}
			archiveCache[loc.Skill] = ca
		}

		if ca.treeDigest == loc.TreeDigest && !opts.Force {
			rep.UpToDate++
			if !opts.DryRun && !opts.CheckOnly {
				st.Installed[loc.RealPath] = SkillRecord{
					Skill:         loc.Skill,
					Version:       entryVer,
					ArchiveDigest: entry.Digest,
					TreeDigest:    ca.treeDigest,
					UpdatedAt:     nowStr,
				}
			}
			rep.Items = append(rep.Items, UpdateItem{
				Skill:         loc.Skill,
				Path:          loc.RealPath,
				Scope:         loc.Scope,
				Aliases:       loc.Aliases,
				FromVersion:   loc.InstalledVersion,
				ToVersion:     entryVer,
				Status:        "up-to-date",
				ArchiveDigest: entry.Digest,
			})
			continue
		}

		if opts.DryRun || opts.CheckOnly {
			rep.UpdatesAvailable++
			rep.Items = append(rep.Items, UpdateItem{
				Skill:         loc.Skill,
				Path:          loc.RealPath,
				Scope:         loc.Scope,
				Aliases:       loc.Aliases,
				FromVersion:   loc.InstalledVersion,
				ToVersion:     entryVer,
				Status:        "update-available",
				ArchiveDigest: entry.Digest,
			})
			continue
		}

		if err := applySkillFilesAtomic(loc.RealPath, ca.files); err != nil {
			rep.Errors++
			rep.Items = append(rep.Items, UpdateItem{
				Skill:       loc.Skill,
				Path:        loc.RealPath,
				Scope:       loc.Scope,
				Aliases:     loc.Aliases,
				FromVersion: loc.InstalledVersion,
				ToVersion:   entryVer,
				Status:      "error",
				Message:     err.Error(),
			})
			continue
		}

		st.Installed[loc.RealPath] = SkillRecord{
			Skill:         loc.Skill,
			Version:       entryVer,
			ArchiveDigest: entry.Digest,
			TreeDigest:    ca.treeDigest,
			UpdatedAt:     nowStr,
		}
		rep.Updated++
		rep.Items = append(rep.Items, UpdateItem{
			Skill:         loc.Skill,
			Path:          loc.RealPath,
			Scope:         loc.Scope,
			Aliases:       loc.Aliases,
			FromVersion:   loc.InstalledVersion,
			ToVersion:     entryVer,
			Status:        "updated",
			ArchiveDigest: entry.Digest,
		})
	}

	if !opts.DryRun {
		st.LastCheckAt = nowStr
		st.LastCheckOKAt = nowStr
		st.LastCheckFailed = rep.Errors > 0
		if rep.Errors == 0 {
			st.LastError = ""
		} else {
			st.LastError = fmt.Sprintf("%d skill update(s) failed", rep.Errors)
		}
		if etag != "" {
			st.LastETag = etag
		}
		if remoteVersion != "" {
			st.LatestRemoteVersion = remoteVersion
		}
		if rep.Updated > 0 {
			st.LastUpdatedVersion = remoteVersion
			st.LastUpdatedAt = nowStr
			st.LastUpdatedCount = rep.Updated
		}
		_ = SaveState(st)
	}

	return rep, nil
}

type extractedFile struct {
	data []byte
	mode fs.FileMode
}

func fetchSkillIndex(ctx context.Context, client *http.Client, indexURL, ifNoneMatch string) (SkillIndex, string, bool, error) {
	var idx SkillIndex
	u, err := url.Parse(indexURL)
	if err != nil || (u.Scheme != "https" && !isAllowedCustomTestURL(u)) {
		return idx, "", false, fmt.Errorf("%w: index URL must use https", ErrNetworkUnavailable)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, indexURL, nil)
	if err != nil {
		return idx, "", false, fmt.Errorf("%w: %v", ErrNetworkUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "wg-skills-updater")
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	resp, err := client.Do(req)
	if err != nil {
		return idx, "", false, fmt.Errorf("%w: %v", ErrNetworkUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		return idx, ifNoneMatch, true, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return idx, "", false, fmt.Errorf("%w: index returned HTTP %d", ErrNetworkUnavailable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexBytes+1))
	if err != nil {
		return idx, "", false, fmt.Errorf("%w: %v", ErrNetworkUnavailable, err)
	}
	if len(body) > maxIndexBytes {
		return idx, "", false, fmt.Errorf("%w: index exceeds %d bytes", ErrNetworkUnavailable, maxIndexBytes)
	}
	if err := json.Unmarshal(body, &idx); err != nil {
		return idx, "", false, fmt.Errorf("%w: invalid index JSON: %v", ErrNetworkUnavailable, err)
	}
	if len(idx.Skills) == 0 {
		return idx, "", false, fmt.Errorf("%w: index contains no skills", ErrNetworkUnavailable)
	}
	return idx, strings.TrimSpace(resp.Header.Get("ETag")), false, nil
}

func validateArchiveURL(indexURL, archiveURL string) error {
	au, err := url.Parse(archiveURL)
	if err != nil || au.Host == "" {
		return fmt.Errorf("invalid skill archive URL %q", archiveURL)
	}
	// Default production mode: strictly require GitHub releases under wundergraph/skills over HTTPS.
	if strings.TrimSpace(os.Getenv("WG_SKILLS_INDEX_URL")) == "" {
		if au.Scheme != "https" || au.Host != "github.com" || !strings.HasPrefix(au.Path, "/wundergraph/skills/releases/download/") {
			return fmt.Errorf("refusing untrusted archive origin %q", archiveURL)
		}
		return nil
	}
	// Custom index mode (enterprise mirror or local test server): require same origin or official GitHub releases.
	iu, err := url.Parse(indexURL)
	if err != nil {
		return fmt.Errorf("invalid index URL %q", indexURL)
	}
	if au.Scheme == "https" && au.Host == "github.com" && strings.HasPrefix(au.Path, "/wundergraph/skills/releases/download/") {
		return nil
	}
	if au.Scheme == iu.Scheme && au.Host == iu.Host {
		return nil
	}
	return fmt.Errorf("refusing archive URL %q outside configured index origin %s://%s", archiveURL, iu.Scheme, iu.Host)
}

func downloadAndVerifyArchive(ctx context.Context, client *http.Client, archiveURL, expectedDigest string) (map[string]extractedFile, string, error) {
	m := reSHA256Digest.FindStringSubmatch(strings.ToLower(strings.TrimSpace(expectedDigest)))
	if len(m) != 2 {
		return nil, "", fmt.Errorf("%w: missing or invalid sha256 digest %q", ErrDigestMismatch, expectedDigest)
	}
	wantHex := m[1]

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archiveURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrNetworkUnavailable, err)
	}
	req.Header.Set("User-Agent", "wg-skills-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrNetworkUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("%w: archive returned HTTP %d", ErrNetworkUnavailable, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxArchiveBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrNetworkUnavailable, err)
	}
	if len(raw) > maxArchiveBytes {
		return nil, "", fmt.Errorf("%w: archive exceeds %d bytes", ErrNetworkUnavailable, maxArchiveBytes)
	}

	sum := sha256.Sum256(raw)
	gotHex := hex.EncodeToString(sum[:])
	if gotHex != wantHex {
		return nil, "", fmt.Errorf("%w: expected sha256:%s, got sha256:%s", ErrDigestMismatch, wantHex, gotHex)
	}

	files, err := extractSafeTarGz(raw)
	if err != nil {
		return nil, "", err
	}
	if _, ok := files["SKILL.md"]; !ok {
		return nil, "", errors.New("verified skill archive is missing SKILL.md")
	}
	return files, computeFilesDigest(files), nil
}

func extractSafeTarGz(raw []byte) (map[string]extractedFile, error) {
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid gzip stream: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	files := make(map[string]extractedFile)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("corrupt tar archive: %w", err)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		// Reject symlinks, hardlinks, devices, FIFOs, and PAX anomalies.
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return nil, fmt.Errorf("refusing non-regular tar entry %q (type %d)", hdr.Name, hdr.Typeflag)
		}
		if len(files) >= maxExtractedFiles {
			return nil, fmt.Errorf("skill archive exceeds maximum file limit (%d)", maxExtractedFiles)
		}
		cleanRel, err := sanitizeArchiveRelPath(hdr.Name)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxExtractedFileSize+1))
		if err != nil {
			return nil, fmt.Errorf("failed reading tar entry %q: %w", cleanRel, err)
		}
		if len(data) > maxExtractedFileSize {
			return nil, fmt.Errorf("tar entry %q exceeds %d bytes", cleanRel, maxExtractedFileSize)
		}
		mode := fs.FileMode(0o644)
		if strings.HasSuffix(cleanRel, ".sh") {
			mode = 0o755
		}
		files[cleanRel] = extractedFile{data: data, mode: mode}
	}
	return files, nil
}

func sanitizeArchiveRelPath(name string) (string, error) {
	if strings.ContainsAny(name, "\x00\r\n\\") {
		return "", fmt.Errorf("unsafe characters in archive path %q", name)
	}
	cleaned := filepath.ToSlash(filepath.Clean(strings.TrimPrefix(name, "./")))
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") || cleaned == ".." {
		return "", fmt.Errorf("path traversal rejected in archive entry %q", name)
	}
	return cleaned, nil
}

// applySkillFilesAtomic stages extracted files in a sibling directory and swaps them into
// targetDir atomically, preserving targetDir's path (so external symlinks pointing at targetDir stay valid).
func applySkillFilesAtomic(targetDir string, files map[string]extractedFile) error {
	parent := filepath.Dir(targetDir)
	base := filepath.Base(targetDir)
	token := randomHex(6)
	stageDir := filepath.Join(parent, ".wg-stage-"+base+"-"+token)
	backupDir := filepath.Join(parent, ".wg-backup-"+base+"-"+token)

	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return err
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	for rel, f := range files {
		dest := filepath.Join(stageDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, f.data, f.mode); err != nil {
			return err
		}
	}

	if err := os.Rename(targetDir, backupDir); err != nil {
		return fmt.Errorf("failed preparing atomic swap for %s: %w", targetDir, err)
	}
	if err := os.Rename(stageDir, targetDir); err != nil {
		_ = os.Rename(backupDir, targetDir) // rollback
		return fmt.Errorf("failed committing atomic swap for %s: %w", targetDir, err)
	}
	cleanupStage = false
	_ = os.RemoveAll(backupDir)
	return nil
}

// ComputeTreeDigest computes a deterministic SHA-256 hash over all regular files in dir.
func ComputeTreeDigest(dir string) (string, error) {
	files := make(map[string]extractedFile)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = extractedFile{data: data}
		return nil
	})
	if err != nil {
		return "", err
	}
	return computeFilesDigest(files), nil
}

func computeFilesDigest(files map[string]extractedFile) string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		_, _ = h.Write([]byte(k))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(files[k].data)
		_, _ = h.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func isWunderGraphSkillDir(dir, expectedName string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return false
	}
	md := string(raw)
	if !strings.HasPrefix(md, "---\n") {
		return false
	}
	end := strings.Index(md[4:], "\n---\n")
	if end < 0 {
		return false
	}
	var fm struct {
		Name     string            `yaml:"name"`
		Metadata map[string]string `yaml:"metadata"`
	}
	if err := yaml.Unmarshal([]byte(md[4:4+end]), &fm); err != nil {
		return false
	}
	if fm.Name != expectedName {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(fm.Metadata["author"]), "wundergraph")
}

func detectInstalledSkillVersion(dir string) string {
	// Prefer scripts/wg.sh PIN="X.Y.Z" (stamped by every release).
	if raw, err := os.ReadFile(filepath.Join(dir, "scripts", "wg.sh")); err == nil {
		if m := rePinInWrapper.FindSubmatch(raw); len(m) == 2 {
			return string(m[1])
		}
	}
	// Fallback to SKILL.md metadata.version.
	if raw, err := os.ReadFile(filepath.Join(dir, "SKILL.md")); err == nil {
		md := string(raw)
		if strings.HasPrefix(md, "---\n") {
			if end := strings.Index(md[4:], "\n---\n"); end >= 0 {
				var fm struct {
					Metadata map[string]string `yaml:"metadata"`
				}
				if yaml.Unmarshal([]byte(md[4:4+end]), &fm) == nil {
					return strings.TrimSpace(fm.Metadata["version"])
				}
			}
		}
	}
	return ""
}

func isSkillsSourceRepo(absCwd string) bool {
	raw, err := os.ReadFile(filepath.Join(absCwd, "release-meta.json"))
	if err != nil {
		return false
	}
	var m struct {
		Repository string `json:"repository"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(m.Repository), "wundergraph/skills")
}

func isProtectedPath(absPath string) bool {
	slashed := "/" + filepath.ToSlash(absPath) + "/"
	for _, seg := range []string{"/node_modules/", "/.claude/plugins/cache/", "/.git/"} {
		if strings.Contains(slashed, seg) {
			return true
		}
	}
	return false
}

func allLocationsTracked(locs []InstalledLocation, tracked map[string]SkillRecord) bool {
	if len(locs) == 0 {
		return true
	}
	for _, loc := range locs {
		rec, ok := tracked[loc.RealPath]
		if !ok || rec.TreeDigest == "" || rec.TreeDigest != loc.TreeDigest {
			return false
		}
	}
	return true
}

// DetectUpgradeCommand suggests the install-method-appropriate command for upgrading wg-skills itself.
func DetectUpgradeCommand() string {
	exe, err := os.Executable()
	if err == nil {
		if realExe, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = realExe
		}
		lower := strings.ToLower(filepath.ToSlash(exe))
		if strings.Contains(lower, "/caskroom/") || strings.Contains(lower, "/homebrew/") || strings.Contains(lower, "/cellar/") {
			return "brew upgrade --cask wg-skills"
		}
		if strings.Contains(lower, "/scoop/") {
			return "scoop update wg-skills"
		}
		if strings.Contains(lower, "/node_modules/") {
			return "npm install -D @wundergraph/skills-cli@latest"
		}
	}
	if runtime.GOOS == "windows" {
		return "irm https://raw.githubusercontent.com/wundergraph/skills/main/install.ps1 | iex"
	}
	return "brew upgrade --cask wg-skills # or: curl -fsSL https://raw.githubusercontent.com/wundergraph/skills/main/install.sh | sh"
}

func extractSemver(raw string) string {
	m := reSemverInURL.FindStringSubmatch(raw)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

// CompareSemver compares two X.Y.Z strings, returning 1 if a > b, -1 if a < b, 0 if equal.
func CompareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func parseSemverParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}

func isAllowedCustomTestURL(u *url.URL) bool {
	if strings.TrimSpace(os.Getenv("WG_SKILLS_INDEX_URL")) == "" {
		return false
	}
	return u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1")
}

func appendUnique(slice []string, v string) []string {
	for _, s := range slice {
		if s == v {
			return slice
		}
	}
	return append(slice, v)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isFalsy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "false", "no", "off":
		return true
	default:
		return false
	}
}
