package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pinyin"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	uiglass "github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	cloudSyncPluginID        = "dev.arcmd.cloud-sync"
	imageHostPluginID        = "dev.arcmd.image-host"
	defaultPluginRegistryURL = "https://github.com/Ciao1019/arcmd-plugins/releases/download/catalog/index.json"
)

type pluginState struct {
	cloudDiscoverySequence uint64
	host                   *plugin.WASMHost
	cfg                    *plugin.ConfigStore
	instances              map[string]plugin.Instance
	startInstance          func(p *plugin.Installed) (plugin.Instance, error)
	cachedConfigs          map[string]map[string]any
	httpClient             *http.Client
	runCtx                 context.Context
	runCancel              context.CancelFunc
	sync                   bool

	query       string
	status      map[string]*pluginRunState
	enabledBufs map[string]*bool
	install     pluginInstallState
	settings    pluginSettingsState
	sheet       pluginSheetState

	catalogRevision    uint64
	registryURL        string
	remoteCatalog      []plugin.Listing
	registryLoading    bool
	registryLoaded     bool
	registryErr        string
	updating           map[string]bool
	manualUpdates      []plugin.Listing
	autoUpdateNext     time.Time
	notifiedPermUpdate map[string]string

	lastAutoSync time.Time
	saveSyncDue  time.Time
	saveSyncArm  bool
	pendingPulls map[string]pendingPullInfo

	pickFile func(done func(path string))
	pickDir  func(done func(path string))
}

type pendingPullInfo struct {
	item    remoteSpaceItem
	created bool
	hadDir  bool
}

type bindConfirmState struct {
	targetRoot  string // selected folder before it is registered as a space
	spaceID     string
	spaceName   string
	item        remoteSpaceItem
	fileCount   int
	starterOnly string
}

type pluginRunState struct {
	busy               bool
	busyCmd            string
	busyLabel          string
	status             string
	err                string
	lastSyncAt         time.Time
	pendingSync        bool
	pendingSyncTrigger string
	pendingSyncQuiet   bool
}

type pluginInstallState struct {
	open         bool
	downloading  bool
	updatingFrom string
	prevPerms    []plugin.Permission
	manifest     *plugin.Manifest
	listing      plugin.Listing
	archive      []byte
	err          string
}

type remoteSpaceItem struct {
	Folder          string                 `json:"folder"`
	RemoteID        string                 `json:"remoteId,omitempty"`
	Name            string                 `json:"name"`
	Icon            string                 `json:"icon,omitempty"`
	Symbol          string                 `json:"symbol,omitempty"`
	Color           string                 `json:"color,omitempty"`
	Theme           *plugin.SpaceThemeInfo `json:"theme,omitempty"`
	AttachmentsDir  string                 `json:"attachmentsDir,omitempty"`
	PerDocAssets    bool                   `json:"perDocAssets,omitempty"`
	DocSubdirAssets bool                   `json:"docSubdirAssets,omitempty"`
	AssetsDirName   string                 `json:"assetsDirName,omitempty"`
	HasMeta         bool                   `json:"hasMeta,omitempty"`
	UpdatedAt       string                 `json:"updatedAt,omitempty"`
}

type pluginSettingsState struct {
	cloudConnection      cloudConnectionSettings
	open                 bool
	pluginID             string
	values               map[string]any
	strBufs              map[string]*string
	boolBufs             map[string]*bool
	segBufs              map[string]*int
	spaceBufs            map[string]*bool
	secretSaved          map[string]bool
	secretSuffix         map[string]string
	secretBufs           map[string]*string
	remoteSpaces         []remoteSpaceItem
	skippedRemoteFolders int
	exactRemoteFolders   bool
	remoteSpacesLoaded   bool
	remoteSpacesLoading  bool
	remoteSpacesErr      string
	remoteSpacesGen      uint64
	scrollToRemote       bool
	pullingFolders       map[string]bool
	lastPulledSpaceID    string
	lastPulledSpaceName  string
	lastPulledCount      int
	bindConfirm          *bindConfirmState
	spacesViewDirty      bool
	spacesViewRevision   uint64
	cachedBindings       map[string]pluginSpaceBinding
	cachedFolderOwners   map[string]string
	cachedLocalFolders   map[string]string
	cachedRemoteFolders  map[string]bool
	cachedRemoteByFolder map[string]remoteSpaceItem
	cachedUnpulled       []remoteSpaceItem
	cachedRemoteLen      int
	cachedRemoteGen      uint64
	cachedLocalCount     int
	err                  string
}

type pluginSheetState struct {
	open     bool
	title    string
	markdown string
	mdOpts   markdown.Options
}

func (a *App) initPlugins() {
	if a.pluginsUI.runCancel != nil {
		a.pluginsUI.runCancel()
	}
	if a.pluginsUI.host != nil {
		_ = a.pluginsUI.host.Close()
		a.pluginsUI.host = nil
	}
	a.pluginsUI.runCtx, a.pluginsUI.runCancel = context.WithCancel(context.Background())
	dataDir := filepath.Join(a.cfg.ConfigDir, "plugins-data")
	a.pluginsUI.cfg = &plugin.ConfigStore{Dir: dataDir}
	a.pluginsUI.instances = map[string]plugin.Instance{}
	a.pluginsUI.cachedConfigs = map[string]map[string]any{}
	a.pluginsUI.status = map[string]*pluginRunState{}
	a.pluginsUI.enabledBufs = map[string]*bool{}
}

func (a *App) ensureWASMHost() (*plugin.WASMHost, error) {
	if a.pluginsUI.host != nil {
		return a.pluginsUI.host, nil
	}
	if a.pluginsUI.runCtx == nil {
		a.pluginsUI.runCtx, a.pluginsUI.runCancel = context.WithCancel(context.Background())
	}
	dataDir := filepath.Join(a.cfg.ConfigDir, "plugins-data")
	if a.pluginsUI.cfg == nil {
		a.pluginsUI.cfg = &plugin.ConfigStore{Dir: dataDir}
	}
	client := a.pluginsUI.httpClient
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	host, err := plugin.NewWASMHost(a.pluginsUI.runCtx, plugin.HostConfig{
		DataDir:    dataDir,
		Config:     a.pluginsUI.cfg,
		Secrets:    a.qa.secrets,
		HTTPClient: func() *http.Client { return client },
	})
	if err != nil {
		return nil, fmt.Errorf(i18n.T("初始化插件运行时失败。%v"), err)
	}
	a.pluginsUI.host = host
	return host, nil
}

func (a *App) closePlugins() {
	if a.pluginsUI.runCancel != nil {
		a.pluginsUI.runCancel()
		a.pluginsUI.runCancel = nil
		a.pluginsUI.runCtx = nil
	}
	for id, inst := range a.pluginsUI.instances {
		_ = inst.Close()
		delete(a.pluginsUI.instances, id)
	}
	if a.pluginsUI.host != nil {
		_ = a.pluginsUI.host.Close()
		a.pluginsUI.host = nil
	}
}

func (a *App) pluginRunState(id string) *pluginRunState {
	if a.pluginsUI.status == nil {
		a.pluginsUI.status = map[string]*pluginRunState{}
	}
	st := a.pluginsUI.status[id]
	if st == nil {
		st = &pluginRunState{}
		a.pluginsUI.status[id] = st
	}
	return st
}

func (a *App) findInstalledPlugin(id string) *plugin.Installed {
	for _, p := range a.installed {
		if p != nil && p.Manifest != nil && p.Manifest.ID == id {
			return p
		}
	}
	return nil
}

func (a *App) enabledPluginVersion(m *plugin.Manifest) *plugin.Installed {
	p := a.findInstalledPlugin(m.ID)
	if p == nil || !p.Enabled || p.Manifest.Version != m.Version {
		return nil
	}
	return p
}

func (a *App) syncPluginInstances() {
	if a.pluginsUI.cachedConfigs != nil {
		clear(a.pluginsUI.cachedConfigs)
	}
	active := map[string]bool{}
	for _, p := range a.installed {
		if p.Enabled {
			active[p.Manifest.ID] = true
		}
	}
	for id, inst := range a.pluginsUI.instances {
		if !active[id] {
			_ = inst.Close()
			delete(a.pluginsUI.instances, id)
		}
	}
}

func (a *App) closePluginInstance(id string) {
	if inst, ok := a.pluginsUI.instances[id]; ok {
		_ = inst.Close()
		delete(a.pluginsUI.instances, id)
	}
	if a.pluginsUI.cachedConfigs != nil {
		delete(a.pluginsUI.cachedConfigs, id)
	}
}

func (a *App) ensurePluginInstance(p *plugin.Installed) (plugin.Instance, error) {
	if p == nil || p.Manifest == nil {
		return nil, errors.New("plugin not found")
	}
	if !p.Enabled {
		return nil, fmt.Errorf(i18n.T("插件「%s」已停用。"), i18n.T(p.Manifest.Name))
	}
	if p.Manifest.Runtime != plugin.RuntimeWASM {
		return nil, fmt.Errorf(i18n.T("%s 需要进程插件运行时支持。"), i18n.T(p.Manifest.Name))
	}
	if inst, ok := a.pluginsUI.instances[p.Manifest.ID]; ok {
		return inst, nil
	}
	var (
		inst plugin.Instance
		err  error
	)
	if a.pluginsUI.startInstance != nil {
		inst, err = a.pluginsUI.startInstance(p)
	} else {
		host, hostErr := a.ensureWASMHost()
		if hostErr != nil {
			return nil, hostErr
		}
		inst, err = host.Start(context.Background(), p)
	}
	if err != nil {
		return nil, err
	}
	if a.pluginsUI.instances == nil {
		a.pluginsUI.instances = map[string]plugin.Instance{}
	}
	a.pluginsUI.instances[p.Manifest.ID] = inst
	return inst, nil
}

func (a *App) pluginConfig(p *plugin.Installed) map[string]any {
	if p == nil || p.Manifest == nil {
		return nil
	}
	if a.pluginsUI.cachedConfigs == nil {
		a.pluginsUI.cachedConfigs = map[string]map[string]any{}
	}
	if cfg, ok := a.pluginsUI.cachedConfigs[p.Manifest.ID]; ok {
		return cfg
	}
	if a.pluginsUI.cfg == nil {
		return nil
	}
	cfg, err := a.pluginsUI.cfg.Load(p.Manifest)
	if err != nil {
		return nil
	}
	a.pluginsUI.cachedConfigs[p.Manifest.ID] = cfg
	return cfg
}

func (a *App) pluginModalOpen() bool {
	return a.pluginsUI.install.open || a.pluginsUI.settings.open || a.pluginsUI.sheet.open || a.gitChanges.open || a.mergeUI.open
}

func pluginIconSVG(name string) *ui.SVG {
	if name == "cloud" {
		return iconCloud
	}
	if name == "image" {
		return iconImage
	}
	if ic := lucideIcons[name]; ic != nil {
		return ic
	}
	return iconPlugins
}

func (a *App) pluginRegistryURL() string {
	if u := strings.TrimSpace(a.pluginsUI.registryURL); u != "" {
		return u
	}
	if u := strings.TrimSpace(os.Getenv("ARCMD_PLUGIN_REGISTRY")); u != "" {
		return u
	}
	if a.win != nil {
		return defaultPluginRegistryURL
	}
	return ""
}

func (a *App) fetchPluginRegistry(force bool) {
	regURL := a.pluginRegistryURL()
	if regURL == "" || a.pluginsUI.registryLoading {
		return
	}
	if a.pluginsUI.registryLoaded && !force {
		return
	}
	a.pluginsUI.registryLoading = true
	a.modelChanged()
	a.pluginsUI.registryErr = ""

	client := a.pluginsUI.httpClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	finish := func(idx *plugin.Index, err error) {
		a.pluginsUI.catalogRevision++
		defer a.modelChanged()
		a.pluginsUI.registryLoading = false
		if err != nil {
			a.pluginsUI.registryErr = err.Error()
			if a.prefs != nil && a.prefs.AutoUpdatePlugins {
				a.pluginsUI.autoUpdateNext = a.now.Add(update.RetryInterval)
			}
			return
		}
		a.pluginsUI.registryLoaded = true
		a.pluginsUI.registryErr = ""
		if idx != nil {
			a.pluginsUI.remoteCatalog = idx.Plugins
		} else {
			a.pluginsUI.remoteCatalog = nil
		}
		if a.prefs != nil && a.prefs.AutoUpdatePlugins {
			a.pluginsUI.autoUpdateNext = a.now.Add(update.Interval)
			for _, listing := range a.updatablePlugins() {
				a.applyCatalogPluginUpdate(listing, true)
			}
		}
	}

	post := a.asyncPost()
	if a.pluginsUI.sync || post == nil {
		idx, err := plugin.FetchIndex(context.Background(), client, regURL)
		finish(idx, err)
		return
	}
	go func() {
		idx, err := plugin.FetchIndex(context.Background(), client, regURL)
		post(func() { finish(idx, err) })
	}()
}

func pluginPermissionLabel(perm plugin.Permission) string {
	switch perm {
	case plugin.PermDocumentRead:
		return i18n.T("读取当前打开的文档")
	case plugin.PermDocumentWrite:
		return i18n.T("修改当前打开的文档")
	case plugin.PermSpaceRead:
		return i18n.T("读取空间内的文档与附件")
	case plugin.PermSpaceWrite:
		return i18n.T("在空间内写入文件并将删除移到废纸篓")
	case plugin.PermNetwork:
		return i18n.T("访问网络")
	case plugin.PermSecrets:
		return i18n.T("在本机凭据目录读写密码与密钥")
	case plugin.PermUIPanel:
		return i18n.T("在界面中显示扩展面板")
	default:
		if desc, ok := plugin.Permissions[perm]; ok {
			return i18n.T(desc)
		}
		return string(perm)
	}
}

func shortCommandLabel(pluginName, cmdTitle string) string {
	if _, after, ok := strings.Cut(cmdTitle, "："); ok {
		return strings.TrimSpace(after)
	}
	if _, after, ok := strings.Cut(cmdTitle, ": "); ok {
		return strings.TrimSpace(after)
	}
	_ = pluginName
	return cmdTitle
}

