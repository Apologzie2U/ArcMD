package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/agentmcp"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/trashbin"
)

// newHeadlessApp constructs a lightweight App backed by ConfigDir and
// DocumentsDir without opening windows, scanning plugins, or loading UI caches.
func newHeadlessApp(cfg Config) (*App, error) {
	a := &App{
		cfg:        cfg,
		store:      space.NewStore(filepath.Join(cfg.ConfigDir, "spaces.json")),
		sessions:   make(map[string]*spaceSession),
		openDocs:   make(map[place]*document),
		readingPos: make(map[place]readingPosition),
		prefStore:  prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")},
		bin:        trashbin.Bin{Dir: filepath.Join(cfg.ConfigDir, "trash")},
		qa:         qaState{secrets: prefs.Secrets{Dir: filepath.Join(cfg.ConfigDir, "credentials")}},
		trashFile:  trashItemHeadless,
	}
	if p, err := a.prefStore.Load(); err == nil {
		a.prefs = p
	} else {
		a.prefs, a.prefsBroken = &prefs.Prefs{Version: prefs.CurrentVersion}, true
	}
	a.systemLanguage = "zh-Hans"
	a.applyLanguage()
	st, err := a.store.Load()
	if err != nil {
		return nil, err
	}
	a.state = st
	a.configureCommentTrash()
	if sp := st.Get(space.ExternalID); sp != nil {
		sp.Name = i18n.T("外部空间")
		sp.Root = filepath.Join(cfg.ConfigDir, "external")
		if err := os.MkdirAll(sp.Root, 0o700); err != nil {
			return nil, err
		}
	}
	if len(st.Spaces) == 0 {
		if err := a.firstRun(); err != nil {
			return nil, err
		}
	}
	a.syncTree()
	return a, nil
}

func (a *App) isLiveWindow() bool {
	return a.win != nil || a.controlExec != nil
}

func decodeParams(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}

