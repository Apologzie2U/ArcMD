// Package telemetry implements privacy-first, local-aggregated anonymous
// product usage telemetry for ArcMD. It has no UI dependency so desktop GUI,
// CLI, and MCP entry points share the same recorder.
//
// Strict privacy guarantees:
//   - Never collects document contents, titles, filenames, paths, Space names,
//     search queries, URLs, AI prompts/responses, custom AI BaseURLs/models,
//     private/custom plugin IDs, hostnames, usernames, or raw error strings.
//   - Only accepts a fixed compile-time whitelist of feature keys and coarse
//     size/duration buckets.
//   - Uses a locally generated random UUIDv4 install_id unrelated to hardware
//     or OS identity, and dates truncated to YYYY-MM-DD (never timestamps).
//   - Respects prefs.TelemetryDisabled, ARCMD_TELEMETRY=off, and DO_NOT_TRACK=1.
package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

const (
	CurrentSchemaVersion = 1
	stateVersion         = 1
	MaxPendingDays       = 7
	MaxBatchReports      = 8
	uploadTimeout        = 5 * time.Second
)

const (
	ReportTypeFirstLaunch  = "first_launch"
	ReportTypeDailySummary = "daily_summary"
)

const (
	InstallKindFresh   = "fresh"
	InstallKindUpgrade = "upgrade"
)

// DefaultEndpoint is the default ingestion URL for production ArcMD builds.
// Release builds can override it with:
//
//	-ldflags "-X github.com/Ciao1019/ArcMD/internal/telemetry.DefaultEndpoint=https://..."
//
// ARCMD_TELEMETRY_URL always overrides DefaultEndpoint for local testing.
var DefaultEndpoint = "https://telemetry.beyonder.cc/api/v1/report"

// Whitelisted feature counter keys (must stay aligned with arcmd-telemetry server schema).
const (
	FeatMarkdownOpen   = "doc.markdown_open"
	FeatMarkdownCreate = "doc.markdown_create"
	FeatSourceMode     = "doc.source_mode"
	FeatMindMap        = "doc.mindmap"
	FeatBoardOpen      = "board.open"
	FeatBoardCreate    = "board.create"
	FeatCardsOpen      = "cards.open"
	FeatCardsCreate    = "cards.create"
	FeatReaderPDF      = "reader.pdf"
	FeatReaderEPUB     = "reader.epub"
	FeatReaderHTML     = "reader.html"
	FeatArchiveMDZ     = "archive.mdz"

	FeatDBCreate       = "db.create"
	FeatDBViewTable    = "db.view.table"
	FeatDBViewKanban   = "db.view.kanban"
	FeatDBViewCalendar = "db.view.calendar"
	FeatDBViewGantt    = "db.view.gantt"
	FeatDBViewList     = "db.view.list"
	FeatDBViewGallery  = "db.view.gallery"
	FeatDBViewChart    = "db.view.chart"
	FeatDBViewFeed     = "db.view.feed"
	FeatDBViewForm     = "db.view.form"

	FeatEditorMath       = "editor.math"
	FeatEditorMermaid    = "editor.mermaid"
	FeatEditorWikiLink   = "editor.wikilink"
	FeatEditorTransclude = "editor.transclude"
	FeatEditorAnnotation = "editor.annotation"
	FeatHistoryRestore   = "history.restore"
	FeatHistoryMerge     = "history.merge"
	FeatTemplateApply    = "template.apply"
	FeatTemplateDaily    = "template.daily_note"

	FeatWorkspaceSplit        = "workspace.split"
	FeatWorkspaceFavoriteOpen = "workspace.favorite_open"
	FeatWorkspacePaletteExec  = "workspace.palette_exec"
	FeatWorkspaceSearchExec   = "workspace.search_exec"
	FeatExportPDF             = "export.pdf"

	FeatAIAsk       = "ai.ask"
	FeatClipperSave = "clipper.save"
	FeatMCPCall     = "mcp.call"
)