// libraryPlugins renders the Library -> Plugins page.
func (a *App) libraryPlugins() {
	c := ui.Current()
	t := c.Theme()
	ink := libraryInk(t)

	barH, barMargin, barGap, searchRad, searchPadX, searchIconFS, inputH, inputFS, actSize, actIconFS := float32(36), style.Margin(10, 8, 4, 7), float32(6), float32(10), float32(12), float32(14), float32(24), float32(13), float32(36), float32(15)
	if a.cfg.Phone {
		barH, barMargin, barGap, searchRad, searchPadX, searchIconFS, inputH, inputFS, actSize, actIconFS = 48, style.Margin(4, 4, 8, 4), 8, 16, 14, 18, 32, 15, 48, 19
	}

	ui.Row().Key("plugins-bar").Style(style.Height(barH), style.NoShrink(true), barMargin, style.Gap(barGap), style.Align(style.Center)).Children(func() {
		ui.Row().Key("plugins-search").Style(style.Height(barH), style.Grow(1), style.MinWidth(0), style.Radius(searchRad), style.Padding(0, searchPadX, 0, searchPadX), style.Gap(10), style.Align(style.Center), style.Background(librarySearch(t))).Children(func() {
			ui.Icon(iconSearch).Style(style.FontSize(searchIconFS), style.TextColor(ink.Alpha(0.5)))
			a.textInput(&a.pluginsUI.query).Placeholder(i18n.T("搜索插件…")).Style(style.Grow(1), style.MinWidth(0), style.Height(inputH), style.Padding(0), style.TextColor(ink.Alpha(0.82)), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent), style.FontSize(inputFS)).Label(i18n.T("搜索插件"))

		})
		addBtn := ui.Box().Key("plugins-install-local").Style(style.Width(actSize), style.Height(actSize)).Style(style.NoShrink(true), style.Radius(searchRad), style.Align(style.Center), style.Justify(style.Center), style.Background(librarySearch(t)), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
			Label(i18n.T("从本地安装插件…")).Tooltip(i18n.T("从本地安装插件 (.zip)"))
		addBtn.Style(style.Hover(style.Background(hoverFill(t))))
		addBtn.Children(func() {
			ui.Icon(iconPlus).Style(style.FontSize(actIconFS), style.TextColor(ink.Alpha(0.75)))
		})
		addBtn.OnClick(func() {
			a.pickLocalPluginArchive()
		})
		if a.pluginRegistryURL() != "" {
			refBtn := ui.Box().Key("plugins-refresh").Style(style.Width(actSize), style.Height(actSize)).Style(style.NoShrink(true), style.Radius(searchRad), style.Align(style.Center), style.Justify(style.Center), style.Background(librarySearch(t)), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
				Disabled(func() bool { a.watchModel(); return a.pluginsUI.registryLoading }).
				Label(i18n.T("刷新插件列表")).Tooltip(i18n.T("刷新插件列表"))
			if !a.pluginsUI.registryLoading {
				refBtn.Style(style.Hover(style.Background(hoverFill(t))))
			}
			refCol := ink.Alpha(0.75)
			if a.pluginsUI.registryLoading {
				refCol = ink.Alpha(0.35)
			}
			refBtn.Children(func() {
				ui.Icon(iconRefresh).Style(style.FontSize(actIconFS), style.TextColor(refCol))
			})
			refBtn.OnClick(func() {
				a.fetchPluginRegistry(true)
			})
		}
	})

	type listKey struct {
		query, failure string
		revision       uint64
		loading        bool
		autoUpdate     bool
	}
	ui.DynamicOn(func() listKey {
		a.watchModel()
		autoUpdate := a.prefs != nil && a.prefs.AutoUpdatePlugins
		return listKey{a.pluginsUI.query, a.pluginsUI.registryErr, a.pluginsUI.catalogRevision, a.pluginsUI.registryLoading, autoUpdate}
	}, func(k listKey) { a.pluginList(k.query, t, ink) })
}

func (a *App) pluginList(query string, t *ui.Theme, ink style.Color) {
	words := strings.Fields(strings.ToLower(query))
	matches := func(name, desc, id string) bool {
		if len(words) == 0 {
			return true
		}
		hay := strings.ToLower(name + " " + i18n.T(name) + " " + desc + " " + i18n.T(desc) + " " + id)
		for _, w := range words {
			if !pinyin.ContainsToken(hay, w) {
				return false
			}
		}
		return true
	}

	var shownInstalled []*plugin.Installed
	installedIDs := make(map[string]bool, len(a.installed))
	for _, p := range a.installed {
		installedIDs[p.Manifest.ID] = true
		if matches(p.Manifest.Name, p.Manifest.Description, p.Manifest.ID) {
			shownInstalled = append(shownInstalled, p)
		}
	}

	var shownRemote []plugin.Listing
	for _, listing := range a.pluginsUI.remoteCatalog {
		if installedIDs[listing.ID] {
			continue
		}
		if matches(listing.Name, listing.Description, listing.ID) {
			shownRemote = append(shownRemote, listing)
		}
	}

	updatable := a.updatablePlugins()
	hasCatalogSection := len(shownRemote) > 0 || a.pluginsUI.registryLoading || a.pluginsUI.registryErr != ""
	showAutoToggle := a.pluginRegistryURL() != "" && len(words) == 0 && a.prefs != nil
	if len(shownInstalled) == 0 && len(a.brokenPlugins) == 0 && !hasCatalogSection {
		if len(words) > 0 {
			ui.Text(i18n.T("没有符合搜索的插件")).Style(style.FontSize(13), style.TextColor(ink.Alpha(0.55)), style.AlignSelf(style.Center), style.Margin(24, 0, 0, 0))
			return
		}
		libraryEmpty(iconPlugins, i18n.T("暂无插件"), i18n.T("点击右上角 + 安装本地 .zip 插件包。"))
		return
	}

	ui.ScrollView().Key("plugins-list").Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 8, 12, 8), style.Gap(8)).Children(func() {
		if len(shownInstalled) > 0 {
			ui.Row().Key("installed-header").Style(style.Padding(4, 4, 0, 4), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(i18n.T("已安装")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(ink.Alpha(0.6)))
				ui.Spacer()
				if len(updatable) > 1 {
					a.pluginGlassButton("update-all-plugins", i18n.T("全部更新"), i18n.T("全部更新"), len(a.pluginsUI.updating) > 0).OnClick(func() {
						a.updateAllPluginsFromCatalog()
					})
				}
			})
			for _, p := range shownInstalled {
				ui.DynamicOn(func() pluginRunState { a.watchModel(); return *a.pluginRunState(p.Manifest.ID) }, func(pluginRunState) { a.installedPluginCard(p) })
			}
		}
		if len(a.brokenPlugins) > 0 && len(words) == 0 {
			ui.Text(i18n.T("损毁的插件")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Danger), style.Padding(6, 4, 0, 4))
			for _, b := range a.brokenPlugins {
				card := ui.Column().Key("broken-"+filepath.Base(b.Dir)).Style(style.Padding(10, 12), style.Gap(4), style.Radius(14), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: -4, Color: pluginCardShadow(t)}), style.BorderWidth(1), style.BorderColor(style.Palette.Danger.Alpha(0.35))).Material(uiglass.Blur{Radius: 16})

				card.Draw(func(pt *ui.Painter, r ui.Rect) { paintPluginGlassCard(pt, t, r, 14) })
				card.Children(func() {
					ui.Text(filepath.Base(b.Dir)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink.Alpha(0.88)))
					ui.Text(b.Err.Error()).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
				})
			}
		}
		if hasCatalogSection {
			ui.Text(i18n.T("官方插件")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(ink.Alpha(0.6)), style.Padding(6, 4, 0, 4))
			for _, listing := range shownRemote {
				a.remoteCatalogPluginCard(listing)
			}
			if a.pluginsUI.registryLoading {
				ui.Text(i18n.T("正在获取远程插件列表…")).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.55)), style.Padding(2, 4))
			} else if a.pluginsUI.registryErr != "" {
				ui.Column().Key("plugin-registry-error").Style(style.Gap(8), style.Padding(2, 4), style.Align(style.Start)).Children(func() {
					ui.Textf(i18n.T("获取插件市场失败：%v"), a.pluginsUI.registryErr).
						Style(style.FontSize(12), style.TextColor(style.Palette.Danger.Alpha(0.85)))
					a.pluginGlassButton("retry-plugin-registry", i18n.T("重试"), i18n.T("重试"), false).OnClick(func() {
						a.fetchPluginRegistry(true)
					})
				})
			}
		}
		if showAutoToggle {
			pluginGlassCard("plugin-auto-update").Children(func() {
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1.5)).Children(func() {
						ui.Text(i18n.T("自动更新官方插件")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink.Alpha(0.9)))
						ui.Text(i18n.T("后台检查目录并自动更新无新增权限的官方插件")).Style(style.FontSize(11.5), style.LineHeight(1.4), style.TextColor(ink.Alpha(0.58)))
					})
					auto := ui.NewSignal(a.prefs.AutoUpdatePlugins)
					ui.Switch(auto, "").Key("toggle-plugin-auto-update").Label(i18n.T("切换自动更新官方插件")).OnChange(func() {
						a.toggleAutoUpdatePlugins()
					})
				})
			})
		}
	})
}

func pluginGlassCard(key string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	card := ui.Column().Key(key).Style(style.Padding(12, 13), style.Gap(9), style.Radius(14), style.BorderWidth(1), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: -4, Color: pluginCardShadow(t)})).Material(uiglass.Blur{Radius: 18}).
		Style(ui.BorderGradient(pluginCardRimGradient(t)))

	card.Draw(func(pt *ui.Painter, r ui.Rect) {
		paintPluginGlassCard(pt, t, r, 14)
	})
	return card
}

func pluginGlassIconTile(icon *ui.SVG, color style.Color) {
	c := ui.Current()
	t := c.Theme()
	ui.Box().Style(style.Width(34), style.Height(34)).Style(style.NoShrink(true), style.Radius(9), style.Align(style.Center), style.Justify(style.Center), ui.GradientFill(pluginTileSheen(t)), style.BorderWidth(1), style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: -1, Color: pluginCardShadow(t)})).Style(ui.BorderGradient(pluginTileRim(t))).
		Children(func() {
			ui.Icon(icon).Style(style.FontSize(16), style.TextColor(color))
		})
}

func (a *App) pluginGlassButton(key, text, label string, disabled bool) ui.Element {
	c := ui.Current()
	t := c.Theme()
	ink := libraryInk(t)
	if label == "" {
		label = text
	}
	h, padX, rad, fs := float32(28), float32(12), float32(9), float32(12.5)
	if a.cfg.Phone {
		h, padX, rad, fs = 40, 14, 12, 13.5
	}
	b := ui.Row().Key(key).Style(style.Height(h), style.Padding(0, padX, 0, padX), style.Radius(rad), style.Align(style.Center), style.Justify(style.Center)).
		Focusable().Role(ui.RoleButton).Label(label).Disabled(disabled)
	textCol := ink.Alpha(0.86)
	if disabled {
		b.Style(ui.GradientFill(pluginButtonSheen(t, false, false))).Style(ui.LiveOpacity(0.5)).
			Style(style.BorderWidth(1)).Style(ui.BorderGradient(pluginButtonRimGradient(t)))
		textCol = ink.Alpha(0.5)
	} else {
		b.Style(style.Cursor(style.CursorPointer))
		b.Style(ui.GradientFill(pluginButtonSheen(t, false, false)), style.Hover(ui.GradientFill(pluginButtonSheen(t, true, false))), style.Pressed(ui.GradientFill(pluginButtonSheen(t, true, true)))).
			Style(style.BorderWidth(1)).Style(ui.BorderGradient(pluginButtonRimGradient(t))).
			Style(style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 5, Spread: -1, Color: pluginCardShadow(t)}))
	}
	b.Children(func() {
		ui.Text(text).Style(style.FontSize(fs), style.FontWeight(500), style.TextColor(textCol), style.NoWrap(true))
	})
	return b
}

func (a *App) installedPluginCard(p *plugin.Installed) {
	c := ui.Current()
	t := c.Theme()
	ink := libraryInk(t)
	m := p.Manifest
	name := i18n.T(m.Name)
	st := a.pluginRunState(m.ID)
	updateListing, hasUpdate := a.availablePluginUpdate(p)
	isUpdating := a.isPluginUpdating(m.ID)
	titleFS, metaFS, descFS, menuSize := float32(14), float32(11), float32(12), float32(28)
	if a.cfg.Phone {
		titleFS, metaFS, descFS, menuSize = 15.5, 12, 13.5, 40
	}

	pluginGlassCard("installed-" + m.ID).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			iconCol := ink.Alpha(0.45)
			if p.Enabled {
				iconCol = style.Palette.Accent
			}
			pluginGlassIconTile(pluginIconSVG(m.Icon), iconCol)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1.5)).Children(func() {
				ui.Text(name).Style(style.FontSize(titleFS), style.FontWeight(600), style.TextColor(ink.Alpha(0.92)), style.SingleLine(true))
				verText := "v" + m.Version
				verCol := ink.Alpha(0.52)
				if hasUpdate {
					verText = fmt.Sprintf(i18n.T("v%s → v%s 可更新"), m.Version, updateListing.Version)
					verCol = style.Palette.Accent
				}
				ui.Text(verText).Style(style.FontSize(metaFS), style.TextColor(verCol), style.SingleLine(true))
			})
			enabled := ui.NewSignal(p.Enabled)
			ui.Switch(enabled, "").Key("toggle-" + m.ID).Label(i18n.T("启用 ") + name).OnChange(func() { a.setPluginEnabled(m.ID, enabled.Peek()) })
		})
		if m.Description != "" {
			ui.Text(i18n.T(m.Description)).Style(style.FontSize(descFS), style.LineHeight(1.48), style.TextColor(ink.Alpha(0.72)))
		}
		switch {
		case isUpdating:
			ui.Text(i18n.T("正在更新…")).Style(style.FontSize(metaFS+1), style.TextColor(style.Palette.Accent))
		case st.busy:
			ui.Text(i18n.T("正在执行…")).Style(style.FontSize(metaFS+1), style.TextColor(style.Palette.Accent))
		case st.err != "":
			ui.Text(st.err).Style(style.FontSize(metaFS+1), style.TextColor(style.Palette.Danger))
		case st.status != "":
			ui.Text(st.status).Style(style.FontSize(metaFS+1), style.TextColor(ink.Alpha(0.65)))
		}
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			if hasUpdate {
				updLabel := i18n.T("更新")
				if isUpdating {
					updLabel = i18n.T("正在更新…")
				}
				a.pluginGlassButton("update-"+m.ID, updLabel, i18n.T("更新 ")+name, st.busy || isUpdating).Tooltip(fmt.Sprintf(i18n.T("更新到 v%s"), updateListing.Version)).OnClick(func() {
					a.updatePluginFromCatalog(updateListing)
				})
			}
			if p.Enabled {
				for _, pc := range m.Contributes.Commands {
					if !pc.Primary {
						continue
					}
					cmd := pc
					btnLabel := i18n.T(shortCommandLabel(m.Name, cmd.Title))
					a.pluginGlassButton("primary-"+m.ID+"-"+cmd.ID, btnLabel, "", st.busy || isUpdating).OnClick(func() {
						a.runPluginCommand(p, cmd.ID, nil, false)
					})
					break
				}
				if m.ID == cloudSyncPluginID {
					a.pluginGlassButton("git-"+m.ID, i18n.T("变更"), i18n.T("查看变更与冲突"), false).OnClick(func() {
						a.openGitChanges()
					})
				}
				if len(m.Contributes.Settings) > 0 {
					a.pluginGlassButton("settings-"+m.ID, i18n.T("设置…"), name+" "+i18n.T("设置"), false).OnClick(func() {
						a.openPluginSettings(m.ID)
					})
				}
			} else if !hasUpdate {
				ui.Text(i18n.T("已停用")).Style(style.FontSize(descFS), style.TextColor(ink.Alpha(0.45)))
			}
			ui.Spacer()
			a.iconMenuButton("menu-"+m.ID, iconEllipsis, name+i18n.T(" 的菜单"), i18n.T("更多"), false,
				func(menu *editor.PopupMenu) {
					if hasUpdate {
						menuItem(menu, iconRefresh, fmt.Sprintf(i18n.T("更新到 v%s"), updateListing.Version)).Disabled(st.busy || isUpdating).OnClick(func() {
							a.updatePluginFromCatalog(updateListing)
						})
						menu.Separator()
					}
					if p.Enabled {
						for _, pc := range m.Contributes.Commands {
							if pc.Hidden {
								continue
							}
							cmd := pc
							menuItem(menu, iconPlugins, i18n.T(cmd.Title)).Disabled(st.busy).OnClick(func() {
								a.runPluginCommand(p, cmd.ID, nil, false)
							})
						}
						if len(m.Contributes.Settings) > 0 {
							menuItem(menu, iconSettings, i18n.T("设置…")).OnClick(func() {
								a.openPluginSettings(m.ID)
							})
						}
						menu.Separator()
					}
					menuItem(menu, iconFolderOpen, i18n.RevealInFileManager()).OnClick(func() {
						revealDir(p.Dir)
					})
					menuDangerItem(menu, iconTrash, i18n.T("卸载插件")).OnClick(func() {
						a.uninstallPlugin(m.ID)
					})
				}).Style(style.Width(menuSize), style.Height(menuSize))
		})
	})
}

func (a *App) remoteCatalogPluginCard(listing plugin.Listing) {
	a.catalogPluginCardView(listing.ID, listing.Name, listing.Version, listing.Author, listing.Description, listing.Icon, func() {
		a.promptInstallRemotePlugin(listing)
	})
}

func (a *App) catalogPluginCardView(id, rawName, version, author, desc, icon string, onInstall func()) {
	c := ui.Current()
	ink := libraryInk(c.Theme())
	name := i18n.T(rawName)
	titleFS, metaFS, descFS := float32(14), float32(11), float32(12)
	if a.cfg.Phone {
		titleFS, metaFS, descFS = 15.5, 12, 13.5
	}

	pluginGlassCard("catalog-" + id).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			pluginGlassIconTile(pluginIconSVG(icon), style.Palette.Accent)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1.5)).Children(func() {
				ui.Text(name).Style(style.FontSize(titleFS), style.FontWeight(600), style.TextColor(ink.Alpha(0.92)), style.SingleLine(true))
				meta := "v" + version
				if author != "" {
					meta += " · " + author
				}
				ui.Text(meta).Style(style.FontSize(metaFS), style.TextColor(ink.Alpha(0.54)), style.SingleLine(true))
			})
			a.pluginGlassButton("install-"+id, i18n.T("安装"), i18n.T("安装 ")+name, false).OnClick(func() {
				onInstall()
			})
		})
		if desc != "" {
			ui.Text(i18n.T(desc)).Style(style.FontSize(descFS), style.LineHeight(1.48), style.TextColor(ink.Alpha(0.72)))
		}
	})
}

func (a *App) promptInstallPlugin(man *plugin.Manifest, listing plugin.Listing, archive []byte) {
	a.pluginsUI.install = pluginInstallState{
		open:     true,
		manifest: man,
		listing:  listing,
		archive:  archive,
	}
}

func (a *App) promptUpdatePlugin(prev *plugin.Manifest, man *plugin.Manifest, listing plugin.Listing, archive []byte) {
	var prevVer string
	var prevPerms []plugin.Permission
	if prev != nil {
		prevVer = prev.Version
		prevPerms = prev.Permissions
	}
	a.pluginsUI.install = pluginInstallState{
		open:         true,
		updatingFrom: prevVer,
		prevPerms:    prevPerms,
		manifest:     man,
		listing:      listing,
		archive:      archive,
	}
}

func (a *App) listingManifest(listing plugin.Listing) *plugin.Manifest {
	return &plugin.Manifest{
		ID:          listing.ID,
		Name:        listing.Name,
		Version:     listing.Version,
		Description: listing.Description,
		Author:      listing.Author,
		Homepage:    listing.Homepage,
		Icon:        listing.Icon,
		Runtime:     plugin.RuntimeWASM,
		Permissions: listing.Permissions,
	}
}

