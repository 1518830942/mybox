package plugins

import (
	"context"
	"crypto/md5"
	"database/sql"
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
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/netutil"
	"github.com/local/mybox/internal/pinyin"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/store"
)

// Feature defines one triggerable entry command of a JS plugin (uTools-compatible).
type Feature struct {
	Code    string   `json:"code"`
	Explain string   `json:"explain"`
	Cmds    []string `json:"cmds"`
}

// Manifest is the plugin.json schema for pure-Go Goja native JS plugins.
type Manifest struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	Description string    `json:"description"`
	Main        string    `json:"main"`
	Permissions []string  `json:"permissions,omitempty"`
	Features    []Feature `json:"features"`
}

// PluginInfo is the DTO returned to the native Plugin Manager & Command Palette.
type PluginInfo struct {
	Manifest    Manifest `json:"manifest"`
	Enabled     bool     `json:"enabled"`
	IsBuiltin   bool     `json:"isBuiltin"`
	InstallPath string   `json:"installPath"`
	InstalledAt int64    `json:"installedAt"`
}

// CommandMatch represents a plugin feature matched from the unified launcher search bar.
type CommandMatch struct {
	PluginID    string `json:"pluginId"`
	PluginName  string `json:"pluginName"`
	FeatureCode string `json:"featureCode"`
	Explain     string `json:"explain"`
	MatchedCmd  string `json:"matchedCmd"`
	Score       int    `json:"score"`
}

// HTTPRequest describes a proxied request made by a plugin via utools.httpRequest.
type HTTPRequest struct {
	URL      string            `json:"url"`
	Method   string            `json:"method,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Body     string            `json:"body,omitempty"`
	DirectCN bool              `json:"directCN,omitempty"`
}

// HTTPResponse is returned to the plugin from utools.httpRequest.
type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// PluginAction describes a native button rendered by a JS plugin.
type PluginAction struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Primary bool   `json:"primary,omitempty"`
}

// PluginSearchBar configures an optional in-plugin native search bar with quick chips.
type PluginSearchBar struct {
	Placeholder string   `json:"placeholder,omitempty"`
	Value       string   `json:"value,omitempty"`
	ButtonLabel string   `json:"buttonLabel,omitempty"`
	Chips       []string `json:"chips,omitempty"`
}

// PluginBanner shows a highlighted status banner (e.g. currently playing track).
type PluginBanner struct {
	Text        string `json:"text"`
	ActionID    string `json:"actionId,omitempty"`
	ActionLabel string `json:"actionLabel,omitempty"`
}

// PluginEditor renders a multi-line native text editor bound to the plugin.
type PluginEditor struct {
	Value       string `json:"value"`
	Placeholder string `json:"placeholder,omitempty"`
}

// PluginListItem represents one native row rendered by a JS plugin (supports cover art & per-row actions).
type PluginListItem struct {
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Subtitle string         `json:"subtitle,omitempty"`
	Badge    string         `json:"badge,omitempty"`
	CoverURL string         `json:"coverUrl,omitempty"`
	Actions  []PluginAction `json:"actions,omitempty"`
}

// PluginView is the complete declarative native UI state emitted by a JS plugin via utools.render(...).
type PluginView struct {
	Title      string           `json:"title,omitempty"`
	Status     string           `json:"status,omitempty"`
	Actions    []PluginAction   `json:"actions,omitempty"`
	Search     *PluginSearchBar `json:"search,omitempty"`
	Banner     *PluginBanner    `json:"banner,omitempty"`
	Editor     *PluginEditor    `json:"editor,omitempty"`
	Items      []PluginListItem `json:"items,omitempty"`
	EmptyTitle string           `json:"emptyTitle,omitempty"`
	EmptySub   string           `json:"emptySub,omitempty"`
}

// MusicTrack describes a playable Bilibili audio track shared between the plugin and native mini player.
type MusicTrack struct {
	BVID     string `json:"bvid"`
	CID      int64  `json:"cid,omitempty"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Duration string `json:"duration"`
	Play     int64  `json:"play,omitempty"`
	Pic      string `json:"pic,omitempty"`
	CoverURL string `json:"coverUrl,omitempty"`
	AudioURL string `json:"audioUrl,omitempty"`
}

