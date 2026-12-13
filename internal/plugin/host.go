package plugin

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// MaxFrameBytes bounds a framed request or response exchanged across the WASM boundary.
const MaxFrameBytes = 64<<20 + 1<<20

// Host runs plugins of one Runtime.
type Host interface {
	Runtime() Runtime
	// Start loads an installed plugin. The host enforces the manifest's
	// permissions on every call the plugin makes back into ArcMD.
	Start(ctx context.Context, p *Installed) (Instance, error)
}

// Instance is a running plugin.
type Instance interface {
	// Invoke runs one of the plugin's commands, or renders one of its
	// panels (Request.Panel), and returns what ArcMD should do.
	Invoke(ctx context.Context, req Request) (*Response, error)
	Close() error
}

// Request is what ArcMD tells a plugin when invoking it. Fields the
// plugin's permissions do not cover are left empty.
type Request struct {
	Command     string         `json:"command,omitempty"`
	Panel       string         `json:"panel,omitempty"`
	Args        map[string]any `json:"args,omitempty"`
	ActiveSpace string         `json:"activeSpace,omitempty"`
	// Document is the open document: its path in the space and its text
	// (document:read).
	Document *DocumentContext `json:"document,omitempty"`
}

// DocumentContext is the open document as a plugin sees it.
type DocumentContext struct {
	Path string `json:"path"`
	// Text is the open document serialized for external consumption (exported
	// Markdown for rich-text documents).
	Text string `json:"text"`
	// Selection is a half-open [Start, End) span in UTF-16 code units of the
	// editor's plain text; Start == End is the caret. Because Text carries
	// Markdown syntax, Selection offsets do not index into Text.
	Selection Range `json:"selection"`
	// SelectionText is the plain text slice covered by Selection, or empty when
	// the selection is collapsed or the open document has no rich-text editor.
	SelectionText string `json:"selectionText,omitempty"`
}

// Range is a half-open [Start, End) span in UTF-16 code units of the editor's
// plain text.
type Range struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Response is what a plugin asks ArcMD to do.
type Response struct {
	// Edits change the open document (document:write), as one undo step.
	Edits []Edit `json:"edits,omitempty"`
	// Markdown is shown in the panel invoked, or in a sheet for a command.
	Markdown string `json:"markdown,omitempty"`
	// Toast is a short message to show.
	Toast string `json:"toast,omitempty"`
	// Status is an optional short status line surfaced on the plugin card.
	Status string `json:"status,omitempty"`
	// Data carries optional structured payload returned to command callers.
	Data map[string]any `json:"data,omitempty"`
}

// Edit replaces Range of the open document with Text.
type Edit struct {
	Range Range  `json:"range"`
	Text  string `json:"text"`
}

// SpaceThemeInfo captures a space's visual theme for cross-device sync plugins.
type SpaceThemeInfo struct {
	Colors       []string `json:"colors,omitempty"`
	Intensity    float64  `json:"intensity,omitempty"`
	Noise        float64  `json:"noise,omitempty"`
	Appearance   string   `json:"appearance,omitempty"`
	TimeGradient bool     `json:"timeGradient,omitempty"`
}

// SpaceInfo describes a space exposed to plugins with space:read.
type SpaceInfo struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Icon            string          `json:"icon,omitempty"`
	Symbol          string          `json:"symbol,omitempty"`
	Color           string          `json:"color,omitempty"`
	Theme           *SpaceThemeInfo `json:"theme,omitempty"`
	AttachmentsDir  string          `json:"attachmentsDir,omitempty"`
	PerDocAssets    bool            `json:"perDocAssets,omitempty"`
	DocSubdirAssets bool            `json:"docSubdirAssets,omitempty"`
	AssetsDirName   string          `json:"assetsDirName,omitempty"`
}

// SpaceFileEntry describes a syncable file in a space.
type SpaceFileEntry struct {
	Path            string `json:"path"`
	Size            int64  `json:"size"`
	ModTimeUnixNano int64  `json:"modTimeUnixNano"`
	Dirty           bool   `json:"dirty,omitempty"`
}

// SpaceFileMeta describes a space file read or written through the host.
type SpaceFileMeta struct {
	Path            string `json:"path"`
	Size            int64  `json:"size"`
	ModTimeUnixNano int64  `json:"modTimeUnixNano"`
	SHA256          string `json:"sha256,omitempty"`
	Dirty           bool   `json:"dirty,omitempty"`
}

// SpaceFileKey identifies a space and a slash-separated relative path inside it.
type SpaceFileKey struct {
	SpaceID string
	Path    string
}

// SpaceService mediates sandboxed space file access on behalf of a plugin invocation.
type SpaceService interface {
	ListSpaces() []SpaceInfo
	ListFiles(spaceID string) ([]SpaceFileEntry, error)
	ReadFile(spaceID, rel string) ([]byte, SpaceFileMeta, error)
	WriteFile(spaceID, rel string, data []byte, expectedSHA256 string, modTimeUnixNano int64) (SpaceFileMeta, error)
	WriteConflict(spaceID, rel string, data []byte) (SpaceFileMeta, error)
	DeleteFile(spaceID, rel, expectedSHA256 string) error
	Touched() []SpaceFileKey
}

// SecretReader reads plugin-scoped credentials without exposing other secrets.
type SecretReader interface {
	Get(key string) ([]byte, error)
}

// HostConfig provides sandboxed host capabilities to WASMHost.
type HostConfig struct {
	DataDir    string
	Config     *ConfigStore
	Secrets    SecretReader
	HTTPClient func() *http.Client
	Spaces     func(context.Context) SpaceService
}