func (a *App) promptInstallRemotePlugin(listing plugin.Listing) {
	a.pluginsUI.install = pluginInstallState{
		open:     true,
		manifest: a.listingManifest(listing),
		listing:  listing,
	}
}

func (a *App) promptUpdateRemotePlugin(prev *plugin.Manifest, listing plugin.Listing) {
	a.promptUpdatePlugin(prev, a.listingManifest(listing), listing, nil)
}

func (a *App) availablePluginUpdate(p *plugin.Installed) (plugin.Listing, bool) {
	if p == nil || p.Manifest == nil {
		return plugin.Listing{}, false
	}
	for _, listing := range a.pluginsUI.remoteCatalog {
		if listing.ID == p.Manifest.ID && plugin.IsNewerVersion(listing.Version, p.Manifest.Version) {
			return listing, true
		}
	}
	return plugin.Listing{}, false
}

func (a *App) updatablePlugins() []plugin.Listing {
	var out []plugin.Listing
	for _, p := range a.installed {
		if listing, ok := a.availablePluginUpdate(p); ok {
			out = append(out, listing)
		}
	}
	return out
}

func (a *App) isPluginUpdating(id string) bool {
	return a.pluginsUI.updating[id]
}

func (a *App) setPluginUpdating(id string, on bool) {
	if a.pluginsUI.updating == nil {
		a.pluginsUI.updating = map[string]bool{}
	}
	if on {
		a.pluginsUI.updating[id] = true
	} else {
		delete(a.pluginsUI.updating, id)
	}
	a.pluginsUI.catalogRevision++
	a.modelChanged()
}

func (a *App) pluginHTTPClient(timeout time.Duration) *http.Client {
	if a.pluginsUI.httpClient != nil {
		return a.pluginsUI.httpClient
	}
	return &http.Client{Timeout: timeout}
}

// Prepare the package off the window thread. Only the permission decision and
// final directory rename belong on the UI thread.
func (a *App) preparePluginInstall(listing plugin.Listing, archive []byte, finish func([]byte, *plugin.StagedInstall, error)) {
	mgr, client := a.plugins, a.pluginHTTPClient(60*time.Second)
	ctx := a.pluginsUI.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	prepare := func() func() {
		var staged *plugin.StagedInstall
		var err error
		if len(archive) == 0 {
			archive, staged, err = mgr.PrepareDownload(ctx, client, listing)
		} else {
			staged, err = mgr.PrepareArchive(archive, listing)
		}
		// A closed window can discard its queued callbacks.
		var stopCleanup func() bool
		if staged != nil {
			stopCleanup = context.AfterFunc(ctx, staged.Discard)
		}
		return func() {
			if staged != nil {
				if !stopCleanup() {
					return
				}
				defer staged.Discard()
			}
			if ctx.Err() == nil {
				finish(archive, staged, err)
			}
		}
	}
	post := a.asyncPost()
	if post == nil || a.pluginsUI.sync {
		prepare()()
		return
	}
	go func() { post(prepare()) }()
}

func (a *App) notifyPluginNewPermissionUpdate(rawName, id, version string) {
	if a.pluginsUI.notifiedPermUpdate == nil {
		a.pluginsUI.notifiedPermUpdate = map[string]string{}
	}
	if a.pluginsUI.notifiedPermUpdate[id] == version {
		return
	}
	a.pluginsUI.notifiedPermUpdate[id] = version
	a.notify("插件「%s」有新版本 v%s（包含新增权限），请前往插件页确认更新。", i18n.T(rawName), version)
}

func (a *App) updatePluginFromCatalog(listing plugin.Listing) {
	a.queuePluginUpdates([]plugin.Listing{listing})
}

func (a *App) updateAllPluginsFromCatalog() {
	a.queuePluginUpdates(a.updatablePlugins())
}

func (a *App) queuePluginUpdates(listings []plugin.Listing) {
	for _, l := range listings {
		if !a.isPluginUpdating(l.ID) && !slices.ContainsFunc(a.pluginsUI.manualUpdates, func(q plugin.Listing) bool { return q.ID == l.ID }) {
			a.pluginsUI.manualUpdates = append(a.pluginsUI.manualUpdates, l)
		}
	}
	a.modelChanged()
}

func (a *App) applyCatalogPluginUpdate(listing plugin.Listing, auto bool) {
	cur := a.findInstalledPlugin(listing.ID)
	if cur == nil || !plugin.IsNewerVersion(listing.Version, cur.Manifest.Version) {
		return
	}
	if a.isPluginUpdating(listing.ID) || a.pluginRunState(listing.ID).busy {
		return
	}
	if len(plugin.AddedPermissions(cur.Manifest.Permissions, listing.Permissions)) > 0 {
		if auto {
			a.notifyPluginNewPermissionUpdate(cur.Manifest.Name, listing.ID, listing.Version)
		} else {
			a.promptUpdateRemotePlugin(cur.Manifest, listing)
		}
		return
	}
	a.setPluginUpdating(listing.ID, true)
	a.preparePluginInstall(listing, nil, func(archive []byte, staged *plugin.StagedInstall, err error) {
		a.setPluginUpdating(listing.ID, false)
		latestCur := a.findInstalledPlugin(listing.ID)
		if err != nil {
			if auto {
				a.pluginsUI.autoUpdateNext = a.now.Add(update.RetryInterval)
			} else {
				name := listing.Name
				if latestCur != nil && latestCur.Manifest != nil {
					name = latestCur.Manifest.Name
				}
				a.notify("更新插件「%s」失败。%v", i18n.T(name), err)
			}
			return
		}
		man := staged.Manifest
		if latestCur == nil || !plugin.IsNewerVersion(man.Version, latestCur.Manifest.Version) || (auto && !a.prefs.AutoUpdatePlugins) {
			return
		}
		if a.pluginRunState(listing.ID).busy {
			if !auto {
				a.queuePluginUpdates([]plugin.Listing{listing})
			}
			return
		}
		if pluginNeedsReview(latestCur.Manifest, man) {
			if auto {
				a.notifyPluginNewPermissionUpdate(man.Name, listing.ID, man.Version)
			} else if a.pluginsUI.install.open {
				// A different confirmation opened during the download. Resume after it closes.
				a.pluginsUI.manualUpdates = append(a.pluginsUI.manualUpdates, listing)
			} else {
				a.promptUpdatePlugin(latestCur.Manifest, man, listing, archive)
			}
			return
		}
		inst, err := staged.CommitUpdate(latestCur.Manifest)
		if err != nil {
			if !auto {
				a.notify("更新插件「%s」失败。%v", i18n.T(latestCur.Manifest.Name), err)
			}
			return
		}
		a.closePluginInstance(listing.ID)
		a.reloadPlugins()
		a.notifyPluginUpdated(inst.Manifest, auto)
	})
}

func (a *App) notifyPluginUpdated(m *plugin.Manifest, auto bool) {
	name := i18n.T(m.Name)
	unknown := strings.Join(m.UnknownMenuLocations(), ", ")
	switch {
	case auto && unknown != "":
		a.notify("已自动更新插件「%s」到 v%s（已忽略不支持的菜单位置：%s）。", name, m.Version, unknown)
	case unknown != "":
		a.notify("已更新插件「%s」到 v%s（已忽略不支持的菜单位置：%s）。", name, m.Version, unknown)
	case auto:
		a.notify("已自动更新插件「%s」到 v%s。", name, m.Version)
	default:
		a.notify("已更新插件「%s」到 v%s。", name, m.Version)
	}
}

func (a *App) toggleAutoUpdatePlugins() {
	if a.prefs == nil {
		return
	}
	a.prefs.AutoUpdatePlugins = !a.prefs.AutoUpdatePlugins
	a.savePrefs()
	a.pluginsUI.catalogRevision++
	a.modelChanged()
	if a.prefs.AutoUpdatePlugins && a.pluginRegistryURL() != "" {
		a.pluginsUI.autoUpdateNext = time.Time{}
		a.fetchPluginRegistry(true)
	}
}

// pluginUpdateTick checks the official plugin catalog on launch and
// periodically while AutoUpdatePlugins is enabled.
func (a *App) pluginUpdateTick() {
	// Only one manual download or confirmation owns the dialog at a time.
	for len(a.pluginsUI.manualUpdates) > 0 && !a.pluginsUI.install.open && len(a.pluginsUI.updating) == 0 {
		i := slices.IndexFunc(a.pluginsUI.manualUpdates, func(l plugin.Listing) bool { return !a.pluginRunState(l.ID).busy })
		if i < 0 {
			break
		}
		next := a.pluginsUI.manualUpdates[i]
		a.pluginsUI.manualUpdates = slices.Delete(a.pluginsUI.manualUpdates, i, i+1)
		a.applyCatalogPluginUpdate(next, false)
	}
	if a.prefs == nil || !a.prefs.AutoUpdatePlugins || a.pluginRegistryURL() == "" || len(a.installed) == 0 {
		return
	}
	c := ui.Current()
	now := c.Now()
	if a.pluginsUI.autoUpdateNext.IsZero() {
		a.pluginsUI.autoUpdateNext = now.Add(update.FirstCheck)
	}
	if update.Due(a.pluginsUI.autoUpdateNext, now) {
		a.pluginsUI.autoUpdateNext = now.Add(update.Interval)
		if !a.pluginsUI.registryLoading {
			a.fetchPluginRegistry(true)
		}
	}
	if wait := a.pluginsUI.autoUpdateNext.Sub(now); wait > 0 {
		a.wakeModelAfter(wait)
	}
}

func (a *App) pickLocalPluginArchive() {
	openArchive := func(filePath string) {
		if filePath == "" {
			return
		}
		b, err := os.ReadFile(filePath)
		if err != nil {
			a.notify("读取插件包失败。%v", err)
			return
		}
		man, shaHex, err := plugin.InspectArchive(b)
		if err != nil {
			a.notify("无效的插件包。%v", err)
			return
		}
		listing := plugin.Listing{
			ID:          man.ID,
			Name:        man.Name,
			Version:     man.Version,
			Description: man.Description,
			Author:      man.Author,
			Icon:        man.Icon,
			Permissions: man.Permissions,
			SHA256:      shaHex,
		}
		if cur := a.findInstalledPlugin(man.ID); cur != nil && cur.Manifest != nil {
			a.promptUpdatePlugin(cur.Manifest, man, listing, b)
			return
		}
		a.promptInstallPlugin(man, listing, b)
	}
	if a.pluginsUI.pickFile != nil {
		a.pluginsUI.pickFile(openArchive)
		return
	}
	win := a.win
	opts := mygo.OpenDialogOptions{
		Parent: win,
		Title:  i18n.T("选择插件安装包 (.zip)"),
		Filters: []mygo.FileFilter{
			{Name: i18n.T("插件包"), Extensions: []string{"zip"}},
		},
	}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err != nil || len(paths) == 0 {
			return
		}
		win.Update(func() { openArchive(paths[0]) })
	}()
}

func (a *App) confirmInstallPlugin() {
	st := &a.pluginsUI.install
	if !st.open || st.manifest == nil || st.downloading {
		return
	}
	listing, reviewed := st.listing, st.manifest
	updatingFrom := st.updatingFrom
	st.downloading = true
	st.err = ""
	a.modelChanged()
	a.preparePluginInstall(listing, st.archive, func(archive []byte, staged *plugin.StagedInstall, err error) {
		if !st.open || st.manifest != reviewed {
			return
		}
		defer a.modelChanged()
		st.downloading = false
		if err != nil {
			st.err = err.Error()
			return
		}
		cur := a.findInstalledPlugin(listing.ID)
		if (updatingFrom == "" && cur != nil) || (updatingFrom != "" && (cur == nil || cur.Manifest.Version != updatingFrom)) {
			*st = pluginInstallState{}
			a.notify("插件的安装状态已更改，请重新检查更新。")
			return
		}
		man := staged.Manifest
		if pluginNeedsReview(reviewed, man) {
			// Only grant the permissions displayed for this exact package.
			st.manifest, st.archive = man, archive
			return
		}
		if a.pluginRunState(listing.ID).busy {
			st.err = i18n.T("插件正在运行，请稍后重试。")
			return
		}
		var inst *plugin.Installed
		if cur == nil {
			inst, err = staged.Commit()
		} else {
			inst, err = staged.CommitUpdate(cur.Manifest)
		}
		if err != nil {
			st.err = err.Error()
			return
		}
		if updatingFrom == "" {
			if err := a.plugins.SetEnabled(inst.Manifest.ID, true); err != nil {
				st.err = err.Error()
				return
			}
		}
		id := inst.Manifest.ID
		*st = pluginInstallState{}
		a.closePluginInstance(id)
		a.reloadPlugins()
		if updatingFrom != "" {
			a.notifyPluginUpdated(inst.Manifest, false)
			return
		}
		name := i18n.T(inst.Manifest.Name)
		if unknownMenus := inst.Manifest.UnknownMenuLocations(); len(unknownMenus) > 0 {
			a.notify("已安装插件「%s」（已忽略不支持的菜单位置：%s）。", name, strings.Join(unknownMenus, ", "))
		} else {
			a.notify("已安装插件「%s」。", name)
		}
		if len(inst.Manifest.Contributes.Settings) > 0 {
			a.openPluginSettings(id)
		}
	})
}

func pluginNeedsReview(reviewed, next *plugin.Manifest) bool {
	return (next.Runtime == plugin.RuntimeProcess && reviewed.Runtime != next.Runtime) ||
		len(plugin.AddedPermissions(reviewed.Permissions, next.Permissions)) > 0
}

func (a *App) setPluginEnabled(id string, on bool) {
	if err := a.plugins.SetEnabled(id, on); err != nil {
		a.notify("更新插件状态失败。%v", err)
		return
	}
	if !on {
		a.closePluginInstance(id)
	}
	a.reloadPlugins()
}

func (a *App) uninstallPlugin(id string) {
	p := a.findInstalledPlugin(id)
	name := id
	if p != nil {
		name = i18n.T(p.Manifest.Name)
	}
	a.closePluginInstance(id)
	if err := a.plugins.Uninstall(id); err != nil {
		a.notify("卸载插件失败。%v", err)
		return
	}
	if a.pluginsUI.settings.open && a.pluginsUI.settings.pluginID == id {
		a.pluginsUI.settings = pluginSettingsState{}
	}
	delete(a.pluginsUI.status, id)
	a.reloadPlugins()
	a.notify("已卸载插件「%s」。", name)
}

func (a *App) canPullCloudSpaces() bool {
	p := a.findInstalledPlugin(cloudSyncPluginID)
	return p != nil && p.Enabled && pluginHasCommand(p.Manifest, "list-remote-spaces")
}

func (a *App) openCloudSyncPull() {
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil || !p.Enabled {
		a.openPlugins()
		return
	}
	a.openPluginSettings(cloudSyncPluginID)
	a.pluginsUI.settings.scrollToRemote = true
}

func (a *App) openPluginSettings(id string) {
	p := a.findInstalledPlugin(id)
	if p == nil || p.Manifest == nil {
		return
	}
	vals, err := a.pluginsUI.cfg.Load(p.Manifest)
	if err != nil {
		a.notify("读取插件设置失败。%v", err)
		return
	}
	ss := pluginSettingsState{
		open:         true,
		pluginID:     id,
		values:       vals,
		strBufs:      map[string]*string{},
		boolBufs:     map[string]*bool{},
		segBufs:      map[string]*int{},
		spaceBufs:    map[string]*bool{},
		secretSaved:  map[string]bool{},
		secretSuffix: map[string]string{},
		secretBufs:   map[string]*string{},
	}
	for _, f := range p.Manifest.Contributes.Settings {
		switch f.Type {
		case "secret":
			empty := ""
			ss.secretBufs[f.ID] = &empty
			if sk, serr := plugin.SecretKey(id, f.ID); serr == nil && a.qa.secrets != nil {
				if raw, gerr := a.qa.secrets.Get(sk); gerr == nil && len(raw) > 0 {
					ss.secretSaved[f.ID] = true
					ss.secretSuffix[f.ID] = lastRunes(string(raw), 4)
				}
			}
		case "string", "select":
			s := fmt.Sprint(vals[f.ID])
			if vals[f.ID] == nil {
				s = ""
			}
			ss.strBufs[f.ID] = &s
		case "bool":
			b, _ := vals[f.ID].(bool)
			ss.boolBufs[f.ID] = &b
		case "segmented":
			cur := fmt.Sprint(vals[f.ID])
			idx := 0
			for i, o := range f.Options {
				if o.Value == cur {
					idx = i
					break
				}
			}
			ss.segBufs[f.ID] = &idx
		case "spaces":
			selected := stringSliceValue(vals[f.ID])
			for _, sp := range a.state.Spaces {
				if sp.IsExternal() {
					continue
				}
				on := slices.Contains(selected, sp.ID)
				ss.spaceBufs[sp.ID] = &on
			}
		}
	}
	a.pluginsUI.settings = ss
	a.modelChanged()
	a.pluginsUI.settings.spacesViewDirty = true
	if id == cloudSyncPluginID {
		a.pluginsUI.settings.cloudConnection = cloudConnectionOf(vals)
		a.advanceCloudDiscovery()
		if a.canPullCloudSpaces() && a.cloudSyncConfigured(vals) {
			a.fetchCloudSyncRemoteSpaces(true)
		}
	}
}