// MusicState tracks the active playlist & playing track for the native mini floating music window.
type MusicState struct {
	Queue   []MusicTrack `json:"queue"`
	Index   int          `json:"index"`
	Playing bool         `json:"playing"`
}

// FloatingWindowOptions configures a plugin-spawned native floating window.
type FloatingWindowOptions struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // "music" | "editor" | "view"
	Title       string `json:"title,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	AlwaysOnTop bool   `json:"alwaysOnTop,omitempty"`
	Text        string `json:"text,omitempty"`
}

// FloatingWindowState describes an open native floating window owned by a plugin.
type FloatingWindowState struct {
	ID          string     `json:"id"`
	PluginID    string     `json:"pluginId"`
	PluginName  string     `json:"pluginName"`
	Kind        string     `json:"kind"`
	Title       string     `json:"title"`
	Width       int        `json:"width"`
	Height      int        `json:"height"`
	AlwaysOnTop bool       `json:"alwaysOnTop"`
	Text        string     `json:"text,omitempty"`
	View        PluginView `json:"view,omitempty"`
	UpdatedAt   int64      `json:"updatedAt"`
}

// FloatingDriver abstracts native MyGo UI floating windows so unit tests stay headless-safe.
type FloatingDriver interface {
	OpenOrUpdate(state FloatingWindowState) error
	Close(windowID string) error
}

type loadedPlugin struct {
	info        Manifest
	dirPath     string
	embedFS     fs.FS
	enabled     bool
	isBuiltin   bool
	installedAt int64
}

// Service manages uTools-compatible pure-Go JS plugins (Goja), isolated KV storage,
// domain-allowlisted HTTP requests, Bilibili loopback audio streaming, and native floating windows.
type Service struct {
	mu              sync.RWMutex
	store           *store.Store
	media           *media.Server
	todoSvc         *todo.Service
	floating        FloatingDriver
	pluginsDir      string
	builtinFS       fs.FS
	plugins         map[string]*loadedPlugin
	vms             map[string]*pluginVM
	views           map[string]PluginView
	windows         map[string]FloatingWindowState
	kvMu            sync.RWMutex
	kvCache         map[string]map[string]string
	musicState      MusicState
	directHTTP      *http.Client
	proxyHTTP       *http.Client
	biliProxy       *biliMediaProxy
	onViewChange    func(pluginID string, view PluginView)
	onMusicChange   func(st MusicState, autoPlay bool)
	onFloatingEvent func(windows []FloatingWindowState)
	onTodoAdded     func()
}

// Options configures Plugins Service.
type Options struct {
	BuiltinFS fs.FS
	Floating  FloatingDriver
}

var validPluginIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9\-_]{1,48}$`)

// New initializes the pure-Go Goja JS plugin engine and mounts loopback Bilibili audio/cover proxy routes.
func New(st *store.Store, mediaSrv *media.Server, todoSvc *todo.Service, opts Options) (*Service, error) {
	pluginsDir := filepath.Join(st.DataDir(), "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create plugins dir: %w", err)
	}

	s := &Service{
		store:      st,
		media:      mediaSrv,
		todoSvc:    todoSvc,
		floating:   opts.Floating,
		pluginsDir: pluginsDir,
		builtinFS:  opts.BuiltinFS,
		plugins:    make(map[string]*loadedPlugin),
		vms:        make(map[string]*pluginVM),
		views:      make(map[string]PluginView),
		windows:    make(map[string]FloatingWindowState),
		kvCache:    make(map[string]map[string]string),
		musicState: MusicState{Index: -1},
		directHTTP: netutil.DirectClient(15 * time.Second),
		proxyHTTP:  netutil.SystemProxyClient(15 * time.Second),
		biliProxy:  newBiliMediaProxy(),
	}

	if mediaSrv != nil {
		mediaSrv.HandleTokenized("/media/bili/audio", s.biliProxy.handleAudio)
		mediaSrv.HandleTokenized("/media/bili/cover", s.biliProxy.handleCover)
	}

	if err := s.Reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetFloatingDriver installs the native MyGo floating window manager.