func (a *App) handleControl(req ControlRequest) (any, error) {
	switch strings.TrimSpace(req.Action) {
	case "status":
		return a.ctlStatus()
	case "format_guide":
		var p struct {
			Topic string `json:"topic"`
		}
		if err := decodeParams(req.Params, &p); err != nil {
			return nil, err
		}
		return map[string]any{
			"topic":    p.Topic,
			"markdown": agentmcp.FormatGuide(p.Topic),
		}, nil
	case "space.list":
		return a.ctlSpaceList()
	case "space.create":
		return a.ctlSpaceCreate(req.Params)
	case "space.update":
		return a.ctlSpaceUpdate(req.Params)
	case "space.switch":
		return a.ctlSpaceSwitch(req.Params)
	case "space.remove":
		return a.ctlSpaceRemove(req.Params)
	case "doc.list":
		return a.ctlDocList(req.Params)
	case "doc.search":
		return a.ctlDocSearch(req.Params)
	case "doc.read":
		return a.ctlDocRead(req.Params)
	case "doc.create":
		return a.ctlDocCreate(req.Params)
	case "doc.edit":
		return a.ctlDocEdit(req.Params)
	case "doc.organize":
		return a.ctlDocOrganize(req.Params)
	case "doc.delete":
		return a.ctlDocDelete(req.Params)
	case "doc.comments.list":
		return a.ctlDocCommentsList(req.Params)
	case "doc.comments.read":
		return a.ctlDocCommentsRead(req.Params)
	case "doc.comments.create":
		return a.ctlDocCommentsCreate(req.Params)
	case "doc.comments.reply":
		return a.ctlDocCommentsReply(req.Params)
	case "doc.comments.edit":
		return a.ctlDocCommentsEdit(req.Params)
	case "doc.comments.resolve":
		return a.ctlDocCommentsResolve(req.Params, false)
	case "doc.comments.reopen":
		return a.ctlDocCommentsResolve(req.Params, true)
	case "doc.comments.delete":
		return a.ctlDocCommentsDelete(req.Params)
	case "whiteboard.write":
		return a.ctlWhiteboardWrite(req.Params)
	case "database.schema":
		return a.ctlDatabaseSchema(req.Params)
	case "database.records":
		return a.ctlDatabaseRecords(req.Params)
	case "clip.ping":
		return a.ctlClipPing()
	case "clip.context":
		return a.ctlClipContext()
	case "clip.check_url":
		return a.ctlClipCheckURL(req.Params)
	case "clip.upload_asset":
		return a.ctlClipUploadAsset(req.Params)
	case "clip.save":
		res, err := a.ctlClipSave(req.Params)
		if err == nil {
			a.telemetryInc(telemetry.FeatClipperSave)
		}
		return res, err
	case "daily.info":
		return a.ctlDailyInfo(req.Params)
	case "daily.read":
		return a.ctlDailyRead(req.Params)
	case "daily.append":
		return a.ctlDailyWrite(req.Params, false)
	case "daily.prepend":
		return a.ctlDailyWrite(req.Params, true)
	case "tasks.list":
		return a.ctlTasksList(req.Params)
	case "tasks.update":
		return a.ctlTasksUpdate(req.Params)
	case "tags.list":
		return a.ctlTagsList(req.Params)
	case "links.outgoing":
		return a.ctlLinksOutgoing(req.Params)
	case "links.backlinks":
		return a.ctlLinksBacklinks(req.Params)
	case "links.unresolved":
		return a.ctlLinksUnresolved(req.Params)
	case "links.orphans":
		return a.ctlLinksOrphans(req.Params)
	case "links.deadends":
		return a.ctlLinksDeadends(req.Params)
	case "prop.list":
		return a.ctlPropList(req.Params)
	case "prop.read":
		return a.ctlPropRead(req.Params)
	case "prop.set":
		return a.ctlPropSet(req.Params)
	case "prop.remove":
		return a.ctlPropRemove(req.Params)
	case "aliases.list":
		return a.ctlAliasesList(req.Params)
	case "template.list":
		return a.ctlTemplateList(req.Params)
	case "template.read":
		return a.ctlTemplateRead(req.Params)
	case "history.list":
		return a.ctlHistoryList(req.Params)
	case "history.read":
		return a.ctlHistoryRead(req.Params)
	case "history.diff":
		return a.ctlHistoryDiff(req.Params)
	case "history.restore":
		return a.ctlHistoryRestore(req.Params)
	case "export.doc":
		return a.ctlExportDoc(req.Params)
	case "plugin.list":
		return a.ctlPluginList(req.Params)
	case "plugin.info":
		return a.ctlPluginInfo(req.Params)
	case "plugin.enable":
		return a.ctlPluginSetEnabled(req.Params, true)
	case "plugin.disable":
		return a.ctlPluginSetEnabled(req.Params, false)
	case "plugin.install":
		return a.ctlPluginInstall(req.Params)
	case "plugin.uninstall":
		return a.ctlPluginUninstall(req.Params)
	case "doc.active":
		return a.ctlDocActive()
	case "doc.favorites":
		return a.ctlDocFavorites()
	case "doc.pinned":
		return a.ctlDocPinned(req.Params)
	case "doc.folders":
		return a.ctlDocFolders(req.Params)
	case "doc.random":
		return a.ctlDocRandom(req.Params)
	case "doc.outline":
		return a.ctlDocOutline(req.Params)
	case "app.version":
		return a.ctlAppVersion()
	case "app.reload":
		return a.ctlAppReload()
	default:
		return nil, fmt.Errorf("unknown action %q", req.Action)
	}
}

// resolveTargetSpace finds a Space by ID, case-insensitive Name, or Root folder;
// when arg is empty, it returns the active Space.
func (a *App) resolveTargetSpace(arg string) (*space.Space, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		if sp := a.state.ActiveSpace(); sp != nil {
			return sp, nil
		}
		return nil, errors.New("no active space")
	}
	for _, sp := range a.state.Spaces {
		if sp.ID == arg || strings.EqualFold(sp.Name, arg) {
			return sp, nil
		}
	}
	if abs, err := filepath.Abs(arg); err == nil {
		cleanAbs := filepath.Clean(abs)
		for _, sp := range a.state.Spaces {
			if !sp.IsExternal() && filepath.Clean(sp.Root) == cleanAbs {
				return sp, nil
			}
		}
	}
	return nil, fmt.Errorf("space %q not found", arg)
}

func (a *App) saveStateStrict() error {
	a.captureSplits()
	return a.store.Save(a.state)
}