func (a *App) savePluginSettings() bool {
	ss := &a.pluginsUI.settings
	p := a.findInstalledPlugin(ss.pluginID)
	if p == nil || p.Manifest == nil || a.pluginsUI.cfg == nil {
		return false
	}
	for _, f := range p.Manifest.Contributes.Settings {
		switch f.Type {
		case "string", "select":
			if ptr := ss.strBufs[f.ID]; ptr != nil {
				ss.values[f.ID] = *ptr
			}
		case "bool":
			if ptr := ss.boolBufs[f.ID]; ptr != nil {
				ss.values[f.ID] = *ptr
			}
		case "segmented":
			if ptr := ss.segBufs[f.ID]; ptr != nil && *ptr >= 0 && *ptr < len(f.Options) {
				ss.values[f.ID] = f.Options[*ptr].Value
			}
		case "spaces":
			var ids []string
			for _, sp := range a.state.Spaces {
				if sp.IsExternal() {
					continue
				}
				if ptr := ss.spaceBufs[sp.ID]; ptr != nil && *ptr {
					ids = append(ids, sp.ID)
				}
			}
			ss.values[f.ID] = ids
		}
	}
	if ss.pluginID == cloudSyncPluginID {
		if connection := cloudConnectionOf(ss.values); connection != ss.cloudConnection {
			ss.cloudConnection = connection
			a.invalidateCloudDiscovery()
		}
	}
	if err := a.pluginsUI.cfg.Save(p.Manifest, ss.values); err != nil {
		ss.err = err.Error()
		return false
	}
	ss.err = ""
	if a.pluginsUI.cachedConfigs == nil {
		a.pluginsUI.cachedConfigs = map[string]map[string]any{}
	}
	a.pluginsUI.cachedConfigs[p.Manifest.ID] = maps.Clone(ss.values)
	ss.spacesViewDirty = true
	ss.spacesViewRevision++
	return true
}

func (a *App) savePluginSecret(fieldID string) bool {
	ss := &a.pluginsUI.settings
	ptr := ss.secretBufs[fieldID]
	if ptr == nil {
		return true
	}
	val := strings.TrimSpace(*ptr)
	if val == "" {
		return true
	}
	sk, err := plugin.SecretKey(ss.pluginID, fieldID)
	if err != nil {
		ss.err = err.Error()
		return false
	}
	if a.qa.secrets == nil {
		ss.err = "secret store unavailable"
		return false
	}
	if err := a.qa.secrets.Set(sk, []byte(val)); err != nil {
		ss.err = err.Error()
		return false
	}
	if ss.pluginID == cloudSyncPluginID {
		a.invalidateCloudDiscovery()
	}
	ss.secretSaved[fieldID] = true
	ss.secretSuffix[fieldID] = lastRunes(val, 4)
	*ptr = ""
	ss.err = ""
	return true
}

func (a *App) savePendingPluginSecrets() bool {
	ss := &a.pluginsUI.settings
	for id, ptr := range ss.secretBufs {
		if ptr != nil && strings.TrimSpace(*ptr) != "" && !a.savePluginSecret(id) {
			return false
		}
	}
	return true
}

func (a *App) persistPluginSettings() bool {
	return a.savePendingPluginSecrets() && a.savePluginSettings()
}

func (a *App) removePluginSecret(fieldID string) {
	ss := &a.pluginsUI.settings
	sk, err := plugin.SecretKey(ss.pluginID, fieldID)
	if err != nil {
		return
	}
	if a.qa.secrets != nil {
		if err := a.qa.secrets.Delete(sk); err != nil {
			ss.err = err.Error()
			return
		}
	}
	if ss.pluginID == cloudSyncPluginID {
		a.invalidateCloudDiscovery()
	}
	delete(ss.secretSaved, fieldID)
	delete(ss.secretSuffix, fieldID)
	if ptr := ss.secretBufs[fieldID]; ptr != nil {
		*ptr = ""
	}
}

func (a *App) pluginInstallConfirmView() {
	st := &a.pluginsUI.install
	if !st.open || st.manifest == nil {
		return
	}
	m := st.manifest
	name := i18n.T(m.Name)
	dismiss := func() {
		if st.manifest == m {
			*st = pluginInstallState{}
		}
	}
	a.spaceModalWithDismiss("plugin-install-confirm", &st.open, dismiss, func(t *ui.Theme) {
		body := ui.Column().Key("plugin-install-body").Style(style.Width(420), style.Gap(14))
		if a.cfg.Phone {
			const inset = 2 * (20 + 20 + 1) // Modal margin, padding and border on both sides.
			size := ui.Current().Size()
			body.Style(
				style.MaxWidth(func() float32 { return max(0, size.Get().Width-inset) }),
				style.MaxHeight(func() float32 { return max(0, size.Get().Height-inset) }),
				style.Overflow(style.Scroll),
			)
		}
		body.Children(func() {
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(36), style.Height(36)).Style(style.NoShrink(true), style.Radius(9), style.Align(style.Center), style.Justify(style.Center), style.Background(t.Accent.Alpha(0.14))).Children(func() {
					ui.Icon(pluginIconSVG(m.Icon)).Style(style.FontSize(18), style.TextColor(t.Accent))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(name).Style(style.FontSize(18), style.FontWeight(600))
					meta := "v" + m.Version
					if st.updatingFrom != "" {
						meta = "v" + st.updatingFrom + " → v" + m.Version
					}
					if m.Author != "" {
						meta += " · " + m.Author
					}
					ui.Text(meta).Style(style.FontSize(12), style.TextColor(t.TextMuted))
				})
			})
			if m.Description != "" {
				ui.Text(i18n.T(m.Description)).Style(style.FontSize(13), style.LineHeight(1.5), style.TextColor(t.TextMuted))
			}
			settingsGroup("plugin-perms", func() {
				permHeader := i18n.T("此插件请求以下权限：")
				if st.updatingFrom != "" {
					permHeader = i18n.T("此更新请求以下权限：")
				}
				ui.Text(permHeader).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(t.TextMuted), style.Padding(10, 12, 4, 12))
				if len(m.Permissions) == 0 {
					ui.Text(i18n.T("此插件不请求额外系统权限。")).Style(style.FontSize(13), style.Padding(4, 12, 10, 12))
					return
				}
				addedPerms := map[plugin.Permission]bool{}
				if st.updatingFrom != "" {
					for _, ap := range plugin.AddedPermissions(st.prevPerms, m.Permissions) {
						addedPerms[ap] = true
					}
				}
				for i, perm := range m.Permissions {
					if i > 0 {
						ui.Box().Style(style.Height(1), style.Margin(0, 12), style.Background(t.Text.Alpha(0.06)))
					}
					ui.Row().Key(string(perm)).Style(style.Padding(8, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Icon(iconCheck).Style(style.FontSize(13), style.TextColor(t.Accent))
						ui.Text(pluginPermissionLabel(perm)).Style(style.FontSize(13), style.Grow(1), style.MinWidth(0))
						if addedPerms[perm] {
							ui.Text(i18n.T("新增")).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(t.Accent))
						}
					})
				}
			})
			if m.Runtime == plugin.RuntimeProcess {
				ui.Text(i18n.T("注意：此插件以本机进程运行，拥有你的系统用户权限。")).Style(style.FontSize(12), style.TextColor(t.Danger))
			}
			if unknown := m.UnknownMenuLocations(); len(unknown) > 0 {
				ui.Text(fmt.Sprintf(i18n.T("注意：将忽略不支持的菜单位置：%s"), strings.Join(unknown, ", "))).Style(style.FontSize(12), style.TextColor(t.TextMuted))
			}
			ui.Text(func() string { a.watchModel(); return st.err }).Style(style.FontSize(12), style.TextColor(t.Danger)).Hidden(func() bool { a.watchModel(); return st.err == "" })
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				a.button("cancel", i18n.T("取消"), sbtnSecondary, false).OnClick(dismiss)
				modelView(a, func() bool { return st.downloading }, func() {
					label := i18n.T("安装并启用")
					if st.updatingFrom != "" {
						label = i18n.T("确认更新")
					}
					if len(st.archive) == 0 && st.listing.Download != "" {
						label = i18n.T("下载并安装")
						if st.updatingFrom != "" {
							label = i18n.T("下载并更新")
						}
						if st.downloading {
							label = i18n.T("正在下载…")
						}
					}
					a.button("confirm", label, sbtnPrimary, st.downloading).OnClick(func() {
						if st.manifest == m {
							a.confirmInstallPlugin()
						}
					})
				})
			})
		})
	})
}

func (a *App) pluginSettingsView() {
	c := ui.Current()
	ss := &a.pluginsUI.settings
	if !ss.open {
		return
	}
	p := a.findInstalledPlugin(ss.pluginID)
	if p == nil || p.Manifest == nil {
		ss.open = false
		return
	}

	size := c.Size()
	m := p.Manifest
	name := i18n.T(m.Name)
	st := a.pluginRunState(m.ID)

	dismiss := func() {
		if a.persistPluginSettings() {
			ss.open = false
		}
	}
	a.spaceModalWithDismiss("plugin-settings-"+m.ID, &ss.open, dismiss, func(t *ui.Theme) {
		ui.Column().Key("plugin-settings-body").Style(
			style.Width(func() float32 { return min(540, max(0, size.Get().Width-t.Space(20))) }),
			style.Height(func() float32 { return min(560, max(0, size.Get().Height-t.Space(20))) }),
			style.Gap(12),
		).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(32), style.Height(32)).Style(style.NoShrink(true), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(t.Accent.Alpha(0.14))).Children(func() {
					ui.Icon(pluginIconSVG(m.Icon)).Style(style.FontSize(16), style.TextColor(t.Accent))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Text(name+i18n.T("设置")).Style(style.FontSize(18), style.FontWeight(600))
					ui.Text("v"+m.Version).Style(style.FontSize(12), style.TextColor(t.TextMuted))
				})
				iconButton("close", iconX, i18n.T("关闭"), i18n.T("关闭"), false).Style(style.Width(28), style.Height(28)).OnClick(dismiss)
			})

			ui.ScrollView().Key("plugin-settings-scroll").Style(style.Grow(1), style.MinHeight(0), style.Padding(2, 4, 2, 0), style.Gap(12)).Children(func() {
				ui.DynamicOn(func() string {
					a.watchModel()
					var visible strings.Builder
					for _, f := range m.Contributes.Settings {
						if whenMatches(f.When, ss.values) {
							visible.WriteString(f.ID)
							visible.WriteByte(0)
						}
					}
					return visible.String()
				}, func(string) {
					type fieldGroup struct {
						name   string
						fields []plugin.SettingField
					}
					var groups []fieldGroup
					groupIndex := map[string]int{}
					for _, f := range m.Contributes.Settings {
						if !whenMatches(f.When, ss.values) {
							continue
						}
						gName := f.Group
						if gName == "" {
							gName = i18n.T("通用")
						}
						idx, ok := groupIndex[gName]
						if !ok {
							idx = len(groups)
							groupIndex[gName] = idx
							groups = append(groups, fieldGroup{name: gName})
						}
						groups[idx].fields = append(groups[idx].fields, f)
					}

					for _, grp := range groups {
						ui.Text(i18n.T(grp.name)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(t.TextMuted), style.Padding(4, 2, 0, 2))
						settingsGroup("grp-"+grp.name, func() {
							for i, f := range grp.fields {
								if i > 0 {
									ui.Box().Style(style.Height(1), style.Margin(0, 12), style.Background(t.Text.Alpha(0.06)))
								}
								a.pluginSettingRow(f)
							}
						})
					}

				})
				modelView(a, func() [4]string {
					return [4]string{st.busyLabel, st.err, pluginStatusLabel(m.ID, st), ss.err}
				}, func() {
					switch {
					case st.busy:
						ui.Text(st.busyLabel).Style(style.FontSize(12), style.TextColor(t.Accent))
					case st.err != "":
						ui.Text(st.err).Style(style.FontSize(12), style.TextColor(t.Danger)).Selectable()
					case st.status != "":
						ui.Text(pluginStatusLabel(m.ID, st)).Style(style.FontSize(12), style.TextColor(t.TextMuted))
					}
					if ss.err != "" {
						ui.Text(ss.err).Style(style.FontSize(12), style.TextColor(t.Danger))
					}
				})
			})

			if m.ID == cloudSyncPluginID {
				type bannerState struct {
					confirm              *bindConfirmState
					pulledID, pulledName string
					showPulled           bool
				}
				modelView(a, func() bannerState {
					return bannerState{ss.bindConfirm, ss.lastPulledSpaceID, ss.lastPulledSpaceName, !st.busy && ss.lastPulledCount > 0}
				}, func() {
					if ss.bindConfirm != nil {
						a.cloudBindConfirmBanner(t, ss.bindConfirm)
					} else if !st.busy && ss.lastPulledCount > 0 {
						a.cloudPulledBanner(t, ss)
					}
				})
			}

			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(func() [2]bool {
					a.watchModel()
					return [2]bool{st.busy, p.Enabled}
				}, func([2]bool) {
					for _, pc := range m.Contributes.Commands {
						if !pc.InSettings {
							continue
						}
						cmd := pc
						label := i18n.T(shortCommandLabel(m.Name, cmd.Title))
						variant := sbtnSecondary
						if cmd.Primary {
							variant = sbtnPrimary
						}
						a.button("cmd-"+cmd.ID, label, variant, st.busy || !p.Enabled).OnClick(func() {
							if a.persistPluginSettings() {
								a.runPluginCommand(p, cmd.ID, nil, false)
							}
						})
					}
				})
				ui.Spacer()
				modelView(a, func() bool { return ss.err != "" }, func() {
					if ss.err != "" {
						a.button("discard", i18n.T("放弃修改并关闭"), sbtnGhost, false).OnClick(func() {
							*ss = pluginSettingsState{}
						})
					}
				})
				a.button("done", i18n.T("完成"), sbtnSecondary, false).OnClick(dismiss)
			})
		})
	}, func(panel ui.Element) {
		panel.Style(
			style.MaxWidth(func() float32 { return max(0, size.Get().Width-40) }),
			style.MaxHeight(func() float32 { return max(0, size.Get().Height-40) }),
		)
	})
}

func pluginStatusLabel(id string, st *pluginRunState) string {
	if id == cloudSyncPluginID && !st.lastSyncAt.IsZero() && st.status != "" {
		return st.status + " · " + st.lastSyncAt.Format("15:04")
	}
	return st.status
}

func (a *App) pluginSettingRow(f plugin.SettingField) {
	ss := &a.pluginsUI.settings
	label := i18n.T(f.Title)
	note := i18n.T(f.Description)

	switch f.Type {
	case "bool":
		ptr := ss.boolBufs[f.ID]
		if ptr == nil {
			b, _ := ss.values[f.ID].(bool)
			ptr = &b
			ss.boolBufs[f.ID] = ptr
		}
		toggleRow("fld-"+f.ID, label, note, ptr, func() { a.savePluginSettings() })

	case "segmented":
		ptr := ss.segBufs[f.ID]
		if ptr == nil {
			idx := 0
			ss.segBufs[f.ID] = &idx
			ptr = &idx
		}
		labels := make([]string, len(f.Options))
		for i, o := range f.Options {
			labels[i] = i18n.T(o.Label)
		}
		ui.Row().Key("fld-"+f.ID).Style(style.Padding(10, 12), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(label)
				if note != "" {
					ui.Text(note).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				}
			})
			choice := ui.NewSignal(*ptr)
			ui.Segmented(choice, labels...).Key("seg-" + f.ID).Label(label).OnChange(func() { *ptr = choice.Peek(); a.savePluginSettings() })
		})

	case "select":
		ptr := ss.strBufs[f.ID]
		if ptr == nil {
			s := ""
			ptr = &s
			ss.strBufs[f.ID] = ptr
		}
		labels := make([]string, len(f.Options))
		for i, o := range f.Options {
			labels[i] = i18n.T(o.Label)
		}
		ui.Row().Key("fld-"+f.ID).Style(style.Padding(10, 12), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(label)
				if note != "" {
					ui.Text(note).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				}
			})
			curLabel := *ptr
			for _, o := range f.Options {
				if o.Value == *ptr {
					curLabel = i18n.T(o.Label)
					break
				}
			}
			choice := ui.NewSignal(curLabel)
			ui.Select(choice, labels).Key("sel-" + f.ID).Label(label).OnChange(func() {
				curLabel = choice.Peek()
				for _, o := range f.Options {
					if i18n.T(o.Label) == curLabel {
						*ptr = o.Value
						a.savePluginSettings()
						break
					}
				}
			})
		})

	case "string":
		ptr := ss.strBufs[f.ID]
		if ptr == nil {
			s := ""
			ptr = &s
			ss.strBufs[f.ID] = ptr
		}
		ui.Column().Key("fld-"+f.ID).Style(style.Padding(10, 12), style.Gap(6)).Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				ui.Text(label)
				if note != "" {
					ui.Text(note).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				}
			})
			ui.Row().Style(style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				a.textInput(ptr).Placeholder(i18n.T(f.Placeholder)).Style(style.Grow(1), style.MinWidth(0)).Label(label).OnChange(func() { a.savePluginSettings() })
				if len(f.Presets) > 0 {
					ui.MenuButton(i18n.T("常用服务"), func(m *ui.Menu) {
						for _, pre := range f.Presets {
							preset := pre
							m.Item(i18n.T(preset.Name)).OnClick(func() {
								a.applyPluginPreset(f.ID, preset)
							})
						}
					}).Key("presets-" + f.ID).
						Label(i18n.T("常用服务"))
				}
			})
		})

	case "secret":
		ptr := ss.secretBufs[f.ID]
		if ptr == nil {
			s := ""
			ptr = &s
			ss.secretBufs[f.ID] = ptr
		}
		ui.Column().Key("fld-"+f.ID).Style(style.Padding(10, 12), style.Gap(6)).Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				ui.Text(label)
				if note != "" {
					ui.Text(note).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				}
			})
			ui.Row().Style(style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(func() bool { a.watchModel(); return ss.secretSaved[f.ID] }, func(saved bool) {
					if saved {
						ui.Text(i18n.T("已保存")+" ••••"+ss.secretSuffix[f.ID]).
							Style(style.TextColor(style.Palette.TextMuted), style.NoWrap(true), style.Grow(1))
						a.button("remove-"+f.ID, i18n.T("移除"), sbtnSecondary, false).Label(i18n.T("移除 ") + label).OnClick(func() {
							a.removePluginSecret(f.ID)
						})
						return
					}
					draft := ui.NewSignal(*ptr)
					in := uimenu.BoundTextInput(draft).OnChange(func() { *ptr = draft.Peek() }).Password(true).Placeholder(i18n.T(f.Placeholder))
					in.Key("sec-"+f.ID).Style(style.Grow(1), style.MinWidth(0)).Label(label)
					in.OnSubmit(func() {
						a.savePluginSecret(f.ID)
					})
					a.button("save-"+f.ID, i18n.T("保存"), sbtnSecondary, false).Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" }).Label(i18n.T("保存 ") + label).
						OnClick(func() {
							a.savePluginSecret(f.ID)
						})
				})
			})
		})

	case "spaces":
		type spacesListState struct {
			remote, local         uint64
			count                 int
			loading, loaded, busy bool
			err                   string
		}
		modelView(a, func() spacesListState {
			return spacesListState{ss.remoteSpacesGen, ss.spacesViewRevision, len(a.state.Spaces), ss.remoteSpacesLoading, ss.remoteSpacesLoaded, a.pluginRunState(ss.pluginID).busy, ss.remoteSpacesErr}
		}, func() { a.pluginSpacesSettingRow(f, label, note) })
	}
}