func (s *Service) SetFloatingDriver(driver FloatingDriver) {
	s.mu.Lock()
	s.floating = driver
	s.mu.Unlock()
}

// SetHooks registers UI reactive callbacks for view updates, music state changes, floating windows, and todos.
func (s *Service) SetHooks(
	onView func(pluginID string, view PluginView),
	onMusic func(st MusicState, autoPlay bool),
	onFloating func(windows []FloatingWindowState),
	onTodo func(),
) {
	s.mu.Lock()
	s.onViewChange = onView
	s.onMusicChange = onMusic
	s.onFloatingEvent = onFloating
	s.onTodoAdded = onTodo
	s.mu.Unlock()
}

// Reload rescans builtin and user-installed JS plugin directories cleanly.
func (s *Service) Reload() error {
	loaded := make(map[string]*loadedPlugin)

	enabledMap := make(map[string]bool)
	rows, err := s.store.DB().Query(`SELECT plugin_id, enabled FROM plugins_state`)
	if err == nil {
		for rows.Next() {
			var id string
			var en int
			if err := rows.Scan(&id, &en); err == nil {
				enabledMap[id] = en == 1
			}
		}
		rows.Close()
	}

	if s.builtinFS != nil {
		entries, err := fs.ReadDir(s.builtinFS, ".")
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				sub, err := fs.Sub(s.builtinFS, e.Name())
				if err != nil {
					continue
				}
				manifest, err := readManifestFS(sub)
				if err != nil {
					continue
				}
				en := true
				if prev, ok := enabledMap[manifest.ID]; ok {
					en = prev
				}
				loaded[manifest.ID] = &loadedPlugin{
					info:        manifest,
					embedFS:     sub,
					enabled:     en,
					isBuiltin:   true,
					installedAt: time.Now().Unix(),
				}
			}
		}
	}

	userEntries, err := os.ReadDir(s.pluginsDir)
	if err == nil {
		for _, e := range userEntries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(s.pluginsDir, e.Name())
			manifest, err := readManifestFS(os.DirFS(dir))
			if err != nil {
				continue
			}
			if _, exists := loaded[manifest.ID]; exists {
				continue
			}
			en := true
			if prev, ok := enabledMap[manifest.ID]; ok {
				en = prev
			}
			fi, _ := e.Info()
			instAt := time.Now().Unix()
			if fi != nil {
				instAt = fi.ModTime().Unix()
			}
			loaded[manifest.ID] = &loadedPlugin{
				info:        manifest,
				dirPath:     dir,
				enabled:     en,
				isBuiltin:   false,
				installedAt: instAt,
			}
		}
	}

	s.mu.Lock()
	s.plugins = loaded
	s.vms = make(map[string]*pluginVM)
	s.mu.Unlock()

	for _, lp := range loaded {
		enInt := 0
		if lp.enabled {
			enInt = 1
		}
		biInt := 0
		if lp.isBuiltin {
			biInt = 1
		}
		_, _ = s.store.DB().Exec(`
INSERT INTO plugins_state(plugin_id, enabled, install_path, is_builtin, installed_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(plugin_id) DO UPDATE SET install_path = excluded.install_path, is_builtin = excluded.is_builtin`,
			lp.info.ID, enInt, lp.dirPath, biInt, lp.installedAt)
	}
	return nil
}

// List returns all loaded plugins sorted by builtin first then name.
func (s *Service) List() []PluginInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]PluginInfo, 0, len(s.plugins))
	for _, lp := range s.plugins {
		out = append(out, s.toPluginInfoLocked(lp))
	}
	slices.SortFunc(out, func(a, b PluginInfo) int {
		if a.IsBuiltin != b.IsBuiltin {
			if a.IsBuiltin {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Manifest.Name, b.Manifest.Name)
	})
	return out
}