var validFeatures = map[string]bool{
	FeatMarkdownOpen: true, FeatMarkdownCreate: true, FeatSourceMode: true, FeatMindMap: true,
	FeatBoardOpen: true, FeatBoardCreate: true, FeatCardsOpen: true, FeatCardsCreate: true,
	FeatReaderPDF: true, FeatReaderEPUB: true, FeatReaderHTML: true, FeatArchiveMDZ: true,
	FeatDBCreate:    true,
	FeatDBViewTable: true, FeatDBViewKanban: true, FeatDBViewCalendar: true,
	FeatDBViewGantt: true, FeatDBViewList: true, FeatDBViewGallery: true,
	FeatDBViewChart: true, FeatDBViewFeed: true, FeatDBViewForm: true,
	FeatEditorMath: true, FeatEditorMermaid: true, FeatEditorWikiLink: true,
	FeatEditorTransclude: true, FeatEditorAnnotation: true,
	FeatHistoryRestore: true, FeatHistoryMerge: true,
	FeatTemplateApply: true, FeatTemplateDaily: true,
	FeatWorkspaceSplit: true, FeatWorkspaceFavoriteOpen: true,
	FeatWorkspacePaletteExec: true, FeatWorkspaceSearchExec: true, FeatExportPDF: true,
	FeatAIAsk: true, FeatClipperSave: true, FeatMCPCall: true,
}

var (
	officialPluginRE = regexp.MustCompile(`^dev\.arcmd\.[a-z0-9-]{1,40}$`)
	aiProviderRE     = regexp.MustCompile(`^[a-z0-9_-]{1,24}$`)
)

// IsValidFeature reports whether key is in the privacy whitelist.
func IsValidFeature(key string) bool { return validFeatures[key] }

// DBViewFeature maps a database view type string to its whitelisted feature key.
func DBViewFeature(viewType string) string {
	switch strings.ToLower(strings.TrimSpace(viewType)) {
	case "table":
		return FeatDBViewTable
	case "kanban", "board":
		return FeatDBViewKanban
	case "calendar":
		return FeatDBViewCalendar
	case "gantt", "timeline":
		return FeatDBViewGantt
	case "list":
		return FeatDBViewList
	case "gallery":
		return FeatDBViewGallery
	case "chart":
		return FeatDBViewChart
	case "feed":
		return FeatDBViewFeed
	case "form":
		return FeatDBViewForm
	default:
		return ""
	}
}

// EnvDisabled reports whether telemetry is force-disabled via environment variables.
func EnvDisabled() bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("ARCMD_TELEMETRY"))); v == "off" || v == "0" || v == "false" || v == "no" {
		return true
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("DO_NOT_TRACK"))); v == "1" || v == "true" {
		return true
	}
	return false
}

// Launches counts invocations by entry mode for a single day.
type Launches struct {
	GUI int `json:"gui,omitempty"`
	CLI int `json:"cli,omitempty"`
	MCP int `json:"mcp,omitempty"`
}

// Scale holds coarse bucketed workspace sizes.
type Scale struct {
	SpacesBucket string `json:"spaces_bucket,omitempty"`
	DocsBucket   string `json:"docs_bucket,omitempty"`
}

// EnvFlags holds non-identifying preference and official plugin flags.
type EnvFlags struct {
	AIProvider        string   `json:"ai_provider,omitempty"`
	PaperTheme        string   `json:"paper_theme,omitempty"`
	OfficialPlugins   []string `json:"official_plugins,omitempty"`
	CustomPluginCount int      `json:"custom_plugin_count,omitempty"`
}

// Report is the exact JSON object transmitted to the telemetry server.
type Report struct {
	SchemaVersion        int            `json:"schema_version"`
	ReportType           string         `json:"report_type"`
	InstallID            string         `json:"install_id"`
	InstallDate          string         `json:"install_date"`
	InstallKind          string         `json:"install_kind,omitempty"`
	Date                 string         `json:"date,omitempty"`
	AppVersion           string         `json:"app_version"`
	OS                   string         `json:"os"`
	OSVersion            string         `json:"os_version,omitempty"`
	Arch                 string         `json:"arch"`
	Locale               string         `json:"locale"`
	Launches             Launches       `json:"launches,omitzero"`
	ActiveDurationBucket string         `json:"active_duration_bucket,omitempty"`
	Scale                Scale          `json:"scale,omitzero"`
	EnvFlags             EnvFlags       `json:"env_flags,omitzero"`
	Features             map[string]int `json:"features,omitempty"`
}

// BatchPayload wraps up to MaxBatchReports reports in a single POST request.
type BatchPayload struct {
	Reports []Report `json:"reports"`
}