func (a *App) applyPluginPreset(fieldID string, preset plugin.SettingPreset) {
	ss := &a.pluginsUI.settings
	p := a.findInstalledPlugin(ss.pluginID)
	if p == nil || p.Manifest == nil {
		return
	}
	if len(preset.Values) > 0 {
		for k, v := range preset.Values {
			ss.values[k] = v
			if ptr := ss.strBufs[k]; ptr != nil {
				*ptr = fmt.Sprint(v)
			}
			if ptr := ss.boolBufs[k]; ptr != nil {
				if b, ok := v.(bool); ok {
					*ptr = b
				}
			}
		}
	} else if preset.Value != "" {
		ss.values[fieldID] = preset.Value
		if ptr := ss.strBufs[fieldID]; ptr != nil {
			*ptr = preset.Value
		}
	}
	a.savePluginSettings()
}

func (a *App) pluginMarkdownView() {
	c := ui.Current()
	sh := &a.pluginsUI.sheet
	if !sh.open {
		return
	}

	w, h := c.Size().Peek().Width, c.Size().Peek().Height
	a.spaceModal("plugin-sheet", &sh.open, func(t *ui.Theme) {
		ui.Column().Key("plugin-sheet-body").Style(style.Width(min(600, w-t.Space(20))), style.Height(min(500, h-t.Space(20)))).Style(style.Gap(12)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(i18n.T(sh.title)).Style(style.FontSize(16), style.FontWeight(600), style.Grow(1))
				iconButton("close", iconX, i18n.T("关闭"), i18n.T("关闭"), false).Style(style.Width(28), style.Height(28)).OnClick(func() {
					sh.open = false
				})
			})
			ui.ScrollView().Key("plugin-sheet-scroll").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 4, 0, 0)).Children(func() {
				markdown.View(sh.markdown, &sh.mdOpts)
			})
		})
	})
}

func (a *App) editorPluginMenuItems(hasSelection bool, run func(func())) []editor.PluginMenuItem {
	type entry struct {
		group    string
		order    int
		hasOrder bool
		item     editor.PluginMenuItem
	}
	var entries []entry
	for _, p := range a.installed {
		if p == nil || !p.Enabled || p.Manifest == nil || len(p.Manifest.Contributes.Menus) == 0 {
			continue
		}
		cmds := make(map[string]plugin.Command, len(p.Manifest.Contributes.Commands))
		for _, c := range p.Manifest.Contributes.Commands {
			cmds[c.ID] = c
		}
		for _, menu := range p.Manifest.Contributes.Menus {
			where := strings.TrimSpace(menu.Where)
			cmd, ok := cmds[menu.Command]
			if !ok || !plugin.KnownMenuWhere(where) {
				continue
			}
			needsSelection := where == plugin.MenuWhereEditorSelection || cmd.When == "selection"
			if needsSelection && !hasSelection {
				continue
			}
			label := i18n.T(cmd.Title)
			if strings.TrimSpace(label) == "" {
				label = cmd.ID
			}
			group, order, hasOrder := plugin.ParseMenuGroup(menu.Group)
			entries = append(entries, entry{
				group:    group,
				order:    order,
				hasOrder: hasOrder,
				item: editor.PluginMenuItem{
					Label: label,
					Group: group,
					Run: func() {
						run(func() {
							// An open menu may outlive the selection or plugin version.
							current := a.enabledPluginVersion(p.Manifest)
							if current == nil || !pluginRichDoc(a.doc) || a.doc.ed.Composing() ||
								(needsSelection && a.doc.ed.Anchor == a.doc.ed.Caret) {
								return
							}
							a.runPluginCommand(current, cmd.ID, nil, false)
						})
					},
				},
			})
		}
	}
	if len(entries) == 0 {
		return nil
	}
	slices.SortStableFunc(entries, func(x, y entry) int {
		if x.group != y.group {
			if x.group == "" {
				return 1
			}
			if y.group == "" {
				return -1
			}
			return strings.Compare(x.group, y.group)
		}
		if x.hasOrder != y.hasOrder {
			if x.hasOrder {
				return -1
			}
			return 1
		}
		if x.hasOrder {
			return cmp.Compare(x.order, y.order)
		}
		return 0
	})
	out := make([]editor.PluginMenuItem, len(entries))
	for i, e := range entries {
		out[i] = e.item
	}
	return out
}

func (a *App) runPluginCommand(p *plugin.Installed, cmdID string, args map[string]any, quiet bool) {
	if p == nil || p.Manifest == nil {
		return
	}
	if p.Manifest.ID == cloudSyncPluginID && cmdID == "list-remote-spaces" {
		a.fetchCloudSyncRemoteSpaces(quiet)
		return
	}
	if p.Manifest.ID == imageHostPluginID && cmdID == "upload-doc-images" {
		a.uploadCurrentDocumentImages(p)
		return
	}
	onlySpaceIDs := stringSliceValue(args["spaceIds"])
	isCloudSync := p.Manifest.ID == cloudSyncPluginID && cmdID == "sync-now"
	isPull := isCloudSync && args["trigger"] == "pull" && len(onlySpaceIDs) != 0
	st := a.pluginRunState(p.Manifest.ID)
	if st.busy {
		if isCloudSync && len(onlySpaceIDs) == 0 {
			trig, _ := args["trigger"].(string)
			if !st.pendingSync {
				st.pendingSync = true
				st.pendingSyncTrigger = trig
				st.pendingSyncQuiet = quiet
			} else {
				st.pendingSyncQuiet = st.pendingSyncQuiet && quiet
				if trig == "post-merge" || (!quiet && st.pendingSyncTrigger != "post-merge") {
					st.pendingSyncTrigger = trig
				}
			}
		}
		return
	}
	inst, err := a.ensurePluginInstance(p)
	if err != nil {
		st.err = err.Error()
		if isPull {
			a.pluginsUI.settings.pullingFolders = nil
			a.finalizePendingPulls(onlySpaceIDs, nil, true)
		}
		if !quiet {
			a.notify("%v", err)
		}
		return
	}
	if !quiet && cmdID == "sync-now" && a.autosaveEnabled() {
		// Save cleanable edits before a manual sync so local changes go up immediately.
		for _, d := range a.residentDocuments() {
			if d.loadErr == nil && d.dirty() && !d.conflict && !d.missing && (d.ed == nil || !d.ed.Composing()) && !d.sourceModeComposing() {
				a.withDocument(d, func() { _ = d.save() })
			}
		}
	}

	req := plugin.Request{
		Command: cmdID,
		Args:    args,
	}
	if active := a.state.ActiveSpace(); active != nil && !active.IsExternal() {
		req.ActiveSpace = active.ID
	}
	editTarget := a.capturePluginEditTarget()
	canWriteDoc := slices.Contains(p.Manifest.Permissions, plugin.PermDocumentWrite)

	if a.doc != nil && a.doc.loadErr == nil && slices.Contains(p.Manifest.Permissions, plugin.PermDocumentRead) {
		docText := a.doc.text()
		var sel plugin.Range
		var selText string
		if editTarget.doc != nil {
			s, e := a.doc.ed.Positions()
			if s > e {
				s, e = e, s
			}
			sel = plugin.Range{Start: s, End: e}
			if s < e {
				selText = a.doc.ed.Engine.TextRange(s, e)
			}
		}
		req.Document = &plugin.DocumentContext{
			Path:          a.doc.rel,
			Text:          docText,
			Selection:     sel,
			SelectionText: selText,
		}
	}

	var snapshots []plugin.SpaceSnapshot
	for _, sp := range a.state.Spaces {
		if sp.IsExternal() || sp.Root == "" {
			continue
		}
		var themeInfo *plugin.SpaceThemeInfo
		if sp.Theme != nil {
			themeInfo = &plugin.SpaceThemeInfo{
				Colors:       slices.Clone(sp.Theme.Colors),
				Intensity:    sp.Theme.Intensity,
				Noise:        sp.Theme.Noise,
				Appearance:   sp.Theme.Appearance,
				TimeGradient: sp.Theme.TimeGradient,
			}
		}
		snapshots = append(snapshots, plugin.SpaceSnapshot{
			ID:              sp.ID,
			Name:            sp.Name,
			Root:            sp.Root,
			Icon:            sp.Icon,
			Symbol:          sp.Symbol,
			Color:           sp.Color,
			Theme:           themeInfo,
			AttachmentsDir:  sp.AttachmentsDir,
			PerDocAssets:    sp.PerDocAssets,
			DocSubdirAssets: sp.DocSubdirAssets,
			AssetsDirName:   sp.AssetsDirName,
		})
	}
	dirty := map[plugin.SpaceFileKey]bool{}
	for _, d := range a.residentDocuments() {
		if d.space == nil || d.space.IsExternal() {
			continue
		}
		if d.hasLiveEdits() {
			dirty[plugin.SpaceFileKey{SpaceID: d.space.ID, Path: d.rel}] = true
		}
	}

	bin := a.bin
	trashItem := a.trashItem
	trashFn := func(spaceID, spaceName, root, rel string) error {
		kept, addErr := bin.Add(spaceID, spaceName, root, rel, time.Now())
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := trashItem(full); err != nil {
			if addErr == nil {
				_ = bin.Forget(kept)
			}
			return err
		}
		return nil
	}
	spaceSvc := plugin.NewFolderSpaces(snapshots, dirty, trashFn)

	st.busy = true
	st.busyCmd = cmdID
	st.busyLabel = i18n.T("正在执行…")
	if p.Manifest.ID == cloudSyncPluginID {
		switch cmdID {
		case "test-connection":
			st.busyLabel = i18n.T("正在测试连接…")
		case "sync-now":
			if trig, _ := args["trigger"].(string); trig == "pull" && st.status != "" {
				st.busyLabel = st.status
			} else {
				st.busyLabel = i18n.T("正在同步云端空间…")
			}
		}
	}
	st.err = ""

	discoveryGen := a.pluginsUI.settings.remoteSpacesGen
	finish := func(resp *plugin.Response, err error) {
		st.busy = false
		st.busyCmd = ""
		st.busyLabel = ""
		defer a.runQueuedPluginSync(p.Manifest.ID, st)
		showDiscovery := p.Manifest.ID == cloudSyncPluginID && cmdID == "test-connection" && a.cloudDiscoveryCurrent(discoveryGen)
		if err != nil {
			st.err = err.Error()
			if isPull {
				a.pluginsUI.settings.pullingFolders = nil
				a.finalizePendingPulls(onlySpaceIDs, nil, len(onlySpaceIDs) == 1)
			}
			if !quiet {
				a.notify("插件「%s」执行失败。%v", i18n.T(p.Manifest.Name), err)
			}
			return
		}
		if resp != nil {
			editNotice := ""
			if len(resp.Edits) > 0 && canWriteDoc {
				// The user can disable or remove a plugin while its result is
				// waiting on the window thread.
				current := a.enabledPluginVersion(p.Manifest)
				if current == nil || a.pluginsUI.instances[p.Manifest.ID] == nil || !slices.Contains(current.Manifest.Permissions, plugin.PermDocumentWrite) {
					editNotice = "插件已停用或变更，未应用修改。"
				} else {
					editNotice = a.applyPluginEdits(editTarget, resp.Edits)
				}
			}
			if showDiscovery && resp.Data != nil {
				a.applyCloudDiscoveryResult(resp.Data)
			}
			if resp.Status != "" {
				st.status = resp.Status
				if strings.HasPrefix(resp.Status, "连接失败") || strings.HasPrefix(resp.Status, "同步失败") {
					st.err = resp.Status
				}
			}
			if editNotice != "" {
				if !quiet {
					a.notify("%s", i18n.T(editNotice))
				}
			} else if resp.Toast != "" && (!quiet || strings.Contains(resp.Toast, "失败") || strings.Contains(resp.Toast, "冲突") ||
				strings.Contains(resp.Toast, "上传") || strings.Contains(resp.Toast, "下载") || strings.Contains(resp.Toast, "删除")) {
				a.notify("%s", resp.Toast)
			}
			if resp.Markdown != "" {
				a.pluginsUI.sheet = pluginSheetState{
					open:     true,
					title:    i18n.T(p.Manifest.Name),
					markdown: resp.Markdown,
				}
			}
		}
		if isCloudSync {
			if st.err == "" {
				st.lastSyncAt = time.Now()
			}
			if isPull {
				a.pluginsUI.settings.pullingFolders = nil
				// Older plugins report one status for the whole batch. On partial
				// failure, preserve empty spaces whose individual result is unknown.
				var synced []string
				known := false
				if resp != nil {
					synced = stringSliceValue(resp.Data["syncedSpaceIds"])
					known = synced != nil
				}
				if !known && st.err == "" {
					synced, known = onlySpaceIDs, true
				}
				a.finalizePendingPulls(onlySpaceIDs, synced, known || len(onlySpaceIDs) == 1)
			}
		}
		if showDiscovery && st.err == "" &&
			(resp == nil || resp.Data == nil || resp.Data["remoteSpaces"] == nil) &&
			pluginHasCommand(p.Manifest, "list-remote-spaces") {
			a.fetchCloudSyncRemoteSpaces(true)
		}
		touched := spaceSvc.Touched()
		if len(touched) > 0 || p.Manifest.ID == cloudSyncPluginID {
			a.invalidateConflictsCache()
		}
		if len(touched) > 0 {
			touchedSpaces := map[string]bool{}
			touchedPaths := map[plugin.SpaceFileKey]bool{}
			for _, k := range touched {
				touchedSpaces[k.SpaceID] = true
				touchedPaths[k] = true
				delete(a.pageTrees, k.SpaceID)
			}
			if active := a.state.ActiveSpace(); active != nil && touchedSpaces[active.ID] {
				a.refreshTree()
			}
			a.refreshSearch()
			for _, d := range a.residentDocuments() {
				if touchedPaths[plugin.SpaceFileKey{SpaceID: d.space.ID, Path: d.rel}] {
					a.withDocument(d, a.checkDisk)
				}
			}
		}
		if a.gitChanges.open {
			a.refreshGitChanges()
		}
		if cmdID == "sync-now" && !quiet {
			if conflicts := a.loadPersistedConflicts(); len(conflicts) > 0 && !a.mergeUI.open {
				a.pluginsUI.settings.open = false
				a.gitChanges.open = false
				a.openMergeForConflict(conflicts[0])
			}
		}

	}

	timeout := 2 * time.Minute
	if p.Manifest.ID == cloudSyncPluginID && cmdID == "sync-now" {
		timeout = 10 * time.Minute
	}
	parentCtx := a.pluginsUI.runCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	baseCtx := plugin.WithSpaceService(parentCtx, spaceSvc)
	post := a.asyncPost()
	if a.pluginsUI.sync || post == nil {
		ctx, cancel := context.WithTimeout(baseCtx, timeout)
		resp, err := inst.Invoke(ctx, req)
		cancel()
		finish(resp, err)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(baseCtx, timeout)
		defer cancel()
		resp, err := inst.Invoke(ctx, req)
		post(func() { finish(resp, err) })
	}()
}