// SearchCommands matches enabled plugin features against launcher search input (including Pinyin & prefix args).
func (s *Service) SearchCommands(query string) []CommandMatch {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	firstTok := q
	if idx := strings.IndexAny(q, " \t"); idx > 0 {
		firstTok = strings.TrimSpace(q[:idx])
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	matches := make([]CommandMatch, 0)
	for _, lp := range s.plugins {
		if !lp.enabled {
			continue
		}
		for _, feat := range lp.info.Features {
			bestScore := 0
			bestCmd := ""
			for _, cmd := range feat.Cmds {
				sc := pinyin.MatchScore(pinyin.Build(cmd), q)
				if firstTok != q && strings.EqualFold(cmd, firstTok) && 95 > sc {
					sc = 95
				}
				if sc > bestScore {
					bestScore = sc
					bestCmd = cmd
				}
			}
			if nameScore := pinyin.MatchScore(pinyin.Build(lp.info.Name), q); nameScore > bestScore {
				bestScore = nameScore
				bestCmd = lp.info.Name
			}
			if expScore := pinyin.MatchScore(pinyin.Build(feat.Explain), q) * 8 / 10; expScore > bestScore {
				bestScore = expScore
				bestCmd = feat.Explain
			}
			if bestScore > 0 {
				matches = append(matches, CommandMatch{
					PluginID:    lp.info.ID,
					PluginName:  lp.info.Name,
					FeatureCode: feat.Code,
					Explain:     feat.Explain,
					MatchedCmd:  bestCmd,
					Score:       bestScore,
				})
			}
		}
	}

	slices.SortFunc(matches, func(a, b CommandMatch) int {
		if a.Score != b.Score {
			if a.Score > b.Score {
				return -1
			}
			return 1
		}
		return strings.Compare(a.PluginName, b.PluginName)
	})
	return matches
}

// InstallFromDir validates a local JS plugin directory containing plugin.json + main.js and installs it.
func (s *Service) InstallFromDir(srcDir string) (PluginInfo, error) {
	cleaned := strings.TrimSpace(srcDir)
	if cleaned == "" {
		return PluginInfo{}, errors.New("插件目录路径不能为空")
	}
	if strings.HasPrefix(cleaned, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			cleaned = filepath.Join(home, cleaned[2:])
		}
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return PluginInfo{}, fmt.Errorf("无效目录路径：%w", err)
	}
	manifest, err := readManifestFS(os.DirFS(abs))
	if err != nil {
		return PluginInfo{}, fmt.Errorf("插件清单校验失败：%w", err)
	}

	s.mu.RLock()
	if existing, ok := s.plugins[manifest.ID]; ok && existing.isBuiltin {
		s.mu.RUnlock()
		return PluginInfo{}, fmt.Errorf("插件 ID %q 与内置插件冲突，请修改 plugin.json 中的 id", manifest.ID)
	}
	s.mu.RUnlock()

	dstDir := filepath.Join(s.pluginsDir, manifest.ID)
	_ = os.RemoveAll(dstDir)
	if err := copyDir(abs, dstDir); err != nil {
		return PluginInfo{}, fmt.Errorf("复制插件目录失败：%w", err)
	}
	if err := s.Reload(); err != nil {
		return PluginInfo{}, err
	}

	s.mu.RLock()
	lp, ok := s.plugins[manifest.ID]
	s.mu.RUnlock()
	if !ok {
		return PluginInfo{}, errors.New("安装后加载插件失败")
	}
	return s.toPluginInfoLocked(lp), nil
}

// SetEnabled toggles whether a plugin is enabled and closes any open floating windows if disabled.
func (s *Service) SetEnabled(pluginID string, enabled bool) (PluginInfo, error) {
	s.mu.Lock()
	lp, ok := s.plugins[pluginID]
	if !ok {
		s.mu.Unlock()
		return PluginInfo{}, errors.New("未找到指定插件")
	}
	lp.enabled = enabled
	if !enabled {
		delete(s.vms, pluginID)
	}
	info := s.toPluginInfoLocked(lp)
	s.mu.Unlock()

	enInt := 0
	if enabled {
		enInt = 1
	} else {
		s.closePluginFloatingWindows(pluginID)
	}
	_, err := s.store.DB().Exec(`UPDATE plugins_state SET enabled = ? WHERE plugin_id = ?`, enInt, pluginID)
	return info, err
}