// EnvSnapshot captures current non-private workspace metadata for bucketing.
type EnvSnapshot struct {
	AppVersion        string
	Locale            string
	SpacesCount       int
	MaxSpaceDocs      int
	AIProvider        string
	PaperTheme        string
	OfficialPlugins   []string
	CustomPluginCount int
}

type dayBuffer struct {
	Date              string         `json:"date"`
	AppVersion        string         `json:"app_version"`
	OS                string         `json:"os"`
	OSVersion         string         `json:"os_version,omitempty"`
	Arch              string         `json:"arch"`
	Locale            string         `json:"locale"`
	Launches          Launches       `json:"launches,omitempty"`
	ActiveSeconds     int            `json:"active_seconds,omitempty"`
	Scale             Scale          `json:"scale,omitempty"`
	EnvFlags          EnvFlags       `json:"env_flags,omitempty"`
	Features          map[string]int `json:"features,omitempty"`
	LastUploadedAt    string         `json:"last_uploaded_at,omitempty"`
	UploadedSignature string         `json:"uploaded_signature,omitempty"`
}

type persistedState struct {
	Version         int         `json:"version"`
	InstallID       string      `json:"install_id"`
	InstallDate     string      `json:"install_date"`
	InstallKind     string      `json:"install_kind"`
	FirstLaunchSent bool        `json:"first_launch_sent,omitempty"`
	CurrentDay      *dayBuffer  `json:"current_day,omitempty"`
	PendingDays     []dayBuffer `json:"pending_days,omitempty"`
}

// Options configures a Recorder instance.
type Options struct {
	ConfigDir     string
	AppVersion    string
	Locale        string
	Enabled       bool
	Endpoint      string // optional override; empty falls back to ARCMD_TELEMETRY_URL / DefaultEndpoint
	Client        *http.Client
	NowFn         func() time.Time
	AllowInTests  bool // false by default so `go test` never makes outbound network requests
	ExistingState bool // true if spaces.json existed prior to first telemetry init -> install_kind = "upgrade"
}

// Recorder buffers anonymous usage counters locally in telemetry.json and
// flushes aggregated reports to the configured telemetry endpoint.
type Recorder struct {
	mu           sync.Mutex
	path         string
	appVersion   string
	locale       string
	osName       string
	osVersion    string
	arch         string
	enabled      bool
	endpoint     string
	client       *http.Client
	nowFn        func() time.Time
	allowInTests bool

	state persistedState
	dirty bool
}

// Open initializes or loads <ConfigDir>/telemetry.json.
func Open(opts Options) *Recorder {
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: uploadTimeout}
	}
	locale := normalizeLocale(opts.Locale)
	r := &Recorder{
		path:         filepath.Join(opts.ConfigDir, "telemetry.json"),
		appVersion:   strings.TrimPrefix(strings.TrimSpace(opts.AppVersion), "v"),
		locale:       locale,
		osName:       runtime.GOOS,
		osVersion:    detectOSVersion(),
		arch:         runtime.GOARCH,
		enabled:      opts.Enabled,
		endpoint:     strings.TrimSpace(opts.Endpoint),
		client:       client,
		nowFn:        nowFn,
		allowInTests: opts.AllowInTests,
	}
	if r.appVersion == "" {
		r.appVersion = "0.0.0"
	}

	if err := r.loadLocked(); err != nil {
		kind := InstallKindFresh
		if opts.ExistingState {
			kind = InstallKindUpgrade
		}
		r.state = persistedState{
			Version:     stateVersion,
			InstallID:   newUUIDv4(),
			InstallDate: r.todayLocked(),
			InstallKind: kind,
		}
		r.dirty = true
		if r.enabled && !EnvDisabled() && opts.ConfigDir != "" {
			_ = r.saveLocked()
		}
	} else {
		r.rolloverLocked()
	}
	return r
}

// Endpoint returns the effective ingestion URL, or "" if none is configured.
func (r *Recorder) Endpoint() string {
	r.mu.Lock()
	ep := r.endpoint
	r.mu.Unlock()
	if ep != "" {
		return ep
	}
	if envURL := strings.TrimSpace(os.Getenv("ARCMD_TELEMETRY_URL")); envURL != "" {
		return envURL
	}
	// Do not pollute production telemetry when developing with an isolated
	// ARCMD_HOME directory unless ARCMD_TELEMETRY_URL is explicitly provided.
	if strings.TrimSpace(os.Getenv("ARCMD_HOME")) != "" {
		return ""
	}
	return strings.TrimSpace(DefaultEndpoint)
}

