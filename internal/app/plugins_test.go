package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/egoist/mygo/ui"
)

const testCloudSyncManifestJSON = `{
  "id": "dev.arcmd.cloud-sync",
  "name": "云端同步",
  "version": "0.1.0",
  "description": "通过 S3（兼容 R2 / OSS / COS / MinIO）或 WebDAV（坚果云 / Nextcloud / Alist）双向增量同步空间文档与附件。",
  "author": "ArcMD",
  "homepage": "https://github.com/Ciao1019/arcmd-plugins",
  "license": "MIT",
  "icon": "cloud",
  "engine": "0.2.3",
  "runtime": "wasm",
  "main": "plugin.wasm",
  "permissions": ["space:read", "space:write", "network", "secrets", "ui:panel"],
  "contributes": {
    "commands": [
      {"id": "sync-now", "title": "云端同步：立即同步", "primary": true, "inSettings": true},
      {"id": "test-connection", "title": "云端同步：测试连接", "inSettings": true},
      {"id": "sync-status", "title": "云端同步：查看同步记录"}
    ],
    "panels": [
      {"id": "status", "title": "云端同步", "icon": "☁"}
    ],
    "settings": [
      {"id": "provider", "title": "同步方式", "group": "连接设置", "type": "segmented", "default": "s3", "options": [{"value": "s3", "label": "S3 对象存储"}, {"value": "webdav", "label": "WebDAV"}]},
      {"id": "s3Endpoint", "title": "Endpoint", "description": "S3 兼容服务地址", "group": "连接设置", "type": "string", "placeholder": "https://...r2.cloudflarestorage.com", "when": {"field": "provider", "equals": "s3"}, "presets": [{"name": "Cloudflare R2", "values": {"s3Endpoint": "https://<accountid>.r2.cloudflarestorage.com", "s3Region": "auto", "s3PathStyle": false}}, {"name": "AWS S3", "values": {"s3Endpoint": "https://s3.us-east-1.amazonaws.com", "s3Region": "us-east-1", "s3PathStyle": false}}]},
      {"id": "s3Region", "title": "Region", "group": "连接设置", "type": "string", "default": "auto", "when": {"field": "provider", "equals": "s3"}},
      {"id": "s3Bucket", "title": "Bucket", "group": "连接设置", "type": "string", "when": {"field": "provider", "equals": "s3"}},
      {"id": "s3AccessKey", "title": "Access Key ID", "group": "连接设置", "type": "string", "when": {"field": "provider", "equals": "s3"}},
      {"id": "s3SecretKey", "title": "Secret Access Key", "description": "保存在本机凭据目录，不进空间文件夹", "group": "连接设置", "type": "secret", "when": {"field": "provider", "equals": "s3"}},
      {"id": "s3Prefix", "title": "远端目录前缀", "group": "连接设置", "type": "string", "default": "ArcMD", "when": {"field": "provider", "equals": "s3"}},
      {"id": "s3PathStyle", "title": "使用 Path-Style 路径模式", "group": "连接设置", "type": "bool", "default": false, "when": {"field": "provider", "equals": "s3"}},
      {"id": "webdavURL", "title": "服务器地址", "description": "WebDAV 服务根地址", "group": "连接设置", "type": "string", "when": {"field": "provider", "equals": "webdav"}, "presets": [{"name": "坚果云", "values": {"webdavURL": "https://dav.jianguoyun.com/dav/"}}]},
      {"id": "webdavUsername", "title": "用户名", "group": "连接设置", "type": "string", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "webdavPassword", "title": "密码 / 应用密码", "description": "坚果云请在网页端生成应用专用密码；保存在本机凭据目录", "group": "连接设置", "type": "secret", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "webdavRoot", "title": "远端目录", "group": "连接设置", "type": "string", "default": "ArcMD", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "spaces", "title": "选择要同步的空间", "description": "每个勾选的空间会同步到远端前缀下各自名称的目录，跳过本地版本历史快照。", "group": "同步空间", "type": "spaces"},
      {"id": "autoSync", "title": "定时自动同步", "description": "每隔一段时间在后台自动双向增量同步。", "group": "自动同步", "type": "bool", "default": false},
      {"id": "intervalMinutes", "title": "同步间隔", "group": "自动同步", "type": "segmented", "default": "15", "options": [{"value": "5", "label": "5 分钟"}, {"value": "15", "label": "15 分钟"}, {"value": "30", "label": "30 分钟"}, {"value": "60", "label": "60 分钟"}], "when": {"field": "autoSync", "equals": true}},
      {"id": "syncOnSave", "title": "保存文档后自动同步", "description": "保存已勾选空间的文档 15 秒后自动增量同步。", "group": "自动同步", "type": "bool", "default": true},
      {"id": "allowInsecureHTTP", "title": "允许非加密 HTTP", "group": "自动同步", "type": "bool", "default": false}
    ]
  }
}`

func buildMockPluginZip(t *testing.T, manifestJSON string) (*plugin.Manifest, []byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string][]byte{
		plugin.ManifestFile: []byte(manifestJSON),
		"plugin.wasm":       {0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00},
	}
	for name, data := range files {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Unix(0, 0).UTC()}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	man, shaHex, err := plugin.InspectArchive(raw)
	if err != nil {
		t.Fatal(err)
	}
	return man, raw, shaHex
}