func pluginRichDoc(d *document) bool {
	return d != nil && d.loadErr == nil && !d.source &&
		!d.isWhiteboard() && !d.isDatabase() && !d.isPDF() && !d.isBook() && !d.isMDZ() &&
		d.ed != nil
}

// withDocument restores the main pane as soon as a menu callback returns.
// Asynchronous edits must still belong to the editor that started the command.
type pluginEditTarget struct {
	doc      *document
	model    *model.Document
	revision uint64
	window   *docWindow
	peek     bool
}

func (a *App) capturePluginEditTarget() pluginEditTarget {
	d := a.doc
	if !pluginRichDoc(d) || d.ed.Composing() {
		return pluginEditTarget{}
	}
	t := pluginEditTarget{doc: d, model: d.ed.Doc, revision: d.ed.Revision()}
	if a.dbPeek.open && a.dbPeek.doc == d {
		t.peek = true
	} else {
		for _, w := range a.windows {
			if w.doc == d {
				t.window = w
				break
			}
		}
	}
	return t
}

func (t pluginEditTarget) active(a *App) bool {
	switch {
	case t.peek:
		return a.dbPeek.open && a.dbPeek.doc == t.doc
	case t.window != nil:
		return t.window.doc == t.doc && slices.Contains(a.windows, t.window)
	default:
		return a.doc == t.doc
	}
}

// applyPluginEdits applies literal edits returned by a plugin command to the
// rich-text document that was active when the command started. It returns an
// untranslated user-facing reason when edits had to be skipped, or "" on
// success (including valid no-op edits).
func (a *App) applyPluginEdits(origin pluginEditTarget, edits []plugin.Edit) string {
	if len(edits) == 0 {
		return ""
	}
	target := origin.doc
	if target == nil {
		if a.doc != nil && a.doc.loadErr == nil && a.doc.ed != nil && a.doc.ed.Composing() {
			return "文档内容已变更，未应用插件修改。"
		}
		return "当前视图不支持应用插件修改。"
	}
	if !origin.active(a) {
		return "文档已切换，未应用插件修改。"
	}
	if !pluginRichDoc(target) {
		return "当前视图不支持应用插件修改。"
	}
	if target.ed.ReadOnly {
		return "当前文档处于只读模式，未应用插件修改。"
	}
	if target.ed.Composing() || target.ed.Doc != origin.model || target.ed.Revision() != origin.revision {
		return "文档内容已变更，未应用插件修改。"
	}
	literalEdits := make([]editor.LiteralEdit, len(edits))
	for i, e := range edits {
		literalEdits[i] = editor.LiteralEdit{
			Start: e.Range.Start,
			End:   e.Range.End,
			Text:  e.Text,
		}
	}
	changed, err := target.ed.ApplyLiteralEdits(literalEdits)
	if err != nil {
		if errors.Is(err, editor.ErrReadOnly) {
			return "当前文档处于只读模式，未应用插件修改。"
		}
		return "插件返回的编辑范围无效，未应用修改。"
	}
	if changed {
		a.modelChanged()
	}
	return ""
}

func (a *App) runQueuedPluginSync(id string, st *pluginRunState) {
	if !st.pendingSync {
		return
	}
	trig, quiet := st.pendingSyncTrigger, st.pendingSyncQuiet
	st.pendingSync = false
	st.pendingSyncTrigger = ""
	st.pendingSyncQuiet = false
	if cur := a.findInstalledPlugin(id); cur != nil && cur.Enabled {
		a.runPluginCommand(cur, "sync-now", map[string]any{"trigger": trig}, quiet)
	}
}

// onDocumentSaved arms the debounced post-save cloud sync when enabled for spaceID.
func (a *App) onDocumentSaved(spaceID string) {
	if spaceID == "" || spaceID == space.ExternalID {
		return
	}
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil || !p.Enabled {
		return
	}
	cfg := a.pluginConfig(p)
	if cfg == nil {
		return
	}
	if on, _ := cfg["syncOnSave"].(bool); !on {
		return
	}
	if !slices.Contains(stringSliceValue(cfg["spaces"]), spaceID) {
		return
	}
	a.pluginsUI.saveSyncArm = true
}

// pluginSyncTick drives periodic and post-save cloud sync via c.Now() / c.After().
func (a *App) pluginSyncTick() {
	c := ui.Current()
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil || !p.Enabled {
		a.pluginsUI.saveSyncArm = false
		a.pluginsUI.saveSyncDue = time.Time{}
		return
	}
	st := a.pluginRunState(p.Manifest.ID)
	cfg := a.pluginConfig(p)
	if cfg == nil {
		return
	}
	spaces := stringSliceValue(cfg["spaces"])
	if len(spaces) == 0 {
		a.pluginsUI.saveSyncArm = false
		a.pluginsUI.saveSyncDue = time.Time{}
		return
	}
	if a.pluginsUI.saveSyncArm {
		a.pluginsUI.saveSyncArm = false
		a.pluginsUI.saveSyncDue = c.Now().Add(15 * time.Second)
	}
	if st.busy {
		return
	}

	syncOnSave, _ := cfg["syncOnSave"].(bool)
	if !syncOnSave {
		a.pluginsUI.saveSyncDue = time.Time{}
	} else if !a.pluginsUI.saveSyncDue.IsZero() {
		if wait := a.pluginsUI.saveSyncDue.Sub(c.Now()); wait > 0 {
			a.wakeModelAfter(wait)
		} else {
			a.pluginsUI.saveSyncDue = time.Time{}
			a.pluginsUI.lastAutoSync = c.Now()
			a.runPluginCommand(p, "sync-now", map[string]any{"trigger": "save"}, true)
			return
		}
	}

	autoSync, _ := cfg["autoSync"].(bool)
	if !autoSync {
		return
	}
	mins := 15
	if raw, ok := cfg["intervalMinutes"]; ok {
		if n, err := strconv.Atoi(fmt.Sprint(raw)); err == nil && n > 0 {
			mins = n
		}
	}
	interval := time.Duration(mins) * time.Minute
	if a.pluginsUI.lastAutoSync.IsZero() {
		a.pluginsUI.lastAutoSync = c.Now()
		a.wakeModelAfter(interval)
		return
	}
	if wait := interval - c.Now().Sub(a.pluginsUI.lastAutoSync); wait > 0 {
		a.wakeModelAfter(wait)
		return
	}
	a.pluginsUI.lastAutoSync = c.Now()
	a.pluginsUI.saveSyncDue = time.Time{}
	a.runPluginCommand(p, "sync-now", map[string]any{"trigger": "auto"}, true)
}

func whenMatches(cond *plugin.SettingCondition, vals map[string]any) bool {
	if cond == nil {
		return true
	}
	cur := vals[cond.Field]
	if eqBool, ok := cond.Equals.(bool); ok {
		curBool, ok2 := cur.(bool)
		return ok2 && curBool == eqBool
	}
	return fmt.Sprint(cur) == fmt.Sprint(cond.Equals)
}

func stringSliceValue(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func pluginHasCommand(m *plugin.Manifest, cmdID string) bool {
	if m == nil {
		return false
	}
	for _, c := range m.Contributes.Commands {
		if c.ID == cmdID {
			return true
		}
	}
	return false
}

func (a *App) cloudSyncConfigured(vals map[string]any) bool {
	if vals == nil {
		return false
	}
	provider := strings.TrimSpace(fmt.Sprint(vals["provider"]))
	if provider == "" || vals["provider"] == nil {
		provider = "s3"
	}
	switch provider {
	case "s3":
		ep, _ := vals["s3Endpoint"].(string)
		bk, _ := vals["s3Bucket"].(string)
		ak, _ := vals["s3AccessKey"].(string)
		if strings.TrimSpace(ep) == "" || strings.TrimSpace(bk) == "" || strings.TrimSpace(ak) == "" {
			return false
		}
		if a.qa.secrets == nil {
			return false
		}
		sk, err := plugin.SecretKey(cloudSyncPluginID, "s3SecretKey")
		if err != nil {
			return false
		}
		raw, err := a.qa.secrets.Get(sk)
		return err == nil && len(raw) > 0
	case "webdav":
		u, _ := vals["webdavURL"].(string)
		return strings.TrimSpace(u) != ""
	}
	return false
}

// Only changes to the active remote connection invalidate a discovered list.
type cloudConnectionSettings struct {
	provider, endpoint, user, root, bucket, region string
	pathStyle, insecure                            bool
}

func cloudConnectionOf(vals map[string]any) cloudConnectionSettings {
	text := func(key string) string { v, _ := vals[key].(string); return v }
	conn := cloudConnectionSettings{provider: text("provider")}
	conn.insecure, _ = vals["allowInsecureHTTP"].(bool)
	if conn.provider == "webdav" {
		conn.endpoint, conn.user, conn.root = text("webdavURL"), text("webdavUsername"), text("webdavRoot")
	} else {
		conn.endpoint, conn.user, conn.root = text("s3Endpoint"), text("s3AccessKey"), text("s3Prefix")
		conn.bucket, conn.region = text("s3Bucket"), text("s3Region")
		conn.pathStyle, _ = vals["s3PathStyle"].(bool)
	}
	return conn
}

// Request IDs remain unique when the settings dialog is closed and reopened.
func (a *App) advanceCloudDiscovery() {
	a.pluginsUI.cloudDiscoverySequence++
	a.pluginsUI.settings.remoteSpacesGen = a.pluginsUI.cloudDiscoverySequence
}

func (a *App) cloudDiscoveryCurrent(gen uint64) bool {
	ss := &a.pluginsUI.settings
	return ss.open && ss.pluginID == cloudSyncPluginID && ss.remoteSpacesGen == gen
}

func (a *App) invalidateCloudDiscovery() {
	ss := &a.pluginsUI.settings
	a.advanceCloudDiscovery()
	ss.remoteSpaces = nil
	ss.skippedRemoteFolders = 0
	ss.exactRemoteFolders = false
	ss.remoteSpacesLoaded = false
	ss.remoteSpacesLoading = false
	ss.remoteSpacesErr = ""
	ss.bindConfirm = nil
	ss.lastPulledSpaceID = ""
	ss.lastPulledSpaceName = ""
	ss.lastPulledCount = 0
	a.modelChanged()
}

func (a *App) setCloudSyncRemoteSpaces(items []remoteSpaceItem) {
	ss := &a.pluginsUI.settings
	a.modelChanged()
	ss.remoteSpaces = make([]remoteSpaceItem, 0, len(items))
	for _, item := range items {
		if ss.canBindFolderName(item.Folder) {
			ss.remoteSpaces = append(ss.remoteSpaces, item)
		}
	}
	ss.skippedRemoteFolders = len(items) - len(ss.remoteSpaces)
	ss.remoteSpacesLoaded = true
	ss.remoteSpacesLoading = false
	ss.remoteSpacesErr = ""
	a.advanceCloudDiscovery()
	ss.spacesViewDirty = true
	ss.spacesViewRevision++
}

func (a *App) fetchCloudSyncRemoteSpaces(quiet bool) {
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil || !p.Enabled || !pluginHasCommand(p.Manifest, "list-remote-spaces") {
		return
	}
	ss := &a.pluginsUI.settings
	if ss.remoteSpacesLoading {
		return
	}
	inst, err := a.ensurePluginInstance(p)
	if err != nil {
		ss.remoteSpacesErr = err.Error()
		if !quiet {
			a.notify("获取云端空间失败。%v", err)
		}
		return
	}
	ss.remoteSpacesLoading = true
	ss.remoteSpacesErr = ""
	a.advanceCloudDiscovery()
	gen := ss.remoteSpacesGen

	finish := func(resp *plugin.Response, err error) {
		cur := &a.pluginsUI.settings
		if !a.cloudDiscoveryCurrent(gen) {
			return
		}
		cur.remoteSpacesLoading = false
		if err != nil {
			cur.remoteSpacesErr = err.Error()
			if !quiet {
				a.notify("获取云端空间失败。%v", err)
			}
			return
		}
		cur.remoteSpacesErr = ""
		if resp != nil && resp.Data != nil {
			a.applyCloudDiscoveryResult(resp.Data)
		}
	}

	parentCtx := a.pluginsUI.runCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	req := plugin.Request{Command: "list-remote-spaces"}
	post := a.asyncPost()
	if a.pluginsUI.sync || post == nil {
		ctx, cancel := context.WithTimeout(parentCtx, 45*time.Second)
		resp, err := inst.Invoke(ctx, req)
		cancel()
		finish(resp, err)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(parentCtx, 45*time.Second)
		defer cancel()
		resp, err := inst.Invoke(ctx, req)
		post(func() { finish(resp, err) })
	}()
}

func (a *App) applyCloudDiscoveryResult(data map[string]any) {
	if items, ok := parseRemoteSpaceItems(data["remoteSpaces"]); ok {
		a.pluginsUI.settings.exactRemoteFolders, _ = data["exactRemoteFolderNames"].(bool)
		a.setCloudSyncRemoteSpaces(items)
	}
}

func parseRemoteSpaceItems(raw any) ([]remoteSpaceItem, bool) {
	if raw == nil {
		return nil, false
	}
	if items, ok := raw.([]remoteSpaceItem); ok {
		return slices.Clone(items), true
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, false
	}
	var out []remoteSpaceItem
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, false
	}
	return out, true
}

func sanitizeCloudFolderName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.Trim(name, ". ")
	if name == "" {
		return "Space"
	}
	return name
}