// Enabled reports whether telemetry recording & uploading are currently active.
func (r *Recorder) Enabled() bool {
	if r == nil || EnvDisabled() {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.enabled
}

// FirstLaunchSent reports whether the initial install report has already been sent.
func (r *Recorder) FirstLaunchSent() bool {
	if r == nil {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state.FirstLaunchSent
}

// InstallKind returns "fresh" or "upgrade".
func (r *Recorder) InstallKind() string {
	if r == nil {
		return InstallKindFresh
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state.InstallKind
}

// SetEnabled toggles telemetry on or off. Disabling immediately clears all
// unsent local counters and queued daily reports from memory and disk.
func (r *Recorder) SetEnabled(on bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.enabled = on
	if !on {
		r.state.CurrentDay = nil
		r.state.PendingDays = nil
		r.dirty = true
		_ = r.saveLocked()
		return
	}
	if r.state.InstallID == "" {
		r.state.Version = stateVersion
		r.state.InstallID = newUUIDv4()
		r.state.InstallDate = r.todayLocked()
		if r.state.InstallKind == "" {
			r.state.InstallKind = InstallKindFresh
		}
	}
	r.dirty = true
	_ = r.saveLocked()
}

// RecordLaunch increments the launch counter for "gui", "cli", or "mcp".
func (r *Recorder) RecordLaunch(mode string) {
	if r == nil || EnvDisabled() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return
	}
	d := r.ensureCurrentDayLocked()
	switch mode {
	case "gui":
		d.Launches.GUI++
	case "cli":
		d.Launches.CLI++
	case "mcp":
		d.Launches.MCP++
	default:
		return
	}
	r.dirty = true
}

// Inc increments a whitelisted feature counter for the current day.
func (r *Recorder) Inc(feature string) {
	if r == nil || EnvDisabled() || !validFeatures[feature] {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return
	}
	d := r.ensureCurrentDayLocked()
	if d.Features == nil {
		d.Features = make(map[string]int)
	}
	d.Features[feature]++
	r.dirty = true
}

// AddActiveDuration adds active foreground time (bucketed on export, never sent raw).
func (r *Recorder) AddActiveDuration(dur time.Duration) {
	if r == nil || EnvDisabled() || dur <= 0 {
		return
	}
	sec := int(dur.Seconds())
	if sec <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return
	}
	d := r.ensureCurrentDayLocked()
	d.ActiveSeconds += sec
	r.dirty = true
}

// UpdateSnapshot updates non-identifying environment and coarse scale buckets.
func (r *Recorder) UpdateSnapshot(snap EnvSnapshot) {
	if r == nil || EnvDisabled() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return
	}
	if snap.AppVersion != "" {
		r.appVersion = strings.TrimPrefix(strings.TrimSpace(snap.AppVersion), "v")
	}
	if snap.Locale != "" {
		r.locale = normalizeLocale(snap.Locale)
	}
	d := r.ensureCurrentDayLocked()
	d.AppVersion = r.appVersion
	d.Locale = r.locale
	d.Scale = Scale{
		SpacesBucket: bucketSpaces(snap.SpacesCount),
		DocsBucket:   bucketDocs(snap.MaxSpaceDocs),
	}
	d.EnvFlags = EnvFlags{
		AIProvider:        normalizeAIProvider(snap.AIProvider),
		PaperTheme:        normalizePaperTheme(snap.PaperTheme),
		OfficialPlugins:   filterOfficialPlugins(snap.OfficialPlugins),
		CustomPluginCount: max(0, min(snap.CustomPluginCount, 100)),
	}
	r.dirty = true
}

// Save flushes dirty in-memory state to telemetry.json atomically.
func (r *Recorder) Save() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.dirty {
		return nil
	}
	return r.saveLocked()
}