func newMockPluginRegistry(t *testing.T, overrideSHA string, manifestJSONs ...string) *httptest.Server {
	t.Helper()
	zips := map[string][]byte{}
	var listings []plugin.Listing
	var srv *httptest.Server

	type pkgEntry struct {
		man  *plugin.Manifest
		name string
		sha  string
	}
	var entries []pkgEntry
	for _, mj := range manifestJSONs {
		man, zipBytes, shaHex := buildMockPluginZip(t, mj)
		if overrideSHA != "" {
			shaHex = overrideSHA
		}
		name := fmt.Sprintf("/%s-%s.zip", man.ID, man.Version)
		zips[name] = zipBytes
		entries = append(entries, pkgEntry{man: man, name: name, sha: shaHex})
	}

	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.json" {
			listings = listings[:0]
			for _, e := range entries {
				listings = append(listings, plugin.Listing{
					ID:          e.man.ID,
					Name:        e.man.Name,
					Version:     e.man.Version,
					Description: e.man.Description,
					Author:      e.man.Author,
					Homepage:    e.man.Homepage,
					Icon:        e.man.Icon,
					Permissions: e.man.Permissions,
					Download:    srv.URL + e.name,
					SHA256:      e.sha,
				})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(plugin.Index{Version: 1, Plugins: listings})
			return
		}
		if data, ok := zips[r.URL.Path]; ok {
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

type mockCloudSyncInstance struct {
	app *App
	p   *plugin.Installed
}

func (m *mockCloudSyncInstance) Close() error { return nil }

func (m *mockCloudSyncInstance) Invoke(ctx context.Context, req plugin.Request) (*plugin.Response, error) {
	switch req.Command {
	case "test-connection":
		return &plugin.Response{Status: "WebDAV 连接成功。", Toast: "WebDAV 连接成功。"}, nil
	case "sync-status":
		return &plugin.Response{Markdown: "# 云端同步记录\n\n最近同步成功。\n"}, nil
	case "sync-now":
		return m.syncNow(ctx)
	default:
		return nil, fmt.Errorf("unknown command %q", req.Command)
	}
}

func (m *mockCloudSyncInstance) davReq(method, rawURL, user, pass string, depth string, body []byte) (int, http.Header, []byte, error) {
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
		return 0, nil, nil, err
	}
	req.SetBasicAuth(user, pass)
	if depth != "" {
		req.Header.Set("Depth", depth)
	}
	client := m.app.pluginsUI.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, data, err
}

func (m *mockCloudSyncInstance) ensureDAVDir(rootURL, relDir, user, pass string) error {
	cur := strings.TrimRight(rootURL, "/")
	for _, seg := range strings.Split(strings.Trim(relDir, "/"), "/") {
		if seg == "" {
			continue
		}
		cur += "/" + url.PathEscape(seg)
		code, _, _, err := m.davReq("MKCOL", cur+"/", user, pass, "", nil)
		if err != nil {
			return err
		}
		if code >= 400 && code != http.StatusConflict && code != http.StatusMethodNotAllowed {
			return fmt.Errorf("MKCOL %s returned %d", cur, code)
		}
	}
	return nil
}

type mockDAVMeta struct {
	ETag    string
	Size    int64
	ModUnix int64
}

func (m *mockCloudSyncInstance) listDAVFiles(spaceURL, user, pass string) (map[string]mockDAVMeta, error) {
	baseParsed, err := url.Parse(spaceURL)
	if err != nil {
		return nil, err
	}
	basePath := strings.TrimRight(baseParsed.Path, "/")
	files := map[string]mockDAVMeta{}
	queue := []string{""}

	type davRespXML struct {
		Responses []struct {
			Href     string `xml:"href"`
			PropStat []struct {
				Prop struct {
					Collection *struct{} `xml:"resourcetype>collection"`
					Length     int64     `xml:"getcontentlength"`
					LastMod    string    `xml:"getlastmodified"`
					ETag       string    `xml:"getetag"`
				} `xml:"prop"`
			} `xml:"propstat"`
		} `xml:"response"`
	}

	for len(queue) > 0 {
		sub := queue[0]
		queue = queue[1:]
		dirURL := strings.TrimRight(spaceURL, "/") + "/"
		if sub != "" {
			dirURL += escapeAppDAVPath(sub)[1:] + "/"
		}
		code, _, body, err := m.davReq("PROPFIND", dirURL, user, pass, "1", nil)
		if err != nil {
			return nil, err
		}
		if code == http.StatusNotFound {
			continue
		}
		if code >= 400 {
			return nil, fmt.Errorf("PROPFIND %s returned %d", dirURL, code)
		}
		var ms davRespXML
		if err := xml.Unmarshal(body, &ms); err != nil {
			return nil, err
		}
		for _, r := range ms.Responses {
			u, perr := url.Parse(r.Href)
			if perr != nil {
				continue
			}
			pClean := path.Clean(u.Path)
			if pClean == basePath || !strings.HasPrefix(pClean, basePath+"/") {
				continue
			}
			rel := strings.TrimPrefix(pClean, basePath+"/")
			if rel == sub || rel == "" {
				continue
			}
			var isCol bool
			var meta mockDAVMeta
			for _, ps := range r.PropStat {
				if ps.Prop.Collection != nil {
					isCol = true
				}
				if ps.Prop.ETag != "" {
					meta.ETag = strings.Trim(ps.Prop.ETag, "\"")
				}
				if ps.Prop.Length > 0 {
					meta.Size = ps.Prop.Length
				}
				if t, terr := http.ParseTime(ps.Prop.LastMod); terr == nil {
					meta.ModUnix = t.Unix()
				}
			}
			if isCol || strings.HasSuffix(r.Href, "/") {
				queue = append(queue, rel)
				continue
			}
			files[rel] = meta
		}
	}
	return files, nil
}

func (m *mockCloudSyncInstance) syncNow(ctx context.Context) (*plugin.Response, error) {
	spaceSvc := plugin.SpaceServiceFromContext(ctx)
	if spaceSvc == nil {
		return nil, errors.New("missing space service")
	}
	cfg, err := m.app.pluginsUI.cfg.Load(m.p.Manifest)
	if err != nil {
		return nil, err
	}
	davURL := strings.TrimRight(fmt.Sprint(cfg["webdavURL"]), "/")
	davRoot := strings.Trim(fmt.Sprint(cfg["webdavRoot"]), "/")
	if davRoot == "" {
		davRoot = "ArcMD"
	}
	user := fmt.Sprint(cfg["webdavUsername"])
	sk, _ := plugin.SecretKey(m.p.Manifest.ID, "webdavPassword")
	passBytes, _ := m.app.qa.secrets.Get(sk)
	pass := string(passBytes)

	selectedSpaces := map[string]bool{}
	for _, id := range stringSliceValue(cfg["spaces"]) {
		selectedSpaces[id] = true
	}

	uploaded := 0
	var conflicts []persistedConflict

	for _, sp := range spaceSvc.ListSpaces() {
		if !selectedSpaces[sp.ID] {
			continue
		}
		prefixRel := davRoot + "/" + sp.Name
		if err := m.ensureDAVDir(davURL, prefixRel, user, pass); err != nil {
			return nil, err
		}
		spaceURL := davURL + escapeAppDAVPath(prefixRel)

		basePath, err := m.app.pluginsUI.cfg.StatePath(m.p.Manifest.ID, "baseline_"+sp.ID+".json")
		if err != nil {
			return nil, err
		}
		baseline := persistedBaseline{Version: 1, Files: map[string]persistedBaselineRow{}}
		if raw, err := os.ReadFile(basePath); err == nil {
			_ = json.Unmarshal(raw, &baseline)
			if baseline.Files == nil {
				baseline.Files = map[string]persistedBaselineRow{}
			}
		}

		localList, err := spaceSvc.ListFiles(sp.ID)
		if err != nil {
			return nil, err
		}
		localMap := map[string]plugin.SpaceFileEntry{}
		for _, f := range localList {
			localMap[f.Path] = f
		}
		remoteMap, err := m.listDAVFiles(spaceURL, user, pass)
		if err != nil {
			return nil, err
		}

		allPaths := map[string]bool{}
		for p := range localMap {
			allPaths[p] = true
		}
		for p := range remoteMap {
			allPaths[p] = true
		}
		for p := range baseline.Files {
			allPaths[p] = true
		}

		for rel := range allPaths {
			_, hasLocal := localMap[rel]
			rMeta, hasRemote := remoteMap[rel]
			bRow, hasBase := baseline.Files[rel]
			fileURL := spaceURL + escapeAppDAVPath(rel)

			switch {
			case hasLocal && !hasRemote && !hasBase:
				data, meta, err := spaceSvc.ReadFile(sp.ID, rel)
				if err != nil {
					return nil, err
				}
				if dir := path.Dir(rel); dir != "." {
					if err := m.ensureDAVDir(spaceURL, dir, user, pass); err != nil {
						return nil, err
					}
				}
				code, hdr, _, err := m.davReq(http.MethodPut, fileURL, user, pass, "", data)
				if err != nil || code >= 400 {
					return nil, fmt.Errorf("PUT %s failed: %d %v", rel, code, err)
				}
				etag := strings.Trim(hdr.Get("ETag"), "\"")
				baseline.Files[rel] = persistedBaselineRow{
					LocalSize:    meta.Size,
					LocalModNano: meta.ModTimeUnixNano,
					LocalSHA256:  meta.SHA256,
					RemoteSize:   int64(len(data)),
					RemoteETag:   etag,
				}
				writeCloudBaseSnapshot(filepath.Dir(basePath), sp.ID, rel, string(data))
				uploaded++

			case hasLocal && !hasRemote && hasBase:
				_, meta, err := spaceSvc.ReadFile(sp.ID, rel)
				if err != nil {
					return nil, err
				}
				if !meta.Dirty && meta.SHA256 == bRow.LocalSHA256 {
					if err := spaceSvc.DeleteFile(sp.ID, rel, meta.SHA256); err != nil {
						return nil, err
					}
					delete(baseline.Files, rel)
				}

			case hasLocal && hasRemote:
				data, meta, err := spaceSvc.ReadFile(sp.ID, rel)
				if err != nil {
					return nil, err
				}
				localChanged := meta.Dirty || !hasBase || meta.SHA256 != bRow.LocalSHA256
				remoteChanged := !hasBase || rMeta.ETag != bRow.RemoteETag
				if !localChanged && remoteChanged {
					code, _, rBody, err := m.davReq(http.MethodGet, fileURL, user, pass, "", nil)
					if err != nil || code >= 400 {
						return nil, fmt.Errorf("GET %s failed: %d %v", rel, code, err)
					}
					written, err := spaceSvc.WriteFile(sp.ID, rel, rBody, meta.SHA256, rMeta.ModUnix*1e9)
					if err != nil {
						return nil, err
					}
					baseline.Files[rel] = persistedBaselineRow{
						LocalSize:     written.Size,
						LocalModNano:  written.ModTimeUnixNano,
						LocalSHA256:   written.SHA256,
						RemoteSize:    rMeta.Size,
						RemoteETag:    rMeta.ETag,
						RemoteModUnix: rMeta.ModUnix,
					}
					writeCloudBaseSnapshot(filepath.Dir(basePath), sp.ID, rel, string(rBody))
				} else if localChanged && !remoteChanged && !meta.Dirty {
					if dir := path.Dir(rel); dir != "." {
						_ = m.ensureDAVDir(spaceURL, dir, user, pass)
					}
					code, hdr, _, err := m.davReq(http.MethodPut, fileURL, user, pass, "", data)
					if err != nil || code >= 400 {
						return nil, fmt.Errorf("PUT %s failed: %d %v", rel, code, err)
					}
					baseline.Files[rel] = persistedBaselineRow{
						LocalSize:    meta.Size,
						LocalModNano: meta.ModTimeUnixNano,
						LocalSHA256:  meta.SHA256,
						RemoteSize:   int64(len(data)),
						RemoteETag:   strings.Trim(hdr.Get("ETag"), "\""),
					}
					writeCloudBaseSnapshot(filepath.Dir(basePath), sp.ID, rel, string(data))
					uploaded++
				} else if localChanged && remoteChanged {
					code, _, rBody, err := m.davReq(http.MethodGet, fileURL, user, pass, "", nil)
					if err != nil || code >= 400 {
						return nil, fmt.Errorf("GET conflict %s failed: %d %v", rel, code, err)
					}
					baseSnap, _ := readCloudBaseSnapshot(filepath.Dir(basePath), sp.ID, rel)
					conflicts = append(conflicts, persistedConflict{
						SpaceID:       sp.ID,
						SpaceName:     sp.Name,
						Path:          rel,
						BaseText:      baseSnap,
						LocalText:     string(data),
						RemoteText:    string(rBody),
						RemoteSize:    rMeta.Size,
						RemoteETag:    rMeta.ETag,
						RemoteModUnix: rMeta.ModUnix,
						CreatedUnix:   time.Now().Unix(),
					})
				}
			}
		}

		bJSON, _ := json.Marshal(baseline)
		_ = os.MkdirAll(filepath.Dir(basePath), 0o755)
		_ = os.WriteFile(basePath, bJSON, 0o600)
	}

	cfPath, err := m.app.pluginsUI.cfg.StatePath(m.p.Manifest.ID, "conflicts.json")
	if err == nil {
		if len(conflicts) > 0 {
			cJSON, _ := json.Marshal(conflicts)
			_ = os.WriteFile(cfPath, cJSON, 0o600)
		} else {
			_ = os.Remove(cfPath)
		}
	}
	msg := fmt.Sprintf("云端同步完成：上传 %d", uploaded)
	return &plugin.Response{Status: msg, Toast: msg}, nil
}

func wireCloudSyncMock(t *testing.T, a *App) {
	t.Helper()
	regSrv := newMockPluginRegistry(t, "", testCloudSyncManifestJSON)
	a.pluginsUI.registryURL = regSrv.URL + "/index.json"
	a.pluginsUI.httpClient = regSrv.Client()
	a.pluginsUI.sync = true
	a.pluginsUI.startInstance = func(p *plugin.Installed) (plugin.Instance, error) {
		if p.Manifest.ID == cloudSyncPluginID {
			return &mockCloudSyncInstance{app: a, p: p}, nil
		}
		return nil, fmt.Errorf("unexpected mock plugin %q", p.Manifest.ID)
	}
}

type appDAVObj struct {
	data    []byte
	etag    string
	modTime time.Time
}

type appDAVServer struct {
	mu       sync.Mutex
	user     string
	pass     string
	dirs     map[string]bool
	files    map[string]appDAVObj
	putCount atomic.Int32
}

func newAppDAVServer(t *testing.T, user, pass string) (*appDAVServer, *httptest.Server) {
	t.Helper()
	m := &appDAVServer{
		user:  user,
		pass:  pass,
		dirs:  map[string]bool{"/dav": true},
		files: map[string]appDAVObj{},
	}
	srv := httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(srv.Close)
	return m, srv
}

func (m *appDAVServer) serve(w http.ResponseWriter, r *http.Request) {
	u, p, ok := r.BasicAuth()
	if !ok || u != m.user || p != m.pass {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	reqPath := path.Clean("/" + strings.TrimLeft(r.URL.Path, "/"))
	m.mu.Lock()
	defer m.mu.Unlock()

	switch r.Method {
	case "PROPFIND":
		if strings.EqualFold(r.Header.Get("Depth"), "infinity") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		isDir := m.dirs[reqPath]
		f, isFile := m.files[reqPath]
		if !isDir && !isFile {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		var buf bytes.Buffer
		buf.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
		writeDir := func(dp string) {
			buf.WriteString("<D:response><D:href>" + escapeAppDAVPath(dp) + "/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>")
		}
		writeFile := func(fp string, obj appDAVObj) {
			buf.WriteString("<D:response><D:href>" + escapeAppDAVPath(fp) + "</D:href><D:propstat><D:prop><D:resourcetype/>")
			fmt.Fprintf(&buf, "<D:getcontentlength>%d</D:getcontentlength>", len(obj.data))
			fmt.Fprintf(&buf, "<D:getlastmodified>%s</D:getlastmodified>", obj.modTime.UTC().Format(http.TimeFormat))
			fmt.Fprintf(&buf, `<D:getetag>"%s"</D:getetag>`, obj.etag)
			buf.WriteString("</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>")
		}
		if isFile {
			writeFile(reqPath, f)
		} else {
			writeDir(reqPath)
			if r.Header.Get("Depth") == "1" {
				for d := range m.dirs {
					if d != reqPath && path.Dir(d) == reqPath {
						writeDir(d)
					}
				}
				for fp, obj := range m.files {
					if path.Dir(fp) == reqPath {
						writeFile(fp, obj)
					}
				}
			}
		}
		buf.WriteString("</D:multistatus>")
		w.Write(buf.Bytes())

	case "MKCOL":
		if !m.dirs[path.Dir(reqPath)] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		m.dirs[reqPath] = true
		w.WriteHeader(http.StatusCreated)

	case http.MethodGet:
		obj, ok := m.files[reqPath]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", `"`+obj.etag+`"`)
		w.Header().Set("Last-Modified", obj.modTime.UTC().Format(http.TimeFormat))
		w.Write(obj.data)

	case http.MethodPut:
		if !m.dirs[path.Dir(reqPath)] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		m.putCount.Add(1)
		body, _ := io.ReadAll(r.Body)
		sum := md5.Sum(body)
		etag := hex.EncodeToString(sum[:])
		now := time.Now().UTC()
		m.files[reqPath] = appDAVObj{data: body, etag: etag, modTime: now}
		w.Header().Set("ETag", `"`+etag+`"`)
		w.Header().Set("Last-Modified", now.Format(http.TimeFormat))
		w.WriteHeader(http.StatusCreated)

	case http.MethodDelete:
		delete(m.files, reqPath)
		w.WriteHeader(http.StatusNoContent)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func escapeAppDAVPath(p string) string {
	segs := strings.Split(strings.TrimLeft(p, "/"), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return "/" + strings.Join(segs, "/")
}

func openCloudSyncInstallConfirm(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	wireCloudSyncMock(t, a)
	a.openPlugins()
	settle(tt)
	if err := tt.Click("安装 云端同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.pluginsUI.install.open || !tt.HasText("此插件请求以下权限：") || !tt.HasText("读取空间内的文档与附件") {
		t.Fatalf("permission confirmation modal not shown: %q", tt.Texts())
	}
	if len(a.installed) != 0 {
		t.Fatal("plugin was installed before permission confirmation")
	}
}

func installCloudSyncViaUI(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	openCloudSyncInstallConfirm(t, a, tt)
	if err := tt.Click("下载并安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.installed) != 1 || !a.installed[0].Enabled || !a.pluginsUI.settings.open {
		t.Fatalf("install did not enable plugin and open settings: installed=%d, settingsOpen=%v", len(a.installed), a.pluginsUI.settings.open)
	}
}

func TestPluginInstallAtMinimumDesktopSize(t *testing.T) {
	a, tt := newTestApp(t)
	openCloudSyncInstallConfirm(t, a, tt)
	tt.Resize(640, 420)
	settle(tt)

	// The phone scrollbar used to intercept clicks along the button's right edge.
	r, ok := tt.Find("下载并安装")
	if !ok {
		t.Fatal("missing install button")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W - 6, Y: r.Y + r.H/2})
	tt.Frame()
	if a.pluginsUI.install.open || len(a.installed) != 1 {
		t.Fatal("clicking the right edge of the install button did not install the plugin")
	}
}

func TestPluginInstallPermissionAndSettings(t *testing.T) {
	a, tt := newTestApp(t)
	if err := a.qa.secrets.Set(apiKeySecret, []byte("core-ai-key")); err != nil {
		t.Fatal(err)
	}

	installCloudSyncViaUI(t, a, tt)

	// S3 settings are visible by default.
	if !tt.HasText("Endpoint") || !tt.HasText("Bucket") || tt.HasText("服务器地址") {
		t.Fatalf("unexpected default S3 settings view: %q", tt.Texts())
	}

	// Switch to WebDAV -> WebDAV fields appear, S3 fields hide.
	if err := tt.Click("WebDAV"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("服务器地址") || !tt.HasText("密码 / 应用密码") || tt.HasText("Bucket") {
		t.Fatalf("WebDAV toggle did not update fields: %q", tt.Texts())
	}

	// Select preset "坚果云".
	if err := tt.Click("常用服务"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := uitest.ChooseMenuItem(tt, "坚果云"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.pluginsUI.settings.values["webdavURL"]; got != "https://dav.jianguoyun.com/dav/" {
		t.Fatalf("preset did not fill webdavURL: %v", got)
	}

	// Save secret and verify isolation from core AI key and settings.json.
	if err := tt.Click("密码 / 应用密码"); err != nil {
		t.Fatal(err)
	}
	tt.Type("secret-dav-pass")
	tt.Frame()
	if err := tt.Click("保存 密码 / 应用密码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("已保存 ••••pass") {
		t.Fatalf("saved secret indicator missing: %q", tt.Texts())
	}
	sp, err := a.pluginsUI.cfg.SettingsPath(cloudSyncPluginID)
	if err != nil {
		t.Fatal(err)
	}
	rawCfg, _ := os.ReadFile(sp)
	if strings.Contains(string(rawCfg), "secret-dav-pass") {
		t.Fatal("secret leaked into plugin settings.json")
	}
	if aiKey, _ := a.qa.secrets.Get(apiKeySecret); string(aiKey) != "core-ai-key" {
		t.Fatal("core AI secret was modified")
	}

	// First Escape closes plugin settings modal while keeping Library open; second closes Library.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pluginsUI.settings.open || !a.library.open {
		t.Fatalf("first Escape wrong: settings=%v library=%v", a.pluginsUI.settings.open, a.library.open)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.library.open {
		t.Fatal("second Escape did not close library")
	}
}

func TestPluginCloudSyncWebDAVLiveReloadConflictAndTrash(t *testing.T) {
	dav, srv := newAppDAVServer(t, "alice", "app-pass")
	a, tt := newTestApp(t)
	a.trashFile = os.RemoveAll

	installCloudSyncViaUI(t, a, tt)
	_ = srv

	if err := tt.Click("WebDAV"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	*a.pluginsUI.settings.strBufs["webdavURL"] = srv.URL + "/dav/"
	*a.pluginsUI.settings.strBufs["webdavUsername"] = "alice"
	*a.pluginsUI.settings.secretBufs["webdavPassword"] = "app-pass"
	*a.pluginsUI.settings.spaceBufs[a.state.ActiveSpace().ID] = true
	a.savePluginSettings()
	a.savePendingPluginSecrets()
	tt.Frame()

	// 1. Test connection button inside settings.
	if err := tt.Click("测试连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("WebDAV 连接成功。") {
		t.Fatalf("test-connection toast missing: %q", tt.Texts())
	}

	// 2. Sync Now uploads initial Personal space documents.
	if err := tt.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("云端同步完成：上传 2") {
		t.Fatalf("initial sync status missing: %q", tt.Texts())
	}
	dav.mu.Lock()
	_, hasWelcome := dav.files["/dav/ArcMD/Personal/Welcome.md"]
	_, hasIdeas := dav.files["/dav/ArcMD/Personal/Journal/Ideas.md"]
	dav.mu.Unlock()
	if !hasWelcome || !hasIdeas {
		t.Fatalf("uploaded files missing on WebDAV: welcome=%v ideas=%v", hasWelcome, hasIdeas)
	}

	// Close settings and library so we watch the live editor.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 3. Remote updates Welcome.md while open without unsaved edits -> sync reloads live editor.
	remoteBody := []byte("# Updated Remotely\n\nFresh content.\n")
	sum := md5.Sum(remoteBody)
	dav.mu.Lock()
	dav.files["/dav/ArcMD/Personal/Welcome.md"] = appDAVObj{
		data:    remoteBody,
		etag:    hex.EncodeToString(sum[:]),
		modTime: time.Now().Add(2 * time.Second).UTC(),
	}
	dav.mu.Unlock()

	p := a.findInstalledPlugin(cloudSyncPluginID)
	a.runPluginCommand(p, "sync-now", nil, false)
	tt.Frame()
	if !strings.Contains(a.doc.text(), "Updated Remotely") {
		t.Fatalf("live editor did not reload remote update: %q", a.doc.text())
	}

	// 4. Dirty unsaved edit in editor + remote change -> stages 3-way merge without clobbering dirty buffer or creating "(冲突副本)" files.
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "Unsaved ")
	tt.Frame()
	remoteV3 := []byte("# Conflict Version\n")
	sum3 := md5.Sum(remoteV3)
	dav.mu.Lock()
	dav.files["/dav/ArcMD/Personal/Welcome.md"] = appDAVObj{
		data:    remoteV3,
		etag:    hex.EncodeToString(sum3[:]),
		modTime: time.Now().Add(4 * time.Second).UTC(),
	}
	dav.mu.Unlock()

	a.runPluginCommand(p, "sync-now", nil, false)
	tt.Frame()
	if !strings.Contains(a.doc.text(), "Unsaved") {
		t.Fatalf("dirty editor buffer was clobbered: %q", a.doc.text())
	}
	matches, _ := filepath.Glob(filepath.Join(a.state.ActiveSpace().Root, "Welcome (冲突副本*).md"))
	if len(matches) != 0 {
		t.Fatalf("expected 0 conflict copy files for text merge, got %v", matches)
	}
	if !a.mergeUI.open {
		t.Fatal("expected 3-way merge modal to open automatically on sync conflict")
	}
	if err := tt.Click("全部采用本地"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("完成合并并保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// 5. Remote deletion of Journal/Ideas.md moves local copy into ArcMD trashbin ("最近删除").
	dav.mu.Lock()
	delete(dav.files, "/dav/ArcMD/Personal/Journal/Ideas.md")
	dav.mu.Unlock()
	a.runPluginCommand(p, "sync-now", nil, false)
	tt.Frame()
	if _, err := os.Stat(filepath.Join(a.state.ActiveSpace().Root, "Journal/Ideas.md")); !os.IsNotExist(err) {
		t.Fatal("Ideas.md still exists on disk after remote delete")
	}
	trashed, err := a.bin.List(time.Now())
	if err != nil || len(trashed) != 1 || trashed[0].Path != "Journal/Ideas.md" {
		t.Fatalf("remote delete did not move to trashbin: %+v, err=%v", trashed, err)
	}

	// 6. Command palette runs plugin command "云端同步：查看同步记录" and opens Markdown sheet.
	a.openPalette()
	a.palette.query = "查看同步记录"
	a.modelChanged()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.pluginsUI.sheet.open || !tt.HasText("云端同步记录") {
		t.Fatalf("sync history markdown modal did not open: open=%v texts=%q", a.pluginsUI.sheet.open, tt.Texts())
	}
}

func TestPluginAutoSyncFrameClock(t *testing.T) {
	dav, srv := newAppDAVServer(t, "u", "p")
	a, tt := newTestApp(t)

	installCloudSyncViaUI(t, a, tt)
	if err := tt.Click("WebDAV"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	*a.pluginsUI.settings.strBufs["webdavURL"] = srv.URL + "/dav/"
	*a.pluginsUI.settings.strBufs["webdavUsername"] = "u"
	*a.pluginsUI.settings.secretBufs["webdavPassword"] = "p"
	*a.pluginsUI.settings.spaceBufs[a.state.ActiveSpace().ID] = true
	*a.pluginsUI.settings.boolBufs["autoSync"] = true
	*a.pluginsUI.settings.boolBufs["syncOnSave"] = true
	*a.pluginsUI.settings.segBufs["intervalMinutes"] = 0 // 5 minutes
	a.savePluginSettings()
	a.savePendingPluginSecrets()
	a.pluginsUI.settings.open = false
	a.closeLibrary()
	tt.Frame()

	// Edit and wait for autosave (700ms) -> arms 15s post-save sync.
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "AutoSync ")
	tt.Frame()
	tt.Advance(autosaveDelay + 50*time.Millisecond)
	tt.Frame()
	if dav.putCount.Load() != 0 {
		t.Fatal("sync ran immediately before 15s debounce")
	}
	tt.Advance(15*time.Second + 50*time.Millisecond)
	tt.Frame()
	if dav.putCount.Load() < 2 {
		t.Fatalf("post-save auto sync did not upload files: puts=%d", dav.putCount.Load())
	}

	// Modify locally on disk and advance 5 minutes -> periodic autoSync runs.
	putsBefore := dav.putCount.Load()
	os.WriteFile(filepath.Join(a.state.ActiveSpace().Root, "Extra.md"), []byte("# Extra\n"), 0o644)
	tt.Advance(5*time.Minute + 50*time.Millisecond)
	tt.Frame()
	if dav.putCount.Load() <= putsBefore {
		t.Fatalf("periodic auto sync did not trigger: puts=%d -> %d", putsBefore, dav.putCount.Load())
	}
}

func TestPluginLocalZipInstallEnableDisableUninstall(t *testing.T) {
	a, tt := newTestApp(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create(plugin.ManifestFile)
	w.Write([]byte(`{
	  "id": "dev.example.hello",
	  "name": "Hello Plugin",
	  "version": "1.0.0",
	  "description": "Test local zip install",
	  "runtime": "wasm",
	  "main": "plugin.wasm"
	}`))
	w2, _ := zw.Create("plugin.wasm")
	w2.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	zw.Close()

	zipPath := filepath.Join(t.TempDir(), "hello.zip")
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	a.pluginsUI.pickFile = func(done func(string)) { done(zipPath) }

	a.openPlugins()
	settle(tt)
	if err := tt.Click("从本地安装插件…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Hello Plugin") || !tt.HasText("此插件不请求额外系统权限。") {
		t.Fatalf("local plugin confirm missing: %q", tt.Texts())
	}
	if err := tt.Click("安装并启用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.findInstalledPlugin("dev.example.hello") == nil {
		t.Fatal("local zip plugin not installed")
	}

	// Toggle off via switch.
	if err := tt.Click("启用 Hello Plugin"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p := a.findInstalledPlugin("dev.example.hello"); p == nil || p.Enabled {
		t.Fatal("plugin was not disabled")
	}
	if !tt.HasText("已停用") {
		t.Fatalf("disabled text missing: %q", tt.Texts())
	}

	// Uninstall directly and verify removal.
	a.uninstallPlugin("dev.example.hello")
	tt.Frame()
	if a.findInstalledPlugin("dev.example.hello") != nil {
		t.Fatal("plugin still present after uninstall")
	}
}

func TestPluginEnglishLocalization(t *testing.T) {
	a, tt := newTestApp(t)
	wireCloudSyncMock(t, a)
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })

	a.openPlugins()
	settle(tt)
	if !tt.HasText("Official Plugins") || !tt.HasText("Cloud Sync") {
		t.Fatalf("English plugins page missing labels: %q", tt.Texts())
	}
	if err := tt.Click("Install Cloud Sync"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("This plugin requests the following permissions:") || !tt.HasText("Download and Install") {
		t.Fatalf("English permission prompt missing labels: %q", tt.Texts())
	}
	if err := tt.Click("Download and Install"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Connection") || !tt.HasText("Spaces to Sync") || !tt.HasText("Sync Now") {
		t.Fatalf("English plugin settings missing labels: %q", tt.Texts())
	}
}

func TestPluginSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render plugin UI")

	render := func(name string, dark bool, setup func(a *App, tt *ui.Tester)) {
		t.Run(name, func(t *testing.T) {
			a, tt := libraryApp(t)
			tt.Resize(1240, 760)
			tt.SetDark(dark)
			setup(a, tt)
			for range 6 {
				tt.Frame()
				tt.Advance(200 * time.Millisecond)
			}
			file, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}

	for _, dark := range []bool{false, true} {
		suffix := ""
		if dark {
			suffix = "-dark"
		}
		render("plugin-install-confirm"+suffix, dark, func(a *App, tt *ui.Tester) {
			wireCloudSyncMock(t, a)
			a.openPlugins()
			settle(tt)
			_ = tt.Click("安装 云端同步")
		})
		render("plugin-settings-s3"+suffix, dark, func(a *App, tt *ui.Tester) {
			wireCloudSyncMock(t, a)
			a.openPlugins()
			settle(tt)
			_ = tt.Click("安装 云端同步")
			tt.Frame()
			_ = tt.Click("下载并安装")
		})
	}
	render("plugin-settings-webdav", false, func(a *App, tt *ui.Tester) {
		wireCloudSyncMock(t, a)
		a.openPlugins()
		settle(tt)
		_ = tt.Click("安装 云端同步")
		tt.Frame()
		_ = tt.Click("下载并安装")
		tt.Frame()
		_ = tt.Click("WebDAV")
	})
	render("plugin-settings-remote-spaces", false, func(a *App, tt *ui.Tester) {
		wireCloudSyncMock(t, a)
		a.openPlugins()
		settle(tt)
		_ = tt.Click("安装 云端同步")
		tt.Frame()
		_ = tt.Click("下载并安装")
		tt.Frame()
		_ = tt.Click("WebDAV")
		tt.Frame()
		a.pluginsUI.settings.remoteSpacesLoaded = true
		a.pluginsUI.settings.remoteSpaces = []remoteSpaceItem{
			{
				Folder:  "Work",
				Name:    "工作",
				Icon:    "💼",
				Color:   "#4F86F7",
				Theme:   &plugin.SpaceThemeInfo{Colors: []string{"#4F86F7"}, Intensity: 0.75, Appearance: "dark"},
				HasMeta: true,
			},
			{
				Folder:  "Reading",
				Name:    "读书笔记",
				Icon:    "📚",
				Color:   "#34E895",
				Theme:   &plugin.SpaceThemeInfo{Colors: []string{"#34E895"}, Intensity: 0.7, Appearance: "light"},
				HasMeta: true,
			},
		}
		tt.Frame()
		for range 6 {
			tt.Scroll(ui.Point{X: 620, Y: 380}, 0, 180)
		}
	})
	render("plugin-history-sheet", false, func(a *App, tt *ui.Tester) {
		wireCloudSyncMock(t, a)
		a.openPlugins()
		settle(tt)
		_ = tt.Click("安装 云端同步")
		tt.Frame()
		_ = tt.Click("下载并安装")
		tt.Frame()
		a.pluginsUI.settings.open = false
		p := a.findInstalledPlugin(cloudSyncPluginID)
		a.runPluginCommand(p, "sync-status", nil, false)
	})
	render("plugin-card-pink", false, func(a *App, tt *ui.Tester) {
		wireCloudSyncMock(t, a)
		a.state.ActiveSpace().SetTheme(space.Theme{
			Colors:     []string{"#EAB8C2", "#F1D4C2"},
			Intensity:  0.75,
			Noise:      0.25,
			Appearance: space.AppearanceLight,
		})
		a.openPlugins()
		settle(tt)
	})
	render("plugin-card-installed-pink", false, func(a *App, tt *ui.Tester) {
		wireCloudSyncMock(t, a)
		a.state.ActiveSpace().SetTheme(space.Theme{
			Colors:     []string{"#EAB8C2", "#F1D4C2"},
			Intensity:  0.75,
			Noise:      0.25,
			Appearance: space.AppearanceLight,
		})
		a.openPlugins()
		settle(tt)
		_ = tt.Click("安装 云端同步")
		tt.Frame()
		_ = tt.Click("下载并安装")
		tt.Frame()
		a.pluginsUI.settings.open = false
		a.undos = nil
		a.notices = nil
	})
}

func TestPluginRegistryRetryOnError(t *testing.T) {
	a, tt := libraryApp(t)
	regSrv := newMockPluginRegistry(t, "", testCloudSyncManifestJSON)
	a.pluginsUI.registryURL = regSrv.URL + "/index.json"
	a.pluginsUI.sync = true

	// First attempt fails with a network error.
	a.pluginsUI.httpClient = &http.Client{Transport: offlineTransport{}}
	a.openPlugins()
	settle(tt)
	if !tt.HasText("获取插件市场失败") {
		t.Fatalf("expected registry error text, got %q", tt.Texts())
	}
	if !tt.HasText("重试") {
		t.Fatalf("expected retry button on registry error, got %q", tt.Texts())
	}

	// Switch to working transport and click Retry.
	a.pluginsUI.httpClient = regSrv.Client()
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("failed to click retry button: %v", err)
	}
	settle(tt)
	if tt.HasText("获取插件市场失败") {
		t.Fatalf("registry error should clear after retry, got %q", tt.Texts())
	}
	if !tt.HasText("云端同步") {
		t.Fatalf("expected remote catalog plugin after retry, got %q", tt.Texts())
	}
}

func TestPluginsDeferWASMHostUntilInvoked(t *testing.T) {
	a, _ := libraryApp(t)
	if a.pluginsUI.host != nil {
		t.Fatal("New() eagerly initialized WASMHost before any plugin ran")
	}
	plugDir := filepath.Join(a.plugins.Dir(), cloudSyncPluginID)
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, plugin.ManifestFile), []byte(testCloudSyncManifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.wasm"), []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	a.reloadPlugins()
	if a.pluginsUI.host != nil {
		t.Fatal("reloadPlugins() eagerly initialized WASMHost")
	}
	installed := a.findInstalledPlugin(cloudSyncPluginID)
	if installed == nil {
		t.Fatal("installed plugin was not discovered by reloadPlugins()")
	}
	_, _ = a.ensurePluginInstance(installed)
	if a.pluginsUI.host == nil {
		t.Fatal("ensurePluginInstance() did not lazily initialize WASMHost")
	}
	a.closePlugins()
	if a.pluginsUI.host != nil {
		t.Fatal("closePlugins() did not release WASMHost")
	}
}

type queuedSyncMock struct {
	mu          sync.Mutex
	calls       []string
	inFirst     chan struct{}
	releaseChan chan struct{}
}

func (q *queuedSyncMock) Close() error { return nil }

func (q *queuedSyncMock) Invoke(ctx context.Context, req plugin.Request) (*plugin.Response, error) {
	trig, _ := req.Args["trigger"].(string)
	q.mu.Lock()
	idx := len(q.calls)
	q.calls = append(q.calls, trig)
	q.mu.Unlock()
	if idx == 0 {
		close(q.inFirst)
		<-q.releaseChan
	}
	return &plugin.Response{Status: "ok"}, nil
}

func TestCloudSyncQueuesPostMergeWhileBusy(t *testing.T) {
	a, _ := libraryApp(t)
	wireCloudSyncMock(t, a)
	a.pluginsUI.sync = true

	plugDir := filepath.Join(a.plugins.Dir(), cloudSyncPluginID)
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, plugin.ManifestFile), []byte(testCloudSyncManifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.wasm"), []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	a.reloadPlugins()
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil {
		t.Fatal("cloud-sync not installed")
	}

	mock := &queuedSyncMock{
		inFirst:     make(chan struct{}),
		releaseChan: make(chan struct{}),
	}
	a.pluginsUI.startInstance = func(inst *plugin.Installed) (plugin.Instance, error) {
		return mock, nil
	}
	delete(a.pluginsUI.instances, cloudSyncPluginID)

	doneFirst := make(chan struct{})
	go func() {
		defer close(doneFirst)
		a.runPluginCommand(p, "sync-now", map[string]any{"trigger": "auto"}, true)
	}()

	<-mock.inFirst
	// Trigger post-merge while first sync is still in flight -> must queue instead of dropping.
	a.runPluginCommand(p, "sync-now", map[string]any{"trigger": "post-merge"}, true)
	st := a.pluginRunState(cloudSyncPluginID)
	if !st.pendingSync || st.pendingSyncTrigger != "post-merge" {
		t.Fatalf("expected post-merge sync to queue while busy, got %+v", st)
	}

	close(mock.releaseChan)
	<-doneFirst

	mock.mu.Lock()
	gotCalls := append([]string(nil), mock.calls...)
	mock.mu.Unlock()
	if len(gotCalls) != 2 || gotCalls[0] != "auto" || gotCalls[1] != "post-merge" {
		t.Fatalf("expected queued post-merge sync to run after auto sync, got %v", gotCalls)
	}
}

type multiDeviceMockInstance struct {
	dav           *appDAVServer
	srv           *httptest.Server
	app           *App
	p             *plugin.Installed
	remoteSpaces  []remoteSpaceItem
	syncedRecords [][]string
	failListErr   error
	failSyncErr   error
}

func (m *multiDeviceMockInstance) Close() error { return nil }

func (m *multiDeviceMockInstance) Invoke(ctx context.Context, req plugin.Request) (*plugin.Response, error) {
	switch req.Command {
	case "test-connection":
		return &plugin.Response{
			Status: "WebDAV 连接成功。",
			Toast:  "WebDAV 连接成功。",
			Data:   map[string]any{"remoteSpaces": m.remoteSpaces},
		}, nil
	case "list-remote-spaces":
		if m.failListErr != nil {
			return nil, m.failListErr
		}
		return &plugin.Response{
			Data: map[string]any{"remoteSpaces": m.remoteSpaces},
		}, nil
	case "sync-now":
		if m.failSyncErr != nil {
			return nil, m.failSyncErr
		}
		onlyIDs := stringSliceValue(req.Args["spaceIds"])
		m.syncedRecords = append(m.syncedRecords, onlyIDs)
		cfg, err := m.app.pluginsUI.cfg.Load(m.p.Manifest)
		if err != nil {
			return nil, err
		}
		svc := plugin.SpaceServiceFromContext(ctx)
		if svc == nil {
			return nil, errors.New("missing space service")
		}
		bindings := pluginSpaceBindingsMap(cfg)
		selected := stringSliceValue(cfg["spaces"])
		onlySet := map[string]bool{}
		for _, id := range onlyIDs {
			onlySet[id] = true
		}
		downloaded := 0
		for _, sp := range svc.ListSpaces() {
			if !slices.Contains(selected, sp.ID) {
				continue
			}
			if len(onlySet) > 0 && !onlySet[sp.ID] {
				continue
			}
			folder := sanitizeCloudFolderName(sp.Name)
			if b, ok := bindings[sp.ID]; ok && b.RemoteFolder != "" {
				folder = b.RemoteFolder
			}
			prefix := "/dav/ArcMD/" + folder + "/"
			m.dav.mu.Lock()
			var keys []string
			for k := range m.dav.files {
				if strings.HasPrefix(k, prefix) {
					keys = append(keys, k)
				}
			}
			m.dav.mu.Unlock()
			for _, k := range keys {
				rel := strings.TrimPrefix(k, prefix)
				m.dav.mu.Lock()
				obj := m.dav.files[k]
				m.dav.mu.Unlock()
				if _, _, rerr := svc.ReadFile(sp.ID, rel); rerr == nil {
					continue
				}
				if _, werr := svc.WriteFile(sp.ID, rel, obj.data, "", obj.modTime.UnixNano()); werr != nil {
					return nil, werr
				}
				downloaded++
			}
		}
		return &plugin.Response{
			Status: fmt.Sprintf("云端同步完成：下载 %d", downloaded),
			Toast:  fmt.Sprintf("云端同步完成：下载 %d", downloaded),
		}, nil
	default:
		return nil, fmt.Errorf("unknown command %q", req.Command)
	}
}

func TestCloudSyncMultiDeviceDiscoverPullAndBind(t *testing.T) {
	dav, srv := newAppDAVServer(t, "alice", "app-pass")
	now := time.Now().UTC()
	dav.mu.Lock()
	dav.files["/dav/ArcMD/Work/Roadmap.md"] = appDAVObj{data: []byte("# Q4 Roadmap\n"), etag: "r1", modTime: now}
	dav.files["/dav/ArcMD/Legacy/Old.md"] = appDAVObj{data: []byte("# Legacy Note\n"), etag: "l1", modTime: now}
	dav.files["/dav/ArcMD/Personal/SyncedFromA.md"] = appDAVObj{data: []byte("# From Device A\n"), etag: "p1", modTime: now}
	dav.mu.Unlock()

	const manifestWithDiscovery = `{
  "id": "dev.arcmd.cloud-sync",
  "name": "云端同步",
  "version": "0.2.0",
  "runtime": "wasm",
  "main": "plugin.wasm",
  "permissions": ["space:read", "space:write", "network", "secrets", "ui:panel"],
  "contributes": {
    "commands": [
      {"id": "sync-now", "title": "云端同步：立即同步", "primary": true, "inSettings": true},
      {"id": "test-connection", "title": "云端同步：测试连接", "inSettings": true},
      {"id": "list-remote-spaces", "title": "云端同步：列出远端空间", "hidden": true}
    ],
    "settings": [
      {"id": "provider", "title": "同步方式", "group": "连接设置", "type": "segmented", "default": "s3", "options": [{"value": "s3", "label": "S3 对象存储"}, {"value": "webdav", "label": "WebDAV"}]},
      {"id": "webdavURL", "title": "服务器地址", "group": "连接设置", "type": "string", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "webdavUsername", "title": "用户名", "group": "连接设置", "type": "string", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "webdavPassword", "title": "密码 / 应用密码", "group": "连接设置", "type": "secret", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "spaces", "title": "选择要同步的空间", "group": "同步空间", "type": "spaces"}
    ]
  }
}`

	a, tt := newTestApp(t)
	regSrv := newMockPluginRegistry(t, "", manifestWithDiscovery)
	a.pluginsUI.registryURL = regSrv.URL + "/index.json"
	a.pluginsUI.httpClient = regSrv.Client()
	a.pluginsUI.sync = true

	mock := &multiDeviceMockInstance{
		dav: dav,
		srv: srv,
		app: a,
		remoteSpaces: []remoteSpaceItem{
			{
				Folder:        "Work",
				RemoteID:      "rem-work-1",
				Name:          "Work",
				Icon:          "💼",
				Color:         "#4F86F7",
				Theme:         &plugin.SpaceThemeInfo{Colors: []string{"#4F86F7"}, Intensity: 0.75, Appearance: "dark"},
				AssetsDirName: "media",
				HasMeta:       true,
			},
			{
				Folder:  "Legacy",
				Name:    "Legacy",
				HasMeta: false,
			},
			{
				Folder:  "Personal",
				Name:    "Personal",
				HasMeta: false,
			},
		},
	}
	a.pluginsUI.startInstance = func(p *plugin.Installed) (plugin.Instance, error) {
		mock.p = p
		return mock, nil
	}

	a.openPlugins()
	settle(tt)
	if err := tt.Click("安装 云端同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("下载并安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Hidden list-remote-spaces command must not pollute command palette.
	for _, act := range a.actions() {
		if strings.Contains(act.title, "列出远端空间") {
			t.Fatalf("hidden command leaked into command palette: %+v", act)
		}
	}

	if err := tt.Click("WebDAV"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	*a.pluginsUI.settings.strBufs["webdavURL"] = srv.URL + "/dav/"
	*a.pluginsUI.settings.strBufs["webdavUsername"] = "alice"
	*a.pluginsUI.settings.secretBufs["webdavPassword"] = "app-pass"
	a.savePluginSettings()
	a.savePendingPluginSecrets()
	tt.Frame()

	// Test connection brings back remote spaces list in UI.
	if err := tt.Click("测试连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("仅在云端的空间") || !tt.HasText("Work") || !tt.HasText("Legacy") || !tt.HasText("全部拉取") {
		t.Fatalf("remote spaces UI missing: %q", tt.Texts())
	}

	// Scroll down inside plugin settings modal so remote spaces section is visible to Click.
	for range 6 {
		tt.Scroll(ui.Point{X: 600, Y: 380}, 0, 180)
	}
	tt.Frame()

	// Pull "Work" locally via UI button: creates local space without Welcome.md, preserves icon/theme/assetsDirName, binds & syncs only Work.
	if err := tt.Click("拉取 Work"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	var workSpace *space.Space
	for _, sp := range a.state.Spaces {
		if sp.Name == "Work" {
			workSpace = sp
			break
		}
	}
	if workSpace == nil {
		t.Fatalf("pulled Work space not created; spaces=%+v", a.state.Spaces)
	}
	if workSpace.Icon != "💼" || workSpace.Theme == nil || len(workSpace.Theme.Colors) == 0 || workSpace.Theme.Colors[0] != "#4F86F7" || workSpace.AssetsDirName != "media" {
		t.Fatalf("pulled Work space metadata not restored: %+v", workSpace)
	}
	if _, err := os.Stat(filepath.Join(workSpace.Root, "Welcome.md")); !os.IsNotExist(err) {
		t.Fatalf("pulled space should not generate starter Welcome.md")
	}
	gotRoadmap, err := os.ReadFile(filepath.Join(workSpace.Root, "Roadmap.md"))
	if err != nil || string(gotRoadmap) != "# Q4 Roadmap\n" {
		t.Fatalf("pulled Roadmap.md mismatch: err=%v data=%q", err, gotRoadmap)
	}
	if len(mock.syncedRecords) != 1 || len(mock.syncedRecords[0]) != 1 || mock.syncedRecords[0][0] != workSpace.ID {
		t.Fatalf("expected filtered sync for Work only, got %v", mock.syncedRecords)
	}
	if !tt.HasText("云端目录：Work") {
		t.Fatalf("binding badge missing on pulled space: %q", tt.Texts())
	}

	// Pull "Legacy" to a custom folder via pickDir hook.
	customDir := filepath.Join(t.TempDir(), "custom-legacy")
	a.pluginsUI.pickDir = func(done func(string)) { done(customDir) }
	a.pickFolderAndPullRemoteSpace(mock.remoteSpaces[1])
	tt.Frame()
	legacySp := a.findSpaceByRoot(customDir)
	if legacySp == nil {
		t.Fatalf("custom folder space not created at %s", customDir)
	}
	if gotOld, err := os.ReadFile(filepath.Join(customDir, "Old.md")); err != nil || string(gotOld) != "# Legacy Note\n" {
		t.Fatalf("custom folder Legacy Old.md missing: err=%v data=%q", err, gotOld)
	}

	// Bind existing local Personal space to remote Personal and sync.
	personalSp := a.state.Spaces[0]
	a.bindAndSyncRemoteSpace(personalSp.ID, mock.remoteSpaces[2])
	tt.Frame()
	if gotSynced, err := os.ReadFile(filepath.Join(personalSp.Root, "SyncedFromA.md")); err != nil || string(gotSynced) != "# From Device A\n" {
		t.Fatalf("bound Personal space missing SyncedFromA.md: err=%v data=%q", err, gotSynced)
	}
	if !tt.HasText("所有云端空间都已关联到本地。") {
		t.Fatalf("expected all remote spaces linked hint, got %q", tt.Texts())
	}

	// Removing Work space locally cleans up cloud-sync binding so Work reappears as unpulled.
	a.removeSpace(workSpace.ID)
	tt.Frame()
	for range 6 {
		tt.Scroll(ui.Point{X: 600, Y: 380}, 0, 180)
	}
	tt.Frame()
	if !tt.HasText("拉取 Work") {
		t.Fatalf("expected Work to reappear as pullable after local removal, got %q", tt.Texts())
	}

	// Fetching remote spaces is decoupled from st.busy so background sync does not block it.
	a.pluginRunState(cloudSyncPluginID).busy = true
	a.pluginsUI.settings.remoteSpaces = nil
	a.pluginsUI.settings.remoteSpacesLoaded = false
	a.fetchCloudSyncRemoteSpaces(true)
	if !a.pluginsUI.settings.remoteSpacesLoaded || len(a.pluginsUI.settings.remoteSpaces) != 3 {
		t.Fatalf("remote space refresh was blocked by st.busy: loaded=%v len=%d", a.pluginsUI.settings.remoteSpacesLoaded, len(a.pluginsUI.settings.remoteSpaces))
	}
	a.pluginRunState(cloudSyncPluginID).busy = false
}

func TestCloudSyncUXImprovements(t *testing.T) {
	dav, srv := newAppDAVServer(t, "alice", "app-pass")
	now := time.Now().UTC()
	dav.mu.Lock()
	dav.files["/dav/ArcMD/Design/Guide.md"] = appDAVObj{data: []byte("# Design Guide\n"), etag: "d1", modTime: now}
	dav.files["/dav/ArcMD/StarterTarget/FromCloud.md"] = appDAVObj{data: []byte("# Cloud Doc\n"), etag: "s1", modTime: now}
	dav.files["/dav/ArcMD/ExistingTarget/RemoteDoc.md"] = appDAVObj{data: []byte("# Remote Doc\n"), etag: "e1", modTime: now}
	dav.mu.Unlock()

	const manifest = `{
  "id": "dev.arcmd.cloud-sync",
  "name": "云端同步",
  "version": "0.2.0",
  "runtime": "wasm",
  "main": "plugin.wasm",
  "permissions": ["space:read", "space:write", "network", "secrets", "ui:panel"],
  "contributes": {
    "commands": [
      {"id": "sync-now", "title": "云端同步：立即同步", "primary": true, "inSettings": true},
      {"id": "test-connection", "title": "云端同步：测试连接", "inSettings": true},
      {"id": "list-remote-spaces", "title": "云端同步：列出远端空间", "hidden": true}
    ],
    "settings": [
      {"id": "provider", "title": "同步方式", "group": "连接设置", "type": "segmented", "default": "s3", "options": [{"value": "s3", "label": "S3 对象存储"}, {"value": "webdav", "label": "WebDAV"}]},
      {"id": "webdavURL", "title": "服务器地址", "group": "连接设置", "type": "string", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "webdavUsername", "title": "用户名", "group": "连接设置", "type": "string", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "webdavPassword", "title": "密码 / 应用密码", "group": "连接设置", "type": "secret", "when": {"field": "provider", "equals": "webdav"}},
      {"id": "spaces", "title": "选择要同步的空间", "group": "同步空间", "type": "spaces"}
    ]
  }
}`

	a, tt := newTestApp(t)
	a.trashFile = os.Remove
	regSrv := newMockPluginRegistry(t, "", manifest)
	a.pluginsUI.registryURL = regSrv.URL + "/index.json"
	a.pluginsUI.httpClient = regSrv.Client()
	a.pluginsUI.sync = true

	mock := &multiDeviceMockInstance{
		dav: dav,
		srv: srv,
		app: a,
		remoteSpaces: []remoteSpaceItem{
			{
				Folder:    "Design",
				RemoteID:  "rem-design",
				Name:      "Design",
				Icon:      "🎨",
				Theme:     &plugin.SpaceThemeInfo{Colors: []string{"#FF6B6B"}, Intensity: 0.7, Appearance: "light"},
				HasMeta:   true,
				UpdatedAt: now.Format(time.RFC3339),
			},
			{
				Folder:    "StarterTarget",
				RemoteID:  "rem-starter",
				Name:      "StarterTarget",
				HasMeta:   true,
				UpdatedAt: now.Format(time.RFC3339),
			},
			{
				Folder:  "ExistingTarget",
				Name:    "ExistingTarget",
				HasMeta: false,
			},
		},
	}
	a.pluginsUI.startInstance = func(p *plugin.Installed) (plugin.Instance, error) {
		mock.p = p
		return mock, nil
	}

	a.openPlugins()
	settle(tt)
	if err := tt.Click("安装 云端同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("下载并安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// 1. Entry point: command palette includes "从云端拉取空间…" when cloud sync is enabled.
	foundPullCmd := false
	for _, act := range a.actions() {
		if act.title == "从云端拉取空间…" {
			foundPullCmd = true
			break
		}
	}
	if !foundPullCmd {
		t.Fatalf("expected palette command 从云端拉取空间…")
	}

	// 2. Esc closes settings while auto-saving typed pending secrets.
	if err := tt.Click("WebDAV"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	*a.pluginsUI.settings.strBufs["webdavURL"] = srv.URL + "/dav/"
	*a.pluginsUI.settings.strBufs["webdavUsername"] = "alice"
	*a.pluginsUI.settings.secretBufs["webdavPassword"] = "secret-from-esc"
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pluginsUI.settings.open {
		t.Fatalf("expected settings modal to close on Escape")
	}
	sk, err := plugin.SecretKey(cloudSyncPluginID, "webdavPassword")
	if err != nil {
		t.Fatal(err)
	}
	if raw, gerr := a.qa.secrets.Get(sk); gerr != nil || string(raw) != "secret-from-esc" {
		t.Fatalf("expected pending secret to be auto-saved on Esc close, got err=%v val=%q", gerr, string(raw))
	}

	// 3. Re-open via openCloudSyncPull; simulate list error and inline retry, then empty state, then populated list.
	mock.failListErr = errors.New("network timeout")
	a.openCloudSyncPull()
	a.modelChanged()
	tt.Frame()
	for range 6 {
		tt.Scroll(ui.Point{X: 600, Y: 380}, 0, 180)
	}
	tt.Frame()
	if !tt.HasText("network timeout") || !tt.HasText("重试") {
		t.Fatalf("expected remote spaces error and inline Retry button, got %q", tt.Texts())
	}
	mock.failListErr = nil
	savedRemote := mock.remoteSpaces
	mock.remoteSpaces = nil
	if err := tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("云端暂无空间（开启本机空间开关并同步后将上传）。") {
		t.Fatalf("expected empty cloud spaces distinction message, got %q", tt.Texts())
	}
	mock.remoteSpaces = savedRemote
	if err := tt.Click("刷新云端"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("更新于 今天") {
		t.Fatalf("expected formatted UpdatedAt on remote space row, got %q", tt.Texts())
	}

	// 4. Busy status displays inside settings modal.
	st := a.pluginRunState(cloudSyncPluginID)
	st.busy = true
	st.busyLabel = "正在测试连接…"
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("正在测试连接…") {
		t.Fatalf("expected busy status inside plugin settings modal, got %q", tt.Texts())
	}
	st.busy = false
	st.busyLabel = ""
	a.modelChanged()
	tt.Frame()

	// 5. Failed pull rolls back newly-created empty local space and keeps remote item pullable.
	initialSpaces := len(a.state.Spaces)
	mock.failSyncErr = errors.New("bucket forbidden")
	if err := tt.Click("拉取 Design"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.state.Spaces) != initialSpaces {
		t.Fatalf("expected failed pull to roll back empty space, got %d spaces (want %d)", len(a.state.Spaces), initialSpaces)
	}
	if !tt.HasText("拉取 Design") {
		t.Fatalf("expected Design to stay pullable after rollback, got %q", tt.Texts())
	}
	if !tt.HasText("已恢复未拉取状态") {
		t.Fatalf("expected rollback status in settings modal, got %q", tt.Texts())
	}

	// 6. Successful pull shows "已拉取空间" banner with "打开空间" which switches active space.
	mock.failSyncErr = nil
	if err := tt.Click("拉取 Design"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("已拉取空间「Design」") || !tt.HasText("打开空间") {
		t.Fatalf("expected pulled space banner with Open Space button, got %q", tt.Texts())
	}
	if !tt.HasText("云端目录：Design · 已启用") {
		t.Fatalf("expected active binding subtitle on local space, got %q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	tt.Advance(6 * time.Second)
	settle(tt)
	if err := tt.Click("打开空间"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pluginsUI.settings.open {
		t.Fatalf("expected settings modal to close after clicking Open Space")
	}
	if act := a.state.ActiveSpace(); act == nil || act.Name != "Design" {
		t.Fatalf("expected active space to switch to Design, got %+v", act)
	}

	// 7. Re-syncing metadata from cloud updates existing local space icon/theme.
	designSp := a.state.ActiveSpace()
	designSp.SetIcon("📝", "")
	mock.remoteSpaces[0].Icon = "🚀"
	a.applyRemoteSpaceMeta(designSp, mock.remoteSpaces[0])
	if designSp.Icon != "🚀" {
		t.Fatalf("expected applyRemoteSpaceMeta to update icon, got %q", designSp.Icon)
	}

	// 8. Binding to a space with unmodified starter file prompts starter removal & pulls cleanly.
	starterDir := filepath.Join(t.TempDir(), "starter-space")
	if err := os.MkdirAll(starterDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.writeStarter(starterDir, starterFile()); err != nil {
		t.Fatal(err)
	}
	starterSp := a.state.Add("StarterLocal", starterDir)
	a.openPluginSettings(cloudSyncPluginID)
	a.modelChanged()
	tt.Frame()
	a.requestBindRemoteSpace(starterSp.ID, mock.remoteSpaces[1])
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("移除引导页并拉取") {
		t.Fatalf("expected starter confirmation banner, got %q", tt.Texts())
	}
	if err := tt.Click("移除引导页并拉取"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Stat(filepath.Join(starterDir, starterFile())); !os.IsNotExist(err) {
		t.Fatalf("expected starter page to be removed before pull")
	}
	if got, err := os.ReadFile(filepath.Join(starterDir, "FromCloud.md")); err != nil || string(got) != "# Cloud Doc\n" {
		t.Fatalf("expected FromCloud.md synced after bind, err=%v data=%q", err, got)
	}

	// 9. Binding to a space with user files prompts merge confirmation; Cancel aborts, Confirm links & syncs.
	userDir := filepath.Join(t.TempDir(), "user-space")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "MyNote.md"), []byte("# Mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	userSp := a.state.Add("UserLocal", userDir)
	a.requestBindRemoteSpace(userSp.ID, mock.remoteSpaces[2])
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("确认关联并同步") {
		t.Fatalf("expected non-empty bind confirmation banner, got %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pluginsUI.settings.bindConfirm != nil {
		t.Fatalf("expected Cancel to clear bindConfirm")
	}
	if _, err := os.Stat(filepath.Join(userDir, "RemoteDoc.md")); !os.IsNotExist(err) {
		t.Fatalf("expected RemoteDoc.md not downloaded after Cancel")
	}
	a.requestBindRemoteSpace(userSp.ID, mock.remoteSpaces[2])
	a.modelChanged()
	tt.Frame()
	if err := tt.Click("确认关联并同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, err := os.ReadFile(filepath.Join(userDir, "RemoteDoc.md")); err != nil || string(got) != "# Remote Doc\n" {
		t.Fatalf("expected RemoteDoc.md synced after Confirm, err=%v data=%q", err, got)
	}

	// 10. gitChangesView renders busy indicator & error state for cloud sync.
	a.pluginsUI.settings.open = false
	a.openGitChanges()
	st.busy = true
	st.busyLabel = "正在同步云端空间…"
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("同步中…") || !tt.HasText("正在同步云端空间…") {
		t.Fatalf("expected syncing state inside gitChangesView, got %q", tt.Texts())
	}
	st.busy = false
	st.busyLabel = ""
	st.err = "上次同步出错"
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("上次同步出错") {
		t.Fatalf("expected sync error inside gitChangesView, got %q", tt.Texts())
	}
}

func newMutableMockPluginRegistry(t *testing.T, initialManifest string) (*httptest.Server, func(manifestJSON string)) {
	t.Helper()
	type builtPkg struct {
		listing plugin.Listing
		zipPath string
		zipData []byte
	}
	var srv *httptest.Server
	build := func(mj string) builtPkg {
		man, zipBytes, shaHex := buildMockPluginZip(t, mj)
		zipPath := fmt.Sprintf("/%s-%s.zip", man.ID, man.Version)
		return builtPkg{
			listing: plugin.Listing{
				ID:          man.ID,
				Name:        man.Name,
				Version:     man.Version,
				Description: man.Description,
				Author:      man.Author,
				Homepage:    man.Homepage,
				Icon:        man.Icon,
				Permissions: man.Permissions,
				SHA256:      shaHex,
			},
			zipPath: zipPath,
			zipData: zipBytes,
		}
	}

	var cur atomic.Value
	cur.Store(build(initialManifest))
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pkg := cur.Load().(builtPkg)
		switch r.URL.Path {
		case "/index.json":
			l := pkg.listing
			l.Download = srv.URL + pkg.zipPath
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(plugin.Index{Version: 1, Plugins: []plugin.Listing{l}})
		case pkg.zipPath:
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(pkg.zipData)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func(mj string) { cur.Store(build(mj)) }
}

func TestPluginUpdateCheckAndManualUpdate(t *testing.T) {
	a, tt := libraryApp(t)
	v1 := strings.Replace(testCloudSyncManifestJSON, `"0.1.0"`, `"0.1.1"`, 1)
	v2 := strings.Replace(testCloudSyncManifestJSON, `"0.1.0"`, `"0.2.3"`, 1)
	v3 := strings.Replace(
		strings.Replace(testCloudSyncManifestJSON, `"0.1.0"`, `"0.3.0"`, 1),
		`"ui:panel"`, `"ui:panel", "document:write"`, 1,
	)

	srv, setManifest := newMutableMockPluginRegistry(t, v1)
	a.pluginsUI.httpClient = srv.Client()
	a.pluginsUI.registryURL = srv.URL + "/index.json"
	a.pluginsUI.sync = true

	// Install v0.1.1 and save settings/secret to verify they survive updates.
	a.openPlugins()
	settle(tt)
	if err := tt.Click("安装 云端同步"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("下载并安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	installedV1 := a.findInstalledPlugin(cloudSyncPluginID)
	if installedV1 == nil {
		t.Fatalf("v0.1.1 not installed: installErr=%q", a.pluginsUI.install.err)
	}
	if err := a.pluginsUI.cfg.Save(installedV1.Manifest, map[string]any{"provider": "webdav", "webdavRoot": "KeepMe"}); err != nil {
		t.Fatal(err)
	}
	if err := a.qa.secrets.Set("plugin-"+cloudSyncPluginID+"-webdavPassword", []byte("keep-secret")); err != nil {
		t.Fatal(err)
	}

	// Publish v0.2.3 (same permissions) -> refresh -> direct one-click update.
	setManifest(v2)
	if err := tt.Click("刷新插件列表"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("v0.1.1 → v0.2.3 可更新") {
		t.Fatalf("expected update badge, got %q", tt.Texts())
	}
	if err := tt.Click("更新 云端同步"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil || p.Manifest.Version != "0.2.3" {
		t.Fatalf("expected updated plugin 0.2.3, got %+v", p)
	}
	if a.pluginsUI.install.open {
		t.Fatal("update without new permissions should not open permission modal")
	}
	savedCfg, err := a.pluginsUI.cfg.Load(p.Manifest)
	if err != nil || savedCfg["webdavRoot"] != "KeepMe" {
		t.Fatalf("plugin settings lost across update: %+v, err=%v", savedCfg, err)
	}
	if sec, err := a.qa.secrets.Get("plugin-" + cloudSyncPluginID + "-webdavPassword"); err != nil || string(sec) != "keep-secret" {
		t.Fatalf("plugin secret lost across update: %q, err=%v", sec, err)
	}

	// Publish v0.3.0 (adds document:write permission) -> requires confirmation modal.
	setManifest(v3)
	if err := tt.Click("刷新插件列表"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("更新 云端同步"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.pluginsUI.install.open || !tt.HasText("此更新请求以下权限：") || !tt.HasText("v0.2.3 → v0.3.0") || !tt.HasText("新增") {
		t.Fatalf("expected permission confirmation modal for permission expansion, got %q", tt.Texts())
	}
	if err := tt.Click("下载并更新"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if p := a.findInstalledPlugin(cloudSyncPluginID); p == nil || p.Manifest.Version != "0.3.0" {
		t.Fatalf("expected updated plugin 0.3.0 after confirmation (installErr=%q), got %+v", a.pluginsUI.install.err, p)
	}
}

func TestPluginUpdateAllReviewsEachPackage(t *testing.T) {
	a, tt := libraryApp(t)
	var releases []string
	for _, name := range []string{"Alpha", "Beta"} {
		m := plugin.Manifest{ID: "dev.example." + strings.ToLower(name), Name: name, Version: "1.0.0", Runtime: plugin.RuntimeWASM, Main: "plugin.wasm"}
		raw, _ := json.Marshal(m)
		_, archive, sum := buildMockPluginZip(t, string(raw))
		if _, err := a.plugins.InstallArchive(archive, plugin.Listing{ID: m.ID, Version: m.Version, SHA256: sum}); err != nil {
			t.Fatal(err)
		}
		m.Version = "2.0.0"
		m.Permissions = []plugin.Permission{plugin.PermUIPanel, plugin.PermDocumentRead}
		raw, _ = json.Marshal(m)
		releases = append(releases, string(raw))
	}
	srv := newMockPluginRegistry(t, "", releases...)
	a.pluginsUI.sync = true
	a.pluginsUI.registryURL, a.pluginsUI.httpClient = srv.URL+"/index.json", srv.Client()
	a.reloadPlugins()
	a.openPlugins()
	settle(tt)
	// The catalog summary for Beta omits one permission from the package.
	for i := range a.pluginsUI.remoteCatalog {
		if a.pluginsUI.remoteCatalog[i].ID == "dev.example.beta" {
			a.pluginsUI.remoteCatalog[i].Permissions = []plugin.Permission{plugin.PermUIPanel}
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	click("全部更新")
	if st := a.pluginsUI.install; st.manifest == nil || st.manifest.Name != "Alpha" {
		t.Fatal("missing first confirmation")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if st := a.pluginsUI.install; st.manifest == nil || st.manifest.Name != "Beta" || tt.HasText(pluginPermissionLabel(plugin.PermDocumentRead)) {
		t.Fatal("second confirmation did not show the catalog permissions")
	}
	click("下载并更新")
	if !tt.HasText(pluginPermissionLabel(plugin.PermDocumentRead)) || !tt.HasText("确认更新") {
		t.Fatalf("verified package permissions were not displayed: %q", tt.Texts())
	}
	if os.Getenv("ARCMD_SNAPSHOT") != "" {
		saveSnapshotPNG(t, filepath.Join(snapshotDir(t, ""), "plugin-verified-update.png"), tt)
	}
	for _, id := range []string{"dev.example.alpha", "dev.example.beta"} {
		if got := a.findInstalledPlugin(id).Manifest.Version; got != "1.0.0" {
			t.Fatalf("%s installed before confirmation: %s", id, got)
		}
	}
	click("确认更新")
	if a.findInstalledPlugin("dev.example.beta").Manifest.Version != "2.0.0" || a.findInstalledPlugin("dev.example.alpha").Manifest.Version != "1.0.0" {
		t.Fatal("the decision was applied to the wrong plugin")
	}
}

func TestPluginUpdateHonorsChangesDuringDownload(t *testing.T) {
	a, tt := libraryApp(t)
	v2 := strings.Replace(testCloudSyncManifestJSON, `"0.1.0"`, `"0.2.3"`, 1)
	srv := newMockPluginRegistry(t, "", v2)
	man, archive, sum := buildMockPluginZip(t, testCloudSyncManifestJSON)
	if _, err := a.plugins.InstallArchive(archive, plugin.Listing{ID: man.ID, Version: man.Version, SHA256: sum}); err != nil {
		t.Fatal(err)
	}
	a.pluginsUI.registryURL, a.pluginsUI.httpClient = srv.URL+"/index.json", srv.Client()
	a.reloadPlugins()
	a.openPlugins()
	settle(tt)
	listing, ok := a.availablePluginUpdate(a.findInstalledPlugin(man.ID))
	if !ok {
		t.Fatal("missing catalog update")
	}
	a.search.async = true
	a.pluginsUI.sync = false
	done := make(chan func(), 1)
	a.runAsync = func(f func()) { done <- f }
	a.prefs.AutoUpdatePlugins = true
	a.applyCatalogPluginUpdate(listing, true)
	a.prefs.AutoUpdatePlugins = false
	(<-done)()
	if got := a.findInstalledPlugin(man.ID).Manifest.Version; got != man.Version {
		t.Fatal("disabling automatic updates during download still installed the package")
	}
	a.applyCatalogPluginUpdate(listing, false)
	a.pluginRunState(man.ID).busy = true
	(<-done)()
	if got := a.findInstalledPlugin(man.ID).Manifest.Version; got != man.Version {
		t.Fatal("a plugin that started running during download was replaced")
	}
}

func TestPluginAutoUpdatePreferenceAndBackgroundCheck(t *testing.T) {
	a, tt := libraryApp(t)
	if a.prefs.AutoUpdatePlugins {
		t.Fatal("AutoUpdatePlugins must default to false")
	}
	v1 := strings.Replace(testCloudSyncManifestJSON, `"0.1.0"`, `"0.1.1"`, 1)
	v2 := strings.Replace(testCloudSyncManifestJSON, `"0.1.0"`, `"0.2.3"`, 1)
	v3 := strings.Replace(
		strings.Replace(testCloudSyncManifestJSON, `"0.1.0"`, `"0.3.0"`, 1),
		`"ui:panel"`, `"ui:panel", "document:write"`, 1,
	)

	srv, setManifest := newMutableMockPluginRegistry(t, v1)
	a.pluginsUI.httpClient = srv.Client()
	a.pluginsUI.registryURL = srv.URL + "/index.json"
	a.pluginsUI.sync = true

	// Install v0.1.1 first.
	a.openPlugins()
	settle(tt)
	if err := tt.Click("安装 云端同步"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("下载并安装"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if p := a.findInstalledPlugin(cloudSyncPluginID); p == nil {
		t.Fatalf("v0.1.1 not installed: installErr=%q", a.pluginsUI.install.err)
	}

	// Publish v0.2.3 while AutoUpdatePlugins is false -> advancing time must NOT auto-update.
	setManifest(v2)
	tt.Advance(update.FirstCheck + time.Second)
	settle(tt)
	if p := a.findInstalledPlugin(cloudSyncPluginID); p == nil || p.Manifest.Version != "0.1.1" {
		t.Fatalf("plugin should not auto-update when AutoUpdatePlugins is false: %+v", p)
	}

	// Enable AutoUpdatePlugins via UI switch -> immediately checks and updates v0.1.1 -> v0.2.3.
	if err := tt.Click("切换自动更新官方插件"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.prefs.AutoUpdatePlugins {
		t.Fatal("AutoUpdatePlugins should be persisted true")
	}
	if p := a.findInstalledPlugin(cloudSyncPluginID); p == nil || p.Manifest.Version != "0.2.3" {
		t.Fatalf("expected auto-update to 0.2.3, got %+v", p)
	}

	// Publish v0.3.0 with a new permission -> background check must NOT auto-install.
	setManifest(v3)
	a.notices = nil
	a.deferredNotices = nil
	tt.Advance(update.Interval + time.Second)
	settle(tt)
	if p := a.findInstalledPlugin(cloudSyncPluginID); p == nil || p.Manifest.Version != "0.2.3" {
		t.Fatalf("auto-update must skip updates that add permissions, got %+v", p)
	}
	if !tt.HasText("v0.2.3 → v0.3.0 可更新") {
		t.Fatalf("expected pending update badge after skipped auto-update, got %q", tt.Texts())
	}
}