// Uninstall removes a user-installed external plugin (builtin plugins cannot be uninstalled).
func (s *Service) Uninstall(pluginID string) error {
	s.mu.Lock()
	lp, ok := s.plugins[pluginID]
	if !ok {
		s.mu.Unlock()
		return errors.New("未找到指定插件")
	}
	if lp.isBuiltin {
		s.mu.Unlock()
		return errors.New("内置插件不可卸载，可点击停用暂时关闭")
	}
	dir := lp.dirPath
	delete(s.plugins, pluginID)
	delete(s.vms, pluginID)
	delete(s.views, pluginID)
	s.mu.Unlock()

	s.closePluginFloatingWindows(pluginID)
	s.kvMu.Lock()
	delete(s.kvCache, pluginID)
	s.kvMu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	_, _ = s.store.DB().Exec(`DELETE FROM plugins_state WHERE plugin_id = ?`, pluginID)
	_, _ = s.store.DB().Exec(`DELETE FROM plugin_kv WHERE plugin_id = ?`, pluginID)
	return nil
}

func (s *Service) closePluginFloatingWindows(pluginID string) {
	s.mu.Lock()
	var toClose []string
	for wid, st := range s.windows {
		if st.PluginID == pluginID {
			toClose = append(toClose, wid)
			delete(s.windows, wid)
		}
	}
	driver := s.floating
	cb := s.onFloatingEvent
	remaining := s.listFloatingLocked()
	s.mu.Unlock()

	if driver != nil {
		for _, wid := range toClose {
			_ = driver.Close(wid)
		}
	}
	if cb != nil {
		cb(remaining)
	}
}

// StorageGet reads a namespaced KV value for pluginID (backed by an in-memory write-through cache).
func (s *Service) StorageGet(pluginID, key string) (string, error) {
	if err := s.requirePermission(pluginID, "storage"); err != nil {
		return "", err
	}
	s.kvMu.RLock()
	if ns, ok := s.kvCache[pluginID]; ok {
		if val, hit := ns[key]; hit {
			s.kvMu.RUnlock()
			return val, nil
		}
	}
	s.kvMu.RUnlock()

	var val string
	err := s.store.ReadDB().QueryRow(`SELECT value FROM plugin_kv WHERE plugin_id = ? AND key = ?`, pluginID, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		val = ""
		err = nil
	}
	if err != nil {
		return "", err
	}
	s.kvMu.Lock()
	ns := s.kvCache[pluginID]
	if ns == nil {
		ns = make(map[string]string)
		s.kvCache[pluginID] = ns
	}
	ns[key] = val
	s.kvMu.Unlock()
	return val, nil
}