// PreviewReports builds the exact list of reports pending or ready to send.
func (r *Recorder) PreviewReports() []Report {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled || EnvDisabled() {
		return nil
	}
	r.rolloverLocked()
	var out []Report
	if !r.state.FirstLaunchSent {
		out = append(out, r.buildFirstLaunchLocked())
	}
	for _, p := range r.state.PendingDays {
		out = append(out, r.buildDailyReportLocked(&p))
	}
	if r.state.CurrentDay != nil {
		out = append(out, r.buildDailyReportLocked(r.state.CurrentDay))
	} else if len(out) == 0 {
		// Show a live sample of today's empty structure so users always see exact fields.
		sample := r.newDayBufferLocked(r.todayLocked())
		out = append(out, r.buildDailyReportLocked(&sample))
	}
	return out
}

// PreviewJSON returns pretty-printed JSON of the exact telemetry payload for transparency UI.
func (r *Recorder) PreviewJSON() string {
	if r == nil {
		return "{}"
	}
	if !r.Enabled() {
		return "{\n  \"status\": \"disabled\",\n  \"reports\": []\n}"
	}
	reports := r.PreviewReports()
	var data []byte
	var err error
	if len(reports) == 1 {
		data, err = json.MarshalIndent(reports[0], "", "  ")
	} else {
		data, err = json.MarshalIndent(BatchPayload{Reports: reports}, "", "  ")
	}
	if err != nil {
		return "{}"
	}
	return string(data)
}

// FlushFirstLaunch transmits the one-time first_launch report if enabled and not yet sent.
func (r *Recorder) FlushFirstLaunch(ctx context.Context) error {
	if r == nil || !r.canTransmit() {
		return nil
	}
	r.mu.Lock()
	if r.state.FirstLaunchSent {
		r.mu.Unlock()
		return nil
	}
	rep := r.buildFirstLaunchLocked()
	r.mu.Unlock()

	if err := r.postReports(ctx, []Report{rep}); err != nil {
		return err
	}

	r.mu.Lock()
	r.state.FirstLaunchSent = true
	r.dirty = true
	_ = r.saveLocked()
	r.mu.Unlock()
	return nil
}

// Flush transmits any pending first_launch (if includeFirstLaunch is true),
// all sealed historical daily reports, and optionally today's summary when changed.
func (r *Recorder) Flush(ctx context.Context, includeFirstLaunch, includeToday bool) error {
	if r == nil || !r.canTransmit() {
		return nil
	}

	r.mu.Lock()
	r.rolloverLocked()

	var batch []Report
	sendingFirst := false
	if includeFirstLaunch && !r.state.FirstLaunchSent {
		batch = append(batch, r.buildFirstLaunchLocked())
		sendingFirst = true
	}

	pendingCount := len(r.state.PendingDays)
	if pendingCount > MaxBatchReports-len(batch) {
		pendingCount = MaxBatchReports - len(batch)
	}
	for i := 0; i < pendingCount; i++ {
		batch = append(batch, r.buildDailyReportLocked(&r.state.PendingDays[i]))
	}

	sendingToday := false
	todaySig := ""
	if includeToday && r.state.CurrentDay != nil && len(batch) < MaxBatchReports {
		rep := r.buildDailyReportLocked(r.state.CurrentDay)
		if hasDailyActivity(rep) {
			sig := reportSignature(rep)
			if sig != r.state.CurrentDay.UploadedSignature {
				batch = append(batch, rep)
				sendingToday = true
				todaySig = sig
			}
		}
	}
	r.mu.Unlock()

	if len(batch) == 0 {
		return nil
	}

	if err := r.postReports(ctx, batch); err != nil {
		return err
	}

	r.mu.Lock()
	if sendingFirst {
		r.state.FirstLaunchSent = true
	}
	if pendingCount > 0 && pendingCount <= len(r.state.PendingDays) {
		r.state.PendingDays = append([]dayBuffer(nil), r.state.PendingDays[pendingCount:]...)
	}
	if sendingToday && r.state.CurrentDay != nil {
		r.state.CurrentDay.LastUploadedAt = r.nowFn().UTC().Format(time.RFC3339)
		r.state.CurrentDay.UploadedSignature = todaySig
	}
	r.dirty = true
	_ = r.saveLocked()
	r.mu.Unlock()
	return nil
}