func (ss *pluginSettingsState) canBindFolderName(folder string) bool {
	if folder == "" || folder == "node_modules" || strings.HasPrefix(folder, ".") ||
		strings.ContainsAny(folder, `/\`) || strings.IndexFunc(folder, unicode.IsControl) >= 0 {
		return false
	}
	// Earlier plugins rewrite explicit bindings using their local naming rules.
	return ss.exactRemoteFolders || sanitizeCloudFolderName(folder) == folder
}

type pluginSpaceBinding struct {
	RemoteFolder string `json:"remoteFolder"`
	RemoteID     string `json:"remoteId,omitempty"`
}

func pluginSpaceBindingsMap(vals map[string]any) map[string]pluginSpaceBinding {
	out := map[string]pluginSpaceBinding{}
	if vals == nil {
		return out
	}
	raw, ok := vals["spaceBindings"]
	if !ok || raw == nil {
		return out
	}
	switch m := raw.(type) {
	case map[string]pluginSpaceBinding:
		for k, v := range m {
			if v.RemoteFolder != "" {
				out[k] = v
			}
		}
	case map[string]any:
		for k, val := range m {
			switch item := val.(type) {
			case string:
				if item != "" {
					out[k] = pluginSpaceBinding{RemoteFolder: item}
				}
			case map[string]any:
				rf, _ := item["remoteFolder"].(string)
				rid, _ := item["remoteId"].(string)
				if rf != "" {
					out[k] = pluginSpaceBinding{
						RemoteFolder: rf,
						RemoteID:     strings.TrimSpace(rid),
					}
				}
			}
		}
	}
	return out
}

func setPluginSpaceBinding(vals map[string]any, spaceID, remoteFolder, remoteID string) {
	if vals == nil || spaceID == "" {
		return
	}
	cur := pluginSpaceBindingsMap(vals)
	if remoteFolder == "" {
		delete(cur, spaceID)
	} else {
		cur[spaceID] = pluginSpaceBinding{
			RemoteFolder: remoteFolder,
			RemoteID:     strings.TrimSpace(remoteID),
		}
	}
	if len(cur) == 0 {
		delete(vals, "spaceBindings")
		return
	}
	encoded := make(map[string]any, len(cur))
	for k, v := range cur {
		entry := map[string]any{"remoteFolder": v.RemoteFolder}
		if v.RemoteID != "" {
			entry["remoteId"] = v.RemoteID
		}
		encoded[k] = entry
	}
	vals["spaceBindings"] = encoded
}

func (a *App) forgetCloudSyncSpace(spaceID string) (bool, error) {
	if spaceID == "" || a.pluginsUI.cfg == nil {
		return false, nil
	}
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil || p.Manifest == nil {
		return false, nil
	}
	vals, err := a.pluginsUI.cfg.Load(p.Manifest)
	if err != nil {
		a.notify("清除云同步关联失败。%v", err)
		return false, err
	}
	changed := false
	ids := stringSliceValue(vals["spaces"])
	if slices.Contains(ids, spaceID) {
		vals["spaces"] = slices.DeleteFunc(ids, func(id string) bool { return id == spaceID })
		changed = true
	}
	bindings := pluginSpaceBindingsMap(vals)
	if _, ok := bindings[spaceID]; ok {
		setPluginSpaceBinding(vals, spaceID, "", "")
		changed = true
	}
	if !changed {
		return false, nil
	}
	if err := a.pluginsUI.cfg.Save(p.Manifest, vals); err != nil {
		a.notify("清除云同步关联失败。%v", err)
		return false, err
	}
	if a.pluginsUI.cachedConfigs != nil {
		a.pluginsUI.cachedConfigs[p.Manifest.ID] = maps.Clone(vals)
	}
	if a.pluginsUI.settings.open && a.pluginsUI.settings.pluginID == cloudSyncPluginID {
		delete(a.pluginsUI.settings.spaceBufs, spaceID)
		a.pluginsUI.settings.values["spaces"] = vals["spaces"]
		if v, ok := vals["spaceBindings"]; ok {
			a.pluginsUI.settings.values["spaceBindings"] = v
		} else {
			delete(a.pluginsUI.settings.values, "spaceBindings")
		}
		a.pluginsUI.settings.spacesViewDirty = true
	}
	return true, nil
}

func (a *App) ensureSpacesViewCache() {
	ss := &a.pluginsUI.settings
	if !ss.spacesViewDirty &&
		ss.cachedRemoteGen == ss.remoteSpacesGen &&
		ss.cachedRemoteLen == len(ss.remoteSpaces) &&
		ss.cachedLocalCount == len(a.state.Spaces) {
		return
	}
	ss.spacesViewDirty = false
	ss.cachedRemoteGen = ss.remoteSpacesGen
	ss.cachedRemoteLen = len(ss.remoteSpaces)
	ss.cachedLocalCount = len(a.state.Spaces)

	ss.cachedBindings = pluginSpaceBindingsMap(ss.values)
	remoteFolders := make(map[string]bool, len(ss.remoteSpaces))
	remoteByFolder := make(map[string]remoteSpaceItem, len(ss.remoteSpaces))
	for _, rs := range ss.remoteSpaces {
		remoteFolders[rs.Folder] = true
		remoteByFolder[rs.Folder] = rs
	}
	ss.cachedRemoteFolders = remoteFolders
	ss.cachedRemoteByFolder = remoteByFolder

	// The plugin reserves explicit folders first, then disambiguates selected
	// spaces with the same generated folder using their ID prefix.
	selected := stringSliceValue(ss.values["spaces"])
	used := map[string]bool{}
	owners := map[string]string{}
	folders := map[string]string{}
	counts := map[string]int{}
	var unbound []*space.Space
	for _, sp := range a.state.Spaces {
		if sp.IsExternal() {
			continue
		}
		on := slices.Contains(selected, sp.ID)
		if ptr := ss.spaceBufs[sp.ID]; ptr != nil {
			on = *ptr
		}
		if folder := ss.cachedBindings[sp.ID].RemoteFolder; folder != "" {
			owners[folder] = sp.ID
			if on {
				used[folder] = true
			}
		} else if on {
			name := sanitizeCloudFolderName(sp.Name)
			folders[sp.ID] = name
			counts[name]++
			unbound = append(unbound, sp)
		}
	}
	for _, sp := range unbound {
		folder := folders[sp.ID]
		if counts[folder] > 1 || used[folder] {
			folder += "-" + sp.ID[:min(6, len(sp.ID))]
		}
		folders[sp.ID] = folder
		owners[folder] = sp.ID
		used[folder] = true
	}
	ss.cachedLocalFolders = folders
	ss.cachedFolderOwners = owners
	var unpulled []remoteSpaceItem
	for _, rs := range ss.remoteSpaces {
		if owners[rs.Folder] == "" {
			unpulled = append(unpulled, rs)
		}
	}
	ss.cachedUnpulled = unpulled
}

func validHexColor(s string) (style.Color, bool) {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[0] != '#' {
		return style.Color{}, false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return style.Color{}, false
		}
	}
	return style.Hex(s), true
}

func (a *App) pluginSpacesSettingRow(f plugin.SettingField, label, note string) {
	t := ui.Current().Theme()
	ss := &a.pluginsUI.settings
	isCloudSync := ss.pluginID == cloudSyncPluginID
	if isCloudSync {
		a.ensureSpacesViewCache()
	}
	bindings := ss.cachedBindings
	st := a.pluginRunState(ss.pluginID)

	ui.Column().Key("fld-"+f.ID).Style(style.Padding(10, 12), style.Gap(8)).Children(func() {
		ui.Column().Style(style.Gap(2)).Children(func() {
			ui.Text(label)
			if note != "" {
				ui.Text(note).Style(style.FontSize(12), style.TextColor(t.TextMuted))
			}
		})

		var localSpaces []*space.Space
		for _, sp := range a.state.Spaces {
			if sp.IsExternal() {
				continue
			}
			localSpaces = append(localSpaces, sp)
			ptr := ss.spaceBufs[sp.ID]
			if ptr == nil {
				selected := stringSliceValue(ss.values[f.ID])
				on := slices.Contains(selected, sp.ID)
				ptr = &on
				ss.spaceBufs[sp.ID] = ptr
			}
			bound := bindings[sp.ID]

			sub := shortPath(sp.Root)
			if isCloudSync {
				if bound.RemoteFolder != "" {
					if *ptr {
						sub = sub + " · " + fmt.Sprintf(i18n.T("云端目录：%s · 已启用"), bound.RemoteFolder)
					} else {
						sub = sub + " · " + fmt.Sprintf(i18n.T("云端目录：%s · 已暂停"), bound.RemoteFolder)
					}
				} else {
					candidate := ss.cachedLocalFolders[sp.ID]
					if candidate == "" {
						candidate = sanitizeCloudFolderName(sp.Name)
					}
					if ss.cachedRemoteFolders[candidate] {
						sub += " · " + fmt.Sprintf(i18n.T("匹配远端：%s"), candidate)
					}
				}
			}

			ui.Row().Key("sp-"+sp.ID).Style(style.Padding(4, 0), style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(24), style.Height(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(t.Text.Alpha(0.06))).Children(func() {
					spaceGlyph(sp.Icon, sp.Symbol, sp.Name, 13, t.Text)
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Gap(1)).Children(func() {
					ui.Text(sp.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
					ui.Text(sub).Style(style.FontSize(11), style.TextColor(t.TextMuted), style.SingleLine(true))
				})
				if isCloudSync && len(ss.remoteSpaces) > 0 {
					spCopy := sp
					curFolder := bound.RemoteFolder
					a.iconMenuButton("bind-"+sp.ID, iconLink, i18n.T("关联远端空间"), i18n.T("关联远端空间目录"), st.busy, func(m *editor.PopupMenu) {
						menuChoiceItem(m, i18n.T("按空间名自动映射"), curFolder == "").OnClick(func() {
							if st.busy || curFolder == "" {
								return
							}
							setPluginSpaceBinding(ss.values, spCopy.ID, "", "")
							a.savePluginSettings()
						})
						if curFolder != "" {
							if rs, ok := ss.cachedRemoteByFolder[curFolder]; ok && rs.HasMeta {
								menuItem(m, iconPalette, i18n.T("从云端同步图标与主题")).OnClick(func() {
									if !st.busy {
										a.applyRemoteSpaceMeta(spCopy, rs)
									}
								})
							}
						}
						m.Separator()
						for _, rs := range ss.remoteSpaces {
							item := rs
							title := item.Name
							if item.Name != item.Folder {
								title = item.Name + " (" + item.Folder + ")"
							}
							owner := ss.cachedFolderOwners[item.Folder]
							menuChoiceItem(m, title, curFolder == item.Folder).Disabled(owner != "" && owner != spCopy.ID).OnClick(func() {
								a.requestBindRemoteSpace(spCopy.ID, item)
							})
						}
					}).Style(style.Width(24), style.Height(24))
				}
				enabled := ui.NewSignal(*ptr)
				ui.Switch(enabled, "").Key("sw-" + sp.ID).Label(sp.Name).Disabled(isCloudSync && st.busy).OnChange(func() { *ptr = enabled.Peek(); a.savePluginSettings() })
			})
		}

		if !isCloudSync {
			return
		}
		p := a.findInstalledPlugin(cloudSyncPluginID)
		if p == nil || !pluginHasCommand(p.Manifest, "list-remote-spaces") {
			ui.Text(i18n.T("当前版本的云同步插件仅支持同步本机空间。")).Style(style.FontSize(12), style.TextColor(t.TextMuted))
			return
		}

		unpulled := ss.cachedUnpulled

		ui.Box().Style(style.Height(1), style.Margin(4, 0), style.Background(t.Text.Alpha(0.06)))
		hdr := ui.Row().Key("remote-spaces-hdr").Style(style.Gap(8), style.Align(style.Center))
		if ss.scrollToRemote {
			hdr.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start})
			ss.scrollToRemote = ss.remoteSpacesLoading
		}
		hdr.Children(func() {
			ui.Text(i18n.T("仅在云端的空间")).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(t.TextMuted), style.Grow(1))
			if len(unpulled) > 1 {
				a.button("pull-all-remote", i18n.T("全部拉取"), sbtnSecondary, st.busy || ss.remoteSpacesLoading).OnClick(func() {
					a.pullAllRemoteSpaces(unpulled)
				})
			}
			if p.Enabled {
				a.button("refresh-remote-spaces", i18n.T("刷新云端"), sbtnGhost, ss.remoteSpacesLoading).OnClick(func() {
					if a.persistPluginSettings() {
						a.fetchCloudSyncRemoteSpaces(false)
					}
				})
			}
		})

		if ss.skippedRemoteFolders > 0 && !ss.remoteSpacesLoading && ss.remoteSpacesErr == "" {
			ui.Text(fmt.Sprintf(i18n.T("已跳过 %d 个目录，云同步插件无法按原名关联。"), ss.skippedRemoteFolders)).Style(style.FontSize(12), style.TextColor(t.TextMuted))
		}
		switch {
		case ss.remoteSpacesLoading:
			ui.Text(i18n.T("正在获取云端空间列表…")).Style(style.FontSize(12), style.TextColor(t.TextMuted))
		case ss.remoteSpacesErr != "":
			ui.Row().Key("remote-spaces-err").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(ss.remoteSpacesErr).Style(style.FontSize(12), style.TextColor(t.Danger), style.Grow(1), style.MinWidth(0))
				if p.Enabled {
					a.button("retry-remote-spaces", i18n.T("重试"), sbtnSecondary, ss.remoteSpacesLoading).OnClick(func() {
						if a.persistPluginSettings() {
							a.fetchCloudSyncRemoteSpaces(false)
						}
					})
				}
			})
		case !ss.remoteSpacesLoaded:
			ui.Text(i18n.T("配置连接后点击「测试连接」或「刷新云端」，即可查看并拉取远端空间。")).Style(style.FontSize(12), style.TextColor(t.TextMuted))
		case len(ss.remoteSpaces) == 0 && ss.skippedRemoteFolders == 0:
			ui.Text(i18n.T("云端暂无空间（开启本机空间开关并同步后将上传）。")).Style(style.FontSize(12), style.TextColor(t.TextMuted))
		case len(unpulled) == 0 && ss.skippedRemoteFolders == 0:
			ui.Text(i18n.T("所有云端空间都已关联到本地。")).Style(style.FontSize(12), style.TextColor(t.TextMuted))
		default:
			for _, rs := range unpulled {
				item := rs
				badgeBg := t.Text.Alpha(0.06)
				badgeInk := t.Text
				var rawHex string
				if item.Theme != nil && len(item.Theme.Colors) > 0 {
					rawHex = item.Theme.Colors[0]
				} else if item.Color != "" {
					rawHex = item.Color
				}
				if col, ok := validHexColor(rawHex); ok {
					badgeBg = col.Alpha(0.18)
				}
				var subParts []string
				if item.HasMeta && item.Name != item.Folder {
					subParts = append(subParts, fmt.Sprintf(i18n.T("远端目录：%s"), item.Folder))
				}
				if item.HasMeta {
					subParts = append(subParts, i18n.T("含空间图标与主题"))
				}
				if ts := formatRemoteUpdatedAt(item.UpdatedAt); ts != "" {
					subParts = append(subParts, fmt.Sprintf(i18n.T("更新于 %s"), ts))
				}
				sub := i18n.T("未在本地创建")
				if len(subParts) > 0 {
					sub = strings.Join(subParts, " · ")
				}
				pulling := st.busy && ss.pullingFolders[item.Folder]
				pullBtnText := i18n.T("拉取到本地")
				if pulling {
					pullBtnText = i18n.T("拉取中…")
				}
				ui.Row().Key("rem-"+item.Folder).Style(style.Padding(4, 0), style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(24), style.Height(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(badgeBg)).Children(func() {
						spaceGlyph(item.Icon, item.Symbol, item.Name, 13, badgeInk)
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Gap(1)).Children(func() {
						ui.Text(item.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
						ui.Text(sub).Style(style.FontSize(11), style.TextColor(t.TextMuted), style.SingleLine(true))
					})
					a.button("pull-"+item.Folder, pullBtnText, sbtnSecondary, st.busy).Label(i18n.T("拉取 ") + item.Name).OnClick(func() {
						a.pullRemoteSpace(item, "")
					})
					a.iconMenuButton("rem-menu-"+item.Folder, iconEllipsis, item.Name+i18n.T(" 的更多操作"), i18n.T("更多"), false, func(m *editor.PopupMenu) {
						menuItem(m, iconFolderOpen, i18n.T("拉取到指定文件夹…")).Disabled(st.busy).OnClick(func() {
							a.pickFolderAndPullRemoteSpace(item)
						})
						if len(localSpaces) > 0 {
							submenuItem(m, iconLink, i18n.T("关联到已有空间"), func(sub *editor.PopupMenu) {
								for _, lsp := range localSpaces {
									targetSp := lsp
									menuItem(sub, iconFolder, targetSp.Name).Disabled(st.busy).OnClick(func() {
										a.requestBindRemoteSpace(targetSp.ID, item)
									})
								}
							})
						}
					}).Style(style.Width(26), style.Height(26))
				})
			}
		}
	})
}

func (a *App) uniqueSpaceRoot(name string) string {
	folder := sanitizeCloudFolderName(name)
	if !filepath.IsLocal(folder) {
		folder = "Space"
	}
	base := a.defaultRoot(folder)
	cand := base
	for i := 2; i < 1000; i++ {
		if a.findSpaceByRoot(cand) == nil {
			info, err := os.Lstat(cand)
			if err != nil && os.IsNotExist(err) {
				return cand
			}
			if err == nil && info.IsDir() {
				if ents, rerr := os.ReadDir(cand); rerr == nil && len(ents) == 0 {
					return cand
				}
			}
		}
		cand = fmt.Sprintf("%s (%d)", base, i)
	}
	return base + "-" + space.NewID()[:6]
}

func (a *App) createLocalSpaceFromRemote(item remoteSpaceItem, targetRoot string) (*space.Space, bool) {
	name := strings.TrimSpace(item.Name)
	if name == "" {
		name = strings.TrimSpace(item.Folder)
	}
	if name == "" {
		name = i18n.T("空间")
	}
	root := targetRoot
	if root == "" {
		root = a.uniqueSpaceRoot(name)
	}
	resolved, err := vault.ExistingPath(root)
	if err != nil {
		a.notify("无法使用该文件夹。%v", err)
		return nil, false
	}
	if existing := a.findSpaceByRoot(resolved); existing != nil {
		a.notify("该文件夹已作为空间「%s」打开。", existing.Name)
		return nil, false
	}
	if overlap, _ := a.findOverlappingSpace(resolved); overlap != nil {
		a.notify("与空间「%s」目录重叠", overlap.Name)
		return nil, false
	}
	_, statErr := os.Stat(root)
	if err := os.MkdirAll(root, 0o755); err != nil {
		a.notify("创建文件夹 %s 失败。%v", root, err)
		return nil, false
	}
	s := a.state.Add(name, root)
	a.applyRemoteSpaceFields(s, item)
	s.ExternalHistory = !a.isManagedSpaceRoot(root)
	return s, statErr == nil
}

func applyRemoteSpaceAppearance(s *space.Space, item remoteSpaceItem) {
	if s == nil {
		return
	}
	if item.HasMeta || item.Symbol != "" || item.Icon != "" {
		s.SetIcon(item.Icon, item.Symbol)
	}
	if item.Theme != nil && len(item.Theme.Colors) > 0 {
		s.SetTheme(space.Theme{
			Colors:       slices.Clone(item.Theme.Colors),
			Intensity:    item.Theme.Intensity,
			Noise:        item.Theme.Noise,
			Appearance:   item.Theme.Appearance,
			TimeGradient: item.Theme.TimeGradient,
		})
	} else if space.ValidHex(item.Color) {
		s.Theme = nil
		s.Color = item.Color
	}
}

func (a *App) applyRemoteSpaceFields(s *space.Space, item remoteSpaceItem) {
	applyRemoteSpaceAppearance(s, item)
	if item.AttachmentsDir != "" {
		s.SetAttachmentsDir(item.AttachmentsDir)
	} else if item.PerDocAssets {
		s.SetPerDocAssets(true)
	}
	if item.DocSubdirAssets {
		s.SetDocSubdirAssets(true)
	}
	if item.AssetsDirName != "" {
		s.SetAssetsDirName(item.AssetsDirName)
	}
}

func (a *App) applyRemoteSpaceMeta(s *space.Space, item remoteSpaceItem) {
	if s == nil {
		return
	}
	applyRemoteSpaceAppearance(s, item)
	a.saveState()
	a.notify("已同步空间「%s」的图标与主题。", s.Name)
}

func (a *App) pullRemoteSpace(item remoteSpaceItem, targetRoot string) {
	if !a.canBindCloudFolder("", item) {
		return
	}
	if targetRoot != "" {
		targetRoot = filepath.Clean(targetRoot)
		if existing := a.findSpaceByRoot(targetRoot); existing != nil {
			a.requestBindRemoteSpace(existing.ID, item)
			return
		}
		if overlap, _ := a.findOverlappingSpace(targetRoot); overlap != nil {
			a.notify("与空间「%s」目录重叠", overlap.Name)
			return
		}
		if _, err := os.Stat(targetRoot); !errors.Is(err, os.ErrNotExist) {
			count, _, err := inspectLocalSpaceFiles(targetRoot)
			if err != nil {
				a.notify("无法使用该文件夹。%v", err)
				return
			}
			if count > 0 {
				a.pluginsUI.settings.bindConfirm = &bindConfirmState{
					targetRoot: targetRoot, spaceName: shortPath(targetRoot), item: item, fileCount: count,
				}
				a.modelChanged()
				return
			}
		}
	}
	a.startRemoteSpacePull([]remoteSpaceItem{item}, targetRoot)
}

func (a *App) pullAllRemoteSpaces(items []remoteSpaceItem) {
	a.startRemoteSpacePull(items, "")
}

func (a *App) canBindCloudFolder(spaceID string, item remoteSpaceItem) bool {
	ss := &a.pluginsUI.settings
	if !ss.canBindFolderName(item.Folder) || !ss.open || ss.pluginID != cloudSyncPluginID || a.pluginRunState(cloudSyncPluginID).busy {
		return false
	}
	a.ensureSpacesViewCache()
	if owner := ss.cachedFolderOwners[item.Folder]; owner != "" && owner != spaceID {
		a.notify("云端目录「%s」已关联其他本机空间。", item.Folder)
		return false
	}
	return true
}

// Saving an edited connection invalidates the old discovery list. A row from
// that list must never start a sync against the newly selected account.
func (a *App) saveCloudPullSource() bool {
	gen := a.pluginsUI.settings.remoteSpacesGen
	return a.cloudDiscoveryCurrent(gen) && a.persistPluginSettings() && a.cloudDiscoveryCurrent(gen)
}

func (a *App) startRemoteSpacePull(items []remoteSpaceItem, targetRoot string) {
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil || !p.Enabled || len(items) == 0 || a.pluginRunState(cloudSyncPluginID).busy || !a.saveCloudPullSource() {
		return
	}
	created := map[string]pendingPullInfo{}
	seen := map[string]bool{}
	var ids []string
	for _, item := range items {
		if seen[item.Folder] || !a.canBindCloudFolder("", item) {
			continue
		}
		s, hadDir := a.createLocalSpaceFromRemote(item, targetRoot)
		if s == nil {
			continue
		}
		seen[item.Folder] = true
		created[s.ID] = pendingPullInfo{item: item, created: true, hadDir: hadDir}
		ids = append(ids, s.ID)
	}
	if len(ids) == 0 {
		return
	}
	undoCreation := func() {
		for _, id := range ids {
			sp := a.state.Get(id)
			_ = a.state.Remove(id)
			if !created[id].hadDir {
				_ = os.Remove(sp.Root) // only removes an empty directory
			}
		}
		a.pluginsUI.settings.spacesViewDirty = true
	}
	if err := a.saveStateStrict(); err != nil {
		undoCreation()
		a.notify("保存空间设置失败。%v", err)
		return
	}
	if _, ok := a.persistCloudBindings(created); !ok {
		undoCreation()
		a.saveState()
		return
	}
	ss := &a.pluginsUI.settings
	ss.bindConfirm = nil
	ss.lastPulledSpaceID, ss.lastPulledSpaceName, ss.lastPulledCount = "", "", 0
	if ss.pullingFolders == nil {
		ss.pullingFolders = map[string]bool{}
	}
	if a.pluginsUI.pendingPulls == nil {
		a.pluginsUI.pendingPulls = map[string]pendingPullInfo{}
	}
	for id, info := range created {
		ss.pullingFolders[info.item.Folder] = true
		a.pluginsUI.pendingPulls[id] = info
	}
	if a.settingsOpen && a.settingsTab == tabSpaces {
		a.refreshSettingsSpacesCache()
	}
	st := a.pluginRunState(cloudSyncPluginID)
	if len(ids) == 1 {
		st.status = fmt.Sprintf(i18n.T("正在拉取远端空间「%s」…"), a.state.Get(ids[0]).Name)
	} else {
		st.status = fmt.Sprintf(i18n.T("正在拉取 %d 个远端空间…"), len(ids))
	}
	a.sidebarChanged()
	a.runPluginCommand(p, "sync-now", map[string]any{"trigger": "pull", "spaceIds": ids}, false)
}

// persistCloudBindings stages the switches and explicit folders as one settings
// write. A failed write leaves the user's previous selections available to retry.
func (a *App) persistCloudBindings(entries map[string]pendingPullInfo) (undo func(), ok bool) {
	ss := &a.pluginsUI.settings
	prevBufs := ss.spaceBufs
	prevSpaces, prevBindings := ss.values["spaces"], ss.values["spaceBindings"]
	ss.spaceBufs = make(map[string]*bool, len(prevBufs)+len(entries))
	maps.Copy(ss.spaceBufs, prevBufs)
	for id, entry := range entries {
		on := true
		ss.spaceBufs[id] = &on
		setPluginSpaceBinding(ss.values, id, entry.item.Folder, entry.item.RemoteID)
	}
	restore := func() {
		ss.spaceBufs = prevBufs
		ss.values["spaces"] = prevSpaces
		if prevBindings == nil {
			delete(ss.values, "spaceBindings")
		} else {
			ss.values["spaceBindings"] = prevBindings
		}
		ss.spacesViewDirty = true
	}
	if !a.persistPluginSettings() {
		restore()
		return nil, false
	}
	return func() {
		restore()
		a.savePluginSettings()
	}, true
}

func (a *App) finalizePendingPulls(spaceIDs, syncedIDs []string, resultsKnown bool) {
	if len(a.pluginsUI.pendingPulls) == 0 {
		return
	}
	var rolledBack []string
	var succeededID, succeededName string
	var succeededCount int
	synced := make(map[string]bool, len(syncedIDs))
	for _, id := range syncedIDs {
		synced[id] = true
	}

	for _, id := range spaceIDs {
		info, ok := a.pluginsUI.pendingPulls[id]
		if !ok {
			continue
		}
		delete(a.pluginsUI.pendingPulls, id)
		sp := a.state.Get(id)
		if sp == nil {
			continue
		}
		if synced[id] {
			succeededCount++
			succeededID, succeededName = sp.ID, sp.Name
			continue
		}
		if !resultsKnown || !info.created || a.regularSpaceCount() <= 1 {
			continue
		}
		count, _, err := inspectLocalSpaceFiles(sp.Root)
		if err != nil || count > 0 || a.cloudSpaceHasLiveEdits(id, "") {
			continue
		}
		if _, err := a.forgetCloudSyncSpace(id); err != nil {
			continue
		}
		a.detachSpace(sp)
		if !info.hadDir {
			// Remove only a directory that is still completely empty.
			_ = os.Remove(sp.Root)
		}
		rolledBack = append(rolledBack, info.item.Name)
	}
	if len(rolledBack) > 0 {
		a.pluginsUI.settings.spacesViewDirty = true
		msg := fmt.Sprintf(i18n.T("拉取空间「%s」失败，已恢复未拉取状态，请检查网络或配置后重试。"), strings.Join(rolledBack, "、"))
		if a.pluginsUI.settings.open && a.pluginsUI.settings.pluginID == cloudSyncPluginID {
			st := a.pluginRunState(cloudSyncPluginID)
			if st.err != "" {
				st.err = msg + " (" + st.err + ")"
			} else {
				st.err = msg
			}
		} else {
			a.notify("%s", msg)
		}
	}
	if succeededCount > 0 && a.pluginsUI.settings.open && a.pluginsUI.settings.pluginID == cloudSyncPluginID {
		a.pluginsUI.settings.lastPulledCount = succeededCount
		if succeededCount == 1 {
			a.pluginsUI.settings.lastPulledSpaceID = succeededID
			a.pluginsUI.settings.lastPulledSpaceName = succeededName
		} else {
			a.pluginsUI.settings.lastPulledSpaceID = ""
			a.pluginsUI.settings.lastPulledSpaceName = fmt.Sprintf(i18n.T("%d 个空间"), succeededCount)
		}
	}
}

func inspectLocalSpaceFiles(root string) (fileCount int, starterRel string, err error) {
	root, err = vault.ExistingPath(root)
	if err != nil {
		return 0, "", err
	}
	var singleRel string
	metadataDir := filepath.Join(root, ".arcmd")
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if filepath.Dir(p) == metadataDir && name != "templates" {
				return filepath.SkipDir
			}
			if p != root && (name == ".arcmd" && p != metadataDir || name == ".git" || name == ".obsidian" || name == ".trash") {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Dir(p) == metadataDir || name == ".DS_Store" || name == "Thumbs.db" {
			return nil
		}
		fileCount++
		if fileCount == 1 && filepath.Dir(p) == root && d.Type().IsRegular() {
			singleRel = name
		}
		return nil
	})
	if err == nil && fileCount == 1 && (singleRel == starterName || singleRel == "Start here.md") {
		raw, readErr := os.ReadFile(filepath.Join(root, singleRel))
		if readErr != nil {
			return fileCount, "", readErr
		}
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		if text == starter || text == starterEnglish {
			starterRel = singleRel
		}
	}
	return fileCount, starterRel, err
}

func (a *App) cloudSpaceHasLiveEdits(spaceID, rel string) bool {
	for _, doc := range a.residentDocuments() {
		belongs := doc.space != nil && doc.space.ID == spaceID && (rel == "" || doc.rel == rel)
		if (belongs || rel == "" && a.spaceSessionContains(spaceID, doc)) && doc.hasLiveEdits() {
			return true
		}
	}
	return false
}

func formatRemoteUpdatedAt(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	tm, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return ""
	}
	loc := tm.Local()
	now := time.Now()
	if loc.Year() == now.Year() && loc.Month() == now.Month() && loc.Day() == now.Day() {
		return fmt.Sprintf(i18n.T("今天 %s"), loc.Format("15:04"))
	}
	if loc.Year() == now.Year() {
		return loc.Format("01-02 15:04")
	}
	return loc.Format("2006-01-02")
}

func (a *App) requestBindRemoteSpace(spaceID string, item remoteSpaceItem) {
	defer a.modelChanged()
	sp := a.state.Get(spaceID)
	if sp == nil || sp.IsExternal() || !a.canBindCloudFolder(spaceID, item) {
		return
	}
	if a.pluginsUI.settings.cachedBindings[spaceID].RemoteFolder == item.Folder {
		return
	}
	fileCount, starterRel, err := inspectLocalSpaceFiles(sp.Root)
	if err != nil {
		a.notify("无法使用该文件夹。%v", err)
		return
	}
	if fileCount == 0 && !a.cloudSpaceHasLiveEdits(spaceID, "") {
		a.bindAndSyncRemoteSpace(spaceID, item)
		return
	}
	if starterRel != "" && a.cloudSpaceHasLiveEdits(spaceID, starterRel) {
		starterRel = ""
	}
	a.pluginsUI.settings.bindConfirm = &bindConfirmState{
		spaceID: spaceID, spaceName: sp.Name, item: item, fileCount: fileCount, starterOnly: starterRel,
	}
}

func (a *App) bindAndSyncRemoteSpace(spaceID string, item remoteSpaceItem) {
	a.confirmCloudBinding(&bindConfirmState{spaceID: spaceID, item: item}, false)
}

func (a *App) confirmCloudBinding(bc *bindConfirmState, removeStarter bool) {
	if bc.targetRoot != "" {
		a.startRemoteSpacePull([]remoteSpaceItem{bc.item}, bc.targetRoot)
		return
	}
	p := a.findInstalledPlugin(cloudSyncPluginID)
	sp := a.state.Get(bc.spaceID)
	if p == nil || !p.Enabled || sp == nil || sp.IsExternal() || !a.canBindCloudFolder(sp.ID, bc.item) || !a.saveCloudPullSource() {
		return
	}
	if removeStarter {
		_, current, err := inspectLocalSpaceFiles(sp.Root)
		if err != nil || current == "" || current != bc.starterOnly || a.cloudSpaceHasLiveEdits(sp.ID, current) {
			a.requestBindRemoteSpace(sp.ID, bc.item)
			return
		}
	}
	undo, ok := a.persistCloudBindings(map[string]pendingPullInfo{sp.ID: {item: bc.item}})
	if !ok {
		return
	}
	if removeStarter {
		if err := a.trashItem(filepath.Join(sp.Root, bc.starterOnly)); err != nil {
			undo()
			a.notify("无法移除引导页。%v", err)
			return
		}
		a.closeSpaceStarterIfOpen(sp, bc.starterOnly)
		a.refreshTree()
	}
	a.pluginsUI.settings.bindConfirm = nil
	a.runPluginCommand(p, "sync-now", map[string]any{"trigger": "bind", "spaceIds": []string{sp.ID}}, false)
}

func (a *App) cloudBindConfirmBanner(t *ui.Theme, bc *bindConfirmState) {
	if bc == nil {
		return
	}
	ss := &a.pluginsUI.settings
	ui.Column().Key("cloud-bind-confirm").Style(style.NoShrink(true), style.Padding(10, 12), style.Radius(10), style.Gap(8), style.Background(t.Warning.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(t.Warning.Alpha(0.32))).Children(func() {
		title := fmt.Sprintf(i18n.T("确认将远端「%s」关联到「%s」？"), bc.item.Name, bc.spaceName)
		ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(600))
		var desc string
		if bc.starterOnly != "" {
			desc = fmt.Sprintf(i18n.T("本机空间当前仅含未修改的初始引导页「%s」，可先移除后再拉取，避免与云端撞车。"), bc.starterOnly)
		} else {
			desc = fmt.Sprintf(i18n.T("本机空间已有 %d 个文件，关联后将双向合并同步；同名且内容不同的文件会进入三栏冲突合并。"), bc.fileCount)
		}
		ui.Text(desc).Style(style.FontSize(11.5), style.TextColor(t.TextMuted))
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Spacer()
			a.button("bind-confirm-cancel", i18n.T("取消"), sbtnGhost, false).OnClick(func() {
				ss.bindConfirm = nil
				return
			})
			if bc.starterOnly != "" {
				a.button("bind-confirm-merge", i18n.T("保留并合并"), sbtnSecondary, false).OnClick(func() {
					a.confirmCloudBinding(bc, false)
					return
				})
				a.button("bind-confirm-replace", i18n.T("移除引导页并拉取"), sbtnPrimary, false).OnClick(func() {
					a.confirmCloudBinding(bc, true)
					return
				})
			} else {
				a.button("bind-confirm-ok", i18n.T("确认关联并同步"), sbtnPrimary, false).OnClick(func() {
					a.confirmCloudBinding(bc, false)
					return
				})
			}
		})
	})
}

func (a *App) closeSpaceStarterIfOpen(sp *space.Space, rel string) {
	if sp == nil || rel == "" {
		return
	}
	for _, d := range a.residentDocuments() {
		if d.space != nil && d.space.ID == sp.ID && d.rel == rel {
			a.replaceReferences(d, nil)
		}
	}
	if sp.LastOpen == rel {
		sp.LastOpen = ""
	}
}

func (a *App) cloudPulledBanner(t *ui.Theme, ss *pluginSettingsState) {
	ui.Row().Key("cloud-pulled-banner").Style(style.NoShrink(true), style.Padding(8, 12), style.Radius(10), style.Gap(8), style.Align(style.Center), style.Background(t.Success.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(t.Success.Alpha(0.28))).Children(func() {
		ui.Icon(iconCheck).Style(style.FontSize(14), style.TextColor(t.Success))
		msg := fmt.Sprintf(i18n.T("已拉取空间「%s」"), ss.lastPulledSpaceName)
		ui.Text(msg).Style(style.FontSize(12), style.FontWeight(500), style.Grow(1), style.MinWidth(0))
		if ss.lastPulledSpaceID != "" {
			a.button("open-pulled-space", i18n.T("打开空间"), sbtnSecondary, false).OnClick(func() {
				id := ss.lastPulledSpaceID
				ss.lastPulledSpaceID = ""
				ss.lastPulledSpaceName = ""
				ss.lastPulledCount = 0
				ss.open = false
				a.closeLibrary()
				a.switchSpace(id)
			})
		}
	})
}

func (a *App) pickFolderAndPullRemoteSpace(item remoteSpaceItem) {
	gen := a.pluginsUI.settings.remoteSpacesGen
	pull := func(chosen string) {
		if strings.TrimSpace(chosen) != "" && a.cloudDiscoveryCurrent(gen) {
			a.pullRemoteSpace(item, chosen)
		}
	}
	if a.pluginsUI.pickDir != nil {
		a.pluginsUI.pickDir(pull)
		return
	}
	if a.win == nil {
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    win,
			Title:     fmt.Sprintf(i18n.T("选择存放空间「%s」的文件夹"), item.Name),
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		chosen := paths[0]
		win.Update(func() { pull(chosen) })
	}()
}