// StorageSet writes a namespaced KV value for pluginID, short-circuiting no-op writes.
func (s *Service) StorageSet(pluginID, key, value string) error {
	if err := s.requirePermission(pluginID, "storage"); err != nil {
		return err
	}
	if strings.TrimSpace(key) == "" {
		return errors.New("storage key 不能为空")
	}
	s.kvMu.RLock()
	if ns, ok := s.kvCache[pluginID]; ok {
		if prev, hit := ns[key]; hit && prev == value {
			s.kvMu.RUnlock()
			return nil
		}
	}
	s.kvMu.RUnlock()

	_, err := s.store.DB().Exec(`
INSERT INTO plugin_kv(plugin_id, key, value, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(plugin_id, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		pluginID, key, value, time.Now().Unix())
	if err != nil {
		return err
	}
	s.kvMu.Lock()
	ns := s.kvCache[pluginID]
	if ns == nil {
		ns = make(map[string]string)
		s.kvCache[pluginID] = ns
	}
	ns[key] = value
	s.kvMu.Unlock()
	return nil
}

// StorageRemove deletes one key from pluginID's KV namespace.
func (s *Service) StorageRemove(pluginID, key string) error {
	if err := s.requirePermission(pluginID, "storage"); err != nil {
		return err
	}
	_, err := s.store.DB().Exec(`DELETE FROM plugin_kv WHERE plugin_id = ? AND key = ?`, pluginID, key)
	if err != nil {
		return err
	}
	s.kvMu.Lock()
	if ns, ok := s.kvCache[pluginID]; ok {
		delete(ns, key)
	}
	s.kvMu.Unlock()
	return nil
}

// PluginHTTPRequest performs an allowlisted, redirect-guarded HTTP request on behalf of pluginID.
func (s *Service) PluginHTTPRequest(pluginID string, req HTTPRequest) (HTTPResponse, error) {
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return HTTPResponse{}, errors.New("无效请求 URL")
	}
	if err := s.requireHTTPPermission(pluginID, u.Hostname()); err != nil {
		return HTTPResponse{}, err
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(context.Background(), method, req.URL, bodyReader)
	if err != nil {
		return HTTPResponse{}, err
	}
	if _, hasUA := req.Headers["User-Agent"]; !hasUA {
		httpReq.Header.Set("User-Agent", netutil.DefaultUserAgent)
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	baseClient := s.proxyHTTP
	if req.DirectCN || netutil.IsDomesticURL(req.URL) {
		baseClient = s.directHTTP
	}
	client := netutil.WithRedirectCheck(baseClient, func(nextReq *http.Request, via []*http.Request) error {
		if len(via) >= 6 {
			return errors.New("重定向次数过多")
		}
		if nextReq.URL.Scheme != "http" && nextReq.URL.Scheme != "https" {
			return errors.New("拒绝非 http/https 重定向目标")
		}
		return s.requireHTTPPermission(pluginID, nextReq.URL.Hostname())
	})

	resp, err := client.Do(httpReq)
	if err != nil {
		return HTTPResponse{}, err
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return HTTPResponse{}, err
	}
	outHeaders := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			outHeaders[strings.ToLower(k)] = strings.Join(vals, "; ")
		}
	}
	return HTTPResponse{
		Status:  resp.StatusCode,
		Headers: outHeaders,
		Body:    string(rawBody),
	}, nil
}

// PluginAddTodo allows a permitted plugin to create a MyBox Todo item.
func (s *Service) PluginAddTodo(pluginID string, req todo.QuickAddRequest) (todo.TodoItem, error) {
	if err := s.requirePermission(pluginID, "todo"); err != nil {
		return todo.TodoItem{}, err
	}
	if s.todoSvc == nil {
		return todo.TodoItem{}, errors.New("待办服务未就绪")
	}
	req.SourceType = "plugin"
	if req.SourceRef == "" {
		req.SourceRef = pluginID
	}
	item, err := s.todoSvc.QuickAdd(req)
	if err == nil {
		s.mu.RLock()
		cb := s.onTodoAdded
		s.mu.RUnlock()
		if cb != nil {
			cb()
		}
	}
	return item, err
}

// OpenExternalURL opens an http(s) URL in the OS default browser.
func (s *Service) OpenExternalURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("仅允许打开 http/https 链接")
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", rawURL).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", rawURL).Start()
	default:
		return exec.Command("xdg-open", rawURL).Start()
	}
}

// CreateFloatingWindow opens or updates a native floating window owned by pluginID.
func (s *Service) CreateFloatingWindow(pluginID string, opts FloatingWindowOptions) (FloatingWindowState, error) {
	if err := s.requirePermission(pluginID, "floatingWindow"); err != nil {
		return FloatingWindowState{}, err
	}
	s.mu.RLock()
	lp, ok := s.plugins[pluginID]
	s.mu.RUnlock()
	if !ok {
		return FloatingWindowState{}, errors.New("未找到指定插件")
	}

	winID := strings.TrimSpace(opts.ID)
	if winID == "" {
		winID = pluginID + "-float"
	}
	kind := strings.TrimSpace(opts.Kind)
	if kind == "" {
		kind = "view"
	}
	w := opts.Width
	if w < 240 {
		w = 340
	}
	h := opts.Height
	if h < 96 {
		h = 180
	}
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = lp.info.Name
	}

	state := FloatingWindowState{
		ID:          winID,
		PluginID:    pluginID,
		PluginName:  lp.info.Name,
		Kind:        kind,
		Title:       title,
		Width:       w,
		Height:      h,
		AlwaysOnTop: opts.AlwaysOnTop,
		Text:        opts.Text,
		UpdatedAt:   time.Now().UnixMilli(),
	}

	s.mu.Lock()
	if existing, exists := s.windows[winID]; exists && existing.PluginID != pluginID {
		s.mu.Unlock()
		return FloatingWindowState{}, errors.New("悬浮窗 ID 已被其他插件占用")
	}
	s.windows[winID] = state
	driver := s.floating
	cb := s.onFloatingEvent
	all := s.listFloatingLocked()
	s.mu.Unlock()

	if driver != nil {
		if err := driver.OpenOrUpdate(state); err != nil {
			return state, err
		}
	}
	if cb != nil {
		cb(all)
	}
	return state, nil
}

// CloseFloatingWindow closes an active native floating window.
func (s *Service) CloseFloatingWindow(windowID string) error {
	s.mu.Lock()
	delete(s.windows, windowID)
	driver := s.floating
	cb := s.onFloatingEvent
	all := s.listFloatingLocked()
	s.mu.Unlock()

	var err error
	if driver != nil {
		err = driver.Close(windowID)
	}
	if cb != nil {
		cb(all)
	}
	return err
}

// ListFloatingWindows returns all currently open plugin floating windows.
func (s *Service) ListFloatingWindows() []FloatingWindowState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listFloatingLocked()
}

func (s *Service) listFloatingLocked() []FloatingWindowState {
	out := make([]FloatingWindowState, 0, len(s.windows))
	for _, st := range s.windows {
		out = append(out, st)
	}
	slices.SortFunc(out, func(a, b FloatingWindowState) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// GetFloatingWindow fetches one floating window state by ID.
func (s *Service) GetFloatingWindow(windowID string) (FloatingWindowState, error) {
	s.mu.RLock()
	st, ok := s.windows[windowID]
	s.mu.RUnlock()
	if !ok {
		return FloatingWindowState{}, errors.New("悬浮窗已关闭或不存在")
	}
	return st, nil
}

// GetMusicState returns the current shared Bilibili music player state.
func (s *Service) GetMusicState() MusicState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.musicState
	cp.Queue = slices.Clone(s.musicState.Queue)
	return cp
}

// UpdateMusicState updates the shared music playlist/playing state and notifies listeners.
func (s *Service) UpdateMusicState(st MusicState, autoPlay bool) {
	for i := range st.Queue {
		if st.Queue[i].AudioURL == "" && st.Queue[i].BVID != "" {
			st.Queue[i].AudioURL = s.BiliAudioURL(st.Queue[i].BVID, st.Queue[i].CID)
		}
		if st.Queue[i].CoverURL == "" && st.Queue[i].Pic != "" {
			st.Queue[i].CoverURL = s.BiliCoverURL(st.Queue[i].Pic)
		}
	}
	s.mu.Lock()
	s.musicState = st
	cb := s.onMusicChange
	s.mu.Unlock()

	// Persist state under bili-music plugin storage if enabled.
	if b, err := json.Marshal(st); err == nil {
		_ = s.StorageSet("bili-music", "player_state_v1", string(b))
	}
	if cb != nil {
		cb(st, autoPlay)
	}
}

// BiliAudioURL builds the token-protected loopback URL for streaming a Bilibili track via native media engine.
func (s *Service) BiliAudioURL(bvid string, cid int64) string {
	if s.media == nil || bvid == "" {
		return ""
	}
	u := fmt.Sprintf("%s/media/bili/audio?bvid=%s&token=%s", s.media.BaseURL(), url.QueryEscape(bvid), url.QueryEscape(s.media.Token()))
	if cid > 0 {
		u += fmt.Sprintf("&cid=%d", cid)
	}
	return u
}

// BiliCoverURL builds the token-protected loopback URL for fetching a Bilibili cover image cleanly.
func (s *Service) BiliCoverURL(pic string) string {
	if s.media == nil || pic == "" {
		return ""
	}
	norm := strings.TrimSpace(pic)
	if strings.HasPrefix(norm, "//") {
		norm = "https:" + norm
	} else if strings.HasPrefix(norm, "http://") {
		norm = "https://" + norm[7:]
	}
	return fmt.Sprintf("%s/media/bili/cover?src=%s&token=%s", s.media.BaseURL(), url.QueryEscape(norm), url.QueryEscape(s.media.Token()))
}

// FetchImageBytes fetches an allowlisted loopback cover image into memory for native ui.DecodeImage.
func (s *Service) FetchImageBytes(imgURL string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(imgURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("invalid image url")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.directHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("image status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func (s *Service) requirePermission(pluginID, perm string) error {
	s.mu.RLock()
	lp, ok := s.plugins[pluginID]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("未知插件：%s", pluginID)
	}
	if !lp.enabled {
		return fmt.Errorf("插件「%s」已停用", lp.info.Name)
	}
	if slices.Contains(lp.info.Permissions, perm) {
		return nil
	}
	return fmt.Errorf("插件「%s」未声明权限：%s", lp.info.Name, perm)
}

func (s *Service) requireHTTPPermission(pluginID, host string) error {
	s.mu.RLock()
	lp, ok := s.plugins[pluginID]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("未知插件：%s", pluginID)
	}
	if !lp.enabled {
		return fmt.Errorf("插件「%s」已停用", lp.info.Name)
	}
	lh := strings.ToLower(host)
	for _, perm := range lp.info.Permissions {
		if !strings.HasPrefix(perm, "http:") {
			continue
		}
		allow := strings.ToLower(strings.TrimPrefix(perm, "http:"))
		if allow == "*" || lh == allow || strings.HasSuffix(lh, "."+allow) {
			return nil
		}
	}
	return fmt.Errorf("插件「%s」无权访问域名：%s", lp.info.Name, host)
}

func (s *Service) toPluginInfoLocked(lp *loadedPlugin) PluginInfo {
	return PluginInfo{
		Manifest:    lp.info,
		Enabled:     lp.enabled,
		IsBuiltin:   lp.isBuiltin,
		InstallPath: lp.dirPath,
		InstalledAt: lp.installedAt,
	}
}

func readManifestFS(fsys fs.FS) (Manifest, error) {
	b, err := fs.ReadFile(fsys, "plugin.json")
	if err != nil {
		return Manifest{}, fmt.Errorf("缺少 plugin.json：%w", err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, fmt.Errorf("plugin.json 解析失败：%w", err)
	}
	m.ID = strings.TrimSpace(m.ID)
	m.Name = strings.TrimSpace(m.Name)
	m.Main = strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(m.Main)), "/")
	if !validPluginIDRe.MatchString(m.ID) {
		return Manifest{}, fmt.Errorf("插件 id %q 格式不合法（仅允许小写字母、数字、-、_）", m.ID)
	}
	if m.Name == "" {
		return Manifest{}, errors.New("plugin.json 缺少 name")
	}
	if m.Main == "" || m.Main == "." || !strings.HasSuffix(strings.ToLower(m.Main), ".js") {
		return Manifest{}, errors.New("plugin.json 的 main 必须为 .js 入口文件（如 main.js）")
	}
	if _, err := fs.Stat(fsys, m.Main); err != nil {
		return Manifest{}, fmt.Errorf("插件入口文件 %s 不存在", m.Main)
	}
	if len(m.Features) == 0 {
		return Manifest{}, errors.New("plugin.json 至少需要声明一个 features 触发项")
	}
	return m, nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}