// QuickRecordCLI is a lightweight helper for short-lived CLI/MCP invocations:
// it opens telemetry.json (if enabled), records the launch and optional feature,
// saves atomically, and returns immediately without performing network I/O.
func QuickRecordCLI(configDir, appVersion, locale string, enabled bool, launchMode, feature string) {
	if configDir == "" || !enabled || EnvDisabled() {
		return
	}
	_, err := os.Stat(filepath.Join(configDir, "spaces.json"))
	rec := Open(Options{
		ConfigDir:     configDir,
		AppVersion:    appVersion,
		Locale:        locale,
		Enabled:       true,
		ExistingState: err == nil,
	})
	if launchMode != "" {
		rec.RecordLaunch(launchMode)
	}
	if feature != "" {
		rec.Inc(feature)
	}
	_ = rec.Save()
}

func (r *Recorder) canTransmit() bool {
	if !r.Enabled() {
		return false
	}
	if !r.allowInTests && isRunningUnderGoTest() {
		return false
	}
	return r.Endpoint() != ""
}

func (r *Recorder) postReports(ctx context.Context, reports []Report) error {
	endpoint := r.Endpoint()
	if endpoint == "" {
		return nil
	}
	payload, err := json.Marshal(BatchPayload{Reports: reports})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ArcMD-Telemetry/1")

	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telemetry upload status %d", resp.StatusCode)
	}
	return nil
}

func (r *Recorder) loadLocked() error {
	if r.path == "" {
		return errors.New("empty config path")
	}
	data, err := os.ReadFile(r.path)
	if err != nil {
		return err
	}
	var st persistedState
	if err := json.Unmarshal(data, &st); err != nil {
		return err
	}
	if st.InstallID == "" || st.InstallDate == "" {
		return errors.New("incomplete telemetry state")
	}
	if st.InstallKind != InstallKindFresh && st.InstallKind != InstallKindUpgrade {
		st.InstallKind = InstallKindFresh
	}
	r.state = st
	return nil
}

func (r *Recorder) saveLocked() error {
	if r.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r.state, "", "  ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(r.path, append(data, '\n'), 0o600); err != nil {
		return err
	}
	r.dirty = false
	return nil
}

func (r *Recorder) todayLocked() string {
	return r.nowFn().Format("2006-01-02")
}

func (r *Recorder) newDayBufferLocked(date string) dayBuffer {
	return dayBuffer{
		Date:       date,
		AppVersion: r.appVersion,
		OS:         r.osName,
		OSVersion:  r.osVersion,
		Arch:       r.arch,
		Locale:     r.locale,
		Scale:      Scale{SpacesBucket: "1", DocsBucket: "<20"},
		EnvFlags:   EnvFlags{AIProvider: "none", PaperTheme: "auto"},
	}
}

func (r *Recorder) rolloverLocked() {
	today := r.todayLocked()
	if r.state.CurrentDay != nil && r.state.CurrentDay.Date != today {
		prev := *r.state.CurrentDay
		if hasDailyActivity(r.buildDailyReportLocked(&prev)) {
			r.appendPendingLocked(prev)
		}
		r.state.CurrentDay = nil
		r.dirty = true
	}
	if len(r.state.PendingDays) > MaxPendingDays {
		r.state.PendingDays = append([]dayBuffer(nil), r.state.PendingDays[len(r.state.PendingDays)-MaxPendingDays:]...)
		r.dirty = true
	}
}

func (r *Recorder) appendPendingLocked(day dayBuffer) {
	for i := range r.state.PendingDays {
		if r.state.PendingDays[i].Date == day.Date {
			r.state.PendingDays[i] = day
			return
		}
	}
	r.state.PendingDays = append(r.state.PendingDays, day)
	if len(r.state.PendingDays) > MaxPendingDays {
		r.state.PendingDays = append([]dayBuffer(nil), r.state.PendingDays[len(r.state.PendingDays)-MaxPendingDays:]...)
	}
}

func (r *Recorder) ensureCurrentDayLocked() *dayBuffer {
	r.rolloverLocked()
	if r.state.CurrentDay == nil {
		d := r.newDayBufferLocked(r.todayLocked())
		r.state.CurrentDay = &d
		r.dirty = true
	}
	return r.state.CurrentDay
}