// HostRequest is the JSON header of a guest-to-host ABI call.
type HostRequest struct {
	Op                string            `json:"op"`
	Key               string            `json:"key,omitempty"`
	SpaceID           string            `json:"spaceId,omitempty"`
	Path              string            `json:"path,omitempty"`
	ExpectedSHA256    string            `json:"expectedSha256,omitempty"`
	ModTimeUnixNano   int64             `json:"modTimeUnixNano,omitempty"`
	Method            string            `json:"method,omitempty"`
	URL               string            `json:"url,omitempty"`
	Headers           map[string]string `json:"headers,omitempty"`
	AllowInsecureHTTP bool              `json:"allowInsecureHttp,omitempty"`
	NoRedirect        bool              `json:"noRedirect,omitempty"`
}

// HostReply is the JSON header of a host-to-guest ABI response.
type HostReply struct {
	OK      bool              `json:"ok"`
	Error   string            `json:"error,omitempty"`
	Code    string            `json:"code,omitempty"`
	Status  int               `json:"status,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Value   string            `json:"value,omitempty"`
	Config  map[string]any    `json:"config,omitempty"`
	Spaces  []SpaceInfo       `json:"spaces,omitempty"`
	Files   []SpaceFileEntry  `json:"files,omitempty"`
	File    *SpaceFileMeta    `json:"file,omitempty"`
	Deleted bool              `json:"deleted,omitempty"`
}

// Common HostReply error codes returned to plugins.
const (
	CodePermissionDenied = "permission_denied"
	CodeNotFound         = "not_found"
	CodeConflict         = "conflict"
	CodeDirty            = "dirty"
	CodeInvalidArgument  = "invalid_argument"
	CodeNetworkError     = "network_error"
	CodeInternal         = "internal"
)

type spaceCtxKey struct{}

// WithSpaceService attaches a per-invocation SpaceService to ctx.
func WithSpaceService(ctx context.Context, svc SpaceService) context.Context {
	return context.WithValue(ctx, spaceCtxKey{}, svc)
}

// SpaceServiceFromContext returns the SpaceService attached to ctx, or nil.
func SpaceServiceFromContext(ctx context.Context) SpaceService {
	if svc, ok := ctx.Value(spaceCtxKey{}).(SpaceService); ok {
		return svc
	}
	return nil
}

// EncodeFrame packs a JSON header and optional binary payload into a length-prefixed frame.
func EncodeFrame(header any, body []byte) ([]byte, error) {
	hdr, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	total := 4 + len(hdr) + len(body)
	if total > MaxFrameBytes {
		return nil, fmt.Errorf("plugin: frame size %d exceeds %d", total, MaxFrameBytes)
	}
	out := make([]byte, total)
	binary.BigEndian.PutUint32(out[:4], uint32(len(hdr)))
	copy(out[4:], hdr)
	copy(out[4+len(hdr):], body)
	return out, nil
}

// DecodeFrame unpacks a length-prefixed frame into headerOut and binary body slice.
func DecodeFrame(frame []byte, headerOut any) ([]byte, error) {
	if len(frame) < 4 {
		return nil, errors.New("plugin: truncated frame header")
	}
	hdrLen := int(binary.BigEndian.Uint32(frame[:4]))
	if hdrLen < 0 || hdrLen > len(frame)-4 {
		return nil, errors.New("plugin: invalid frame header length")
	}
	if err := json.Unmarshal(frame[4:4+hdrLen], headerOut); err != nil {
		return nil, err
	}
	return frame[4+hdrLen:], nil
}

// StateBatchEntry is one key/value item inside a state.set_batch request.
type StateBatchEntry struct {
	Key string `json:"key"`
}

const maxBatchItems = 256

// EncodeBatch packs multiple binary frames into a single length-prefixed blob.
func EncodeBatch(items [][]byte) ([]byte, error) {
	if len(items) > maxBatchItems {
		return nil, fmt.Errorf("plugin: invalid batch count %d", len(items))
	}
	total := 4
	for _, it := range items {
		if len(it) > MaxFrameBytes-total-4 {
			return nil, fmt.Errorf("plugin: batch exceeds %d bytes", MaxFrameBytes)
		}
		total += 4 + len(it)
	}
	out := make([]byte, total)
	binary.BigEndian.PutUint32(out[:4], uint32(len(items)))
	off := 4
	for _, it := range items {
		binary.BigEndian.PutUint32(out[off:off+4], uint32(len(it)))
		off += 4
		copy(out[off:off+len(it)], it)
		off += len(it)
	}
	return out, nil
}

// DecodeBatch unpacks a length-prefixed batch blob produced by EncodeBatch.
func DecodeBatch(blob []byte) ([][]byte, error) {
	if len(blob) > MaxFrameBytes {
		return nil, fmt.Errorf("plugin: batch exceeds %d bytes", MaxFrameBytes)
	}
	if len(blob) < 4 {
		return nil, errors.New("plugin: truncated batch header")
	}
	count := int(binary.BigEndian.Uint32(blob[:4]))
	if count < 0 || count > maxBatchItems {
		return nil, fmt.Errorf("plugin: invalid batch count %d", count)
	}
	items := make([][]byte, count)
	off := 4
	for i := 0; i < count; i++ {
		if off+4 > len(blob) {
			return nil, errors.New("plugin: truncated batch item length")
		}
		n := int(binary.BigEndian.Uint32(blob[off : off+4]))
		off += 4
		if n < 0 || n > len(blob)-off {
			return nil, errors.New("plugin: invalid batch item length")
		}
		items[i] = blob[off : off+n]
		off += n
	}
	if off != len(blob) {
		return nil, errors.New("plugin: trailing bytes in batch")
	}
	return items, nil
}