func (r *Recorder) buildFirstLaunchLocked() Report {
	return Report{
		SchemaVersion: CurrentSchemaVersion,
		ReportType:    ReportTypeFirstLaunch,
		InstallID:     r.state.InstallID,
		InstallDate:   r.state.InstallDate,
		InstallKind:   r.state.InstallKind,
		AppVersion:    r.appVersion,
		OS:            r.osName,
		OSVersion:     r.osVersion,
		Arch:          r.arch,
		Locale:        r.locale,
	}
}

func (r *Recorder) buildDailyReportLocked(d *dayBuffer) Report {
	var feats map[string]int
	if len(d.Features) > 0 {
		feats = make(map[string]int, len(d.Features))
		for k, v := range d.Features {
			if validFeatures[k] && v > 0 {
				feats[k] = v
			}
		}
		if len(feats) == 0 {
			feats = nil
		}
	}
	ver := d.AppVersion
	if ver == "" {
		ver = r.appVersion
	}
	loc := d.Locale
	if loc == "" {
		loc = r.locale
	}
	scale := d.Scale
	if scale.SpacesBucket == "" {
		scale.SpacesBucket = "1"
	}
	if scale.DocsBucket == "" {
		scale.DocsBucket = "<20"
	}
	flags := d.EnvFlags
	if flags.AIProvider == "" {
		flags.AIProvider = "none"
	}
	if flags.PaperTheme == "" {
		flags.PaperTheme = "auto"
	}
	return Report{
		SchemaVersion:        CurrentSchemaVersion,
		ReportType:           ReportTypeDailySummary,
		InstallID:            r.state.InstallID,
		InstallDate:          r.state.InstallDate,
		InstallKind:          r.state.InstallKind,
		Date:                 d.Date,
		AppVersion:           ver,
		OS:                   r.osName,
		OSVersion:            r.osVersion,
		Arch:                 r.arch,
		Locale:               loc,
		Launches:             d.Launches,
		ActiveDurationBucket: bucketDuration(d.ActiveSeconds),
		Scale:                scale,
		EnvFlags:             flags,
		Features:             feats,
	}
}

func hasDailyActivity(rep Report) bool {
	return rep.Launches.GUI > 0 || rep.Launches.CLI > 0 || rep.Launches.MCP > 0 || len(rep.Features) > 0
}

func reportSignature(rep Report) string {
	b, _ := json.Marshal(rep)
	return string(b)
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func bucketDuration(seconds int) string {
	switch {
	case seconds < 5*60:
		return "<5m"
	case seconds < 30*60:
		return "5-30m"
	case seconds < 120*60:
		return "30-120m"
	default:
		return "120m+"
	}
}

func bucketSpaces(n int) string {
	switch {
	case n <= 1:
		return "1"
	case n <= 3:
		return "2-3"
	case n <= 10:
		return "4-10"
	default:
		return "10+"
	}
}

func bucketDocs(n int) string {
	switch {
	case n < 20:
		return "<20"
	case n < 100:
		return "20-100"
	case n < 500:
		return "100-500"
	case n < 2000:
		return "500-2000"
	default:
		return "2000+"
	}
}

func normalizeLocale(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "zh-Hans", "zh-Hant", "en":
		return s
	}
	low := strings.ToLower(s)
	switch {
	case strings.HasPrefix(low, "zh-hant"), strings.HasPrefix(low, "zh-tw"), strings.HasPrefix(low, "zh-hk"), strings.HasPrefix(low, "zh-mo"):
		return "zh-Hant"
	case strings.HasPrefix(low, "zh"):
		return "zh-Hans"
	case strings.HasPrefix(low, "en"):
		return "en"
	default:
		return "other"
	}
}

func normalizeAIProvider(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "" {
		return "none"
	}
	if aiProviderRE.MatchString(p) {
		return p
	}
	return "custom"
}

func normalizePaperTheme(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "light":
		return "light"
	case "dark":
		return "dark"
	default:
		return "auto"
	}
}

func filterOfficialPlugins(ids []string) []string {
	var out []string
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if officialPluginRE.MatchString(id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func detectOSVersion() string {
	if runtime.GOOS == "linux" {
		if os.Getenv("WAYLAND_DISPLAY") != "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland") {
			return "wayland"
		}
		if os.Getenv("DISPLAY") != "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "x11") {
			return "x11"
		}
	}
	return ""
}

func isRunningUnderGoTest() bool {
	return flag.Lookup("test.v") != nil
}
