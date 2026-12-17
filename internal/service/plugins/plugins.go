package plugins

import (
	"bytes"
	"context"
	"database/sql"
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

	"github.com/egoist/mygo"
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

// Manifest is the Grade 1 plugin.json schema.
type Manifest struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	Description string    `json:"description"`
	Logo        string    `json:"logo,omitempty"`
	Main        string    `json:"main"`
	Permissions []string  `json:"permissions,omitempty"`
	Features    []Feature `json:"features"`
}

// PluginInfo is the DTO returned to the frontend Plugin Manager & Command Palette.
type PluginInfo struct {
	Manifest    Manifest `json:"manifest"`
	Enabled     bool     `json:"enabled"`
	IsBuiltin   bool     `json:"isBuiltin"`
	InstallPath string   `json:"installPath"`
	MainURL     string   `json:"mainUrl"`
	LogoURL     string   `json:"logoUrl,omitempty"`
	InstalledAt int64    `json:"installedAt"`
}

// CommandMatch represents a plugin feature matched from the unified launcher search bar.
type CommandMatch struct {
	PluginID    string `json:"pluginId"`
	PluginName  string `json:"pluginName"`
	LogoURL     string `json:"logoUrl,omitempty"`
	FeatureCode string `json:"featureCode"`
	Explain     string `json:"explain"`
	MatchedCmd  string `json:"matchedCmd"`
	Score       int    `json:"score"`
}

// HTTPRequest describes a proxied CORS-free request made by a plugin via utools.httpRequest.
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

// FloatingWindowOptions configures a plugin-spawned floating window.
type FloatingWindowOptions struct {
	ID          string `json:"id"`
	Entry       string `json:"entry"`
	Title       string `json:"title,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	AlwaysOnTop bool   `json:"alwaysOnTop,omitempty"`
	Data        any    `json:"data,omitempty"`
}

// FloatingWindowState describes a currently open plugin floating window.
type FloatingWindowState struct {
	ID          string `json:"id"`
	PluginID    string `json:"pluginId"`
	PluginName  string `json:"pluginName"`
	Title       string `json:"title"`
	Entry       string `json:"entry"`
	EntryURL    string `json:"entryUrl"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	AlwaysOnTop bool   `json:"alwaysOnTop"`
	Data        any    `json:"data,omitempty"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// WindowMessage is queued for cross-window plugin messaging (main plugin <-> floating window).
type WindowMessage struct {
	Seq      int64  `json:"seq"`
	TargetID string `json:"targetId"`
	Event    string `json:"event"`
	Payload  any    `json:"payload"`
}

// FloatingDriver abstracts native desktop floating windows (MyGo) vs browser preview overlay.
type FloatingDriver interface {
	OpenOrUpdate(state FloatingWindowState) error
	Resize(windowID string, width, height int) error
	Close(windowID string) error
}

type loadedPlugin struct {
	info Manifest
	// Exactly one of dirPath (disk) or embedFS (embedded builtin) is set.
	dirPath     string
	embedFS     fs.FS
	enabled     bool
	isBuiltin   bool
	installedAt int64
}

// Service manages uTools-compatible JS plugin discovery, sandboxing, permissions, KV storage,
// proxied HTTP requests, and native floating windows.
type Service struct {
	mu           sync.RWMutex
	store        *store.Store
	media        *media.Server
	todoSvc      *todo.Service
	floating     FloatingDriver
	pluginsDir   string
	builtinFS    fs.FS
	plugins      map[string]*loadedPlugin
	windows      map[string]FloatingWindowState
	msgSeq       int64
	messages     []WindowMessage
	directHTTP   *http.Client
	proxyHTTP    *http.Client
	biliProxy    *biliMediaProxy
}

// Options configures Plugins Service.
type Options struct {
	BuiltinFS fs.FS
	Floating  FloatingDriver
}

var validPluginIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9\-_]{1,48}$`)

// New initializes the JS plugin engine, loads builtin & user-installed plugins, and mounts
// token-protected static & SDK routes on mediaSrv.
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
		windows:    make(map[string]FloatingWindowState),
		directHTTP: netutil.DirectClient(15 * time.Second),
		proxyHTTP:  netutil.SystemProxyClient(15 * time.Second),
		biliProxy:  newBiliMediaProxy(),
	}

	if mediaSrv != nil {
		mediaSrv.HandleTokenized("/plugin-sdk.js", s.handleSDKJS)
		mediaSrv.HandleTokenized("/plugins/", s.handlePluginAsset)
		mediaSrv.HandleTokenized("/media/bili/audio", s.biliProxy.handleAudio)
		mediaSrv.HandleTokenized("/media/bili/cover", s.biliProxy.handleCover)
	}

	if err := s.Reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// Reload rescans builtin and user-installed plugin directories cleanly.
func (s *Service) Reload() error {
	loaded := make(map[string]*loadedPlugin)

	// Load persisted enable/disable states.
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

	// 1. Load embedded first-party builtin plugins.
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

	// 2. Load user-installed external plugins from ~/.mybox/plugins/.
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
			// Do not let user directory silently override a builtin ID unless removed.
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
		return strings.Compare(strings.ToLower(a.Manifest.Name), strings.ToLower(b.Manifest.Name))
	})
	return out
}

// SearchCommands matches enabled plugin features against launcher search input (including Pinyin).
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
		info := s.toPluginInfoLocked(lp)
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
					LogoURL:     info.LogoURL,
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

// InstallFromDir validates a local JS plugin directory containing plugin.json and copies it into ~/.mybox/plugins/.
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
		return PluginInfo{}, fmt.Errorf("插件 ID「%s」与内置插件冲突，请更换 ID", manifest.ID)
	}
	s.mu.RUnlock()

	dstDir := filepath.Join(s.pluginsDir, manifest.ID)
	_ = os.RemoveAll(dstDir)
	if err := copyDir(abs, dstDir); err != nil {
		return PluginInfo{}, fmt.Errorf("安装插件文件失败：%w", err)
	}
	if err := s.Reload(); err != nil {
		return PluginInfo{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	lp, ok := s.plugins[manifest.ID]
	if !ok {
		return PluginInfo{}, errors.New("插件安装后未能加载")
	}
	return s.toPluginInfoLocked(lp), nil
}

// SetEnabled enables or disables a plugin and persists state.
func (s *Service) SetEnabled(pluginID string, enabled bool) (PluginInfo, error) {
	s.mu.Lock()
	lp, ok := s.plugins[pluginID]
	if !ok {
		s.mu.Unlock()
		return PluginInfo{}, errors.New("未找到指定插件")
	}
	lp.enabled = enabled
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
		return errors.New("内置插件不可卸载，可点击停用开关暂时关闭")
	}
	dir := lp.dirPath
	delete(s.plugins, pluginID)
	s.mu.Unlock()

	s.closePluginFloatingWindows(pluginID)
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
	s.mu.Unlock()
	if s.floating != nil {
		for _, wid := range toClose {
			_ = s.floating.Close(wid)
		}
	}
}

// StorageGet reads a namespaced KV value for pluginID.
func (s *Service) StorageGet(pluginID, key string) (string, error) {
	if err := s.requirePermission(pluginID, "storage"); err != nil {
		return "", err
	}
	var val string
	err := s.store.DB().QueryRow(`SELECT value FROM plugin_kv WHERE plugin_id = ? AND key = ?`, pluginID, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}

// StorageSet writes a namespaced KV value for pluginID.
func (s *Service) StorageSet(pluginID, key, value string) error {
	if err := s.requirePermission(pluginID, "storage"); err != nil {
		return err
	}
	if strings.TrimSpace(key) == "" {
		return errors.New("storage key 不能为空")
	}
	_, err := s.store.DB().Exec(`
INSERT INTO plugin_kv(plugin_id, key, value, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(plugin_id, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		pluginID, key, value, time.Now().Unix())
	return err
}

// StorageRemove deletes one key from pluginID's KV namespace.
func (s *Service) StorageRemove(pluginID, key string) error {
	if err := s.requirePermission(pluginID, "storage"); err != nil {
		return err
	}
	_, err := s.store.DB().Exec(`DELETE FROM plugin_kv WHERE plugin_id = ? AND key = ?`, pluginID, key)
	return err
}

// PluginHTTPRequest performs a CORS-free HTTP request on behalf of pluginID after verifying domain permissions.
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
	// Re-validate every redirect hop against the plugin's declared HTTP domain allowlist (prevents redirect SSRF).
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
	return s.todoSvc.QuickAdd(req)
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

// CreateFloatingWindow opens or updates a floating window owned by pluginID.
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
	entry := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(opts.Entry)), "/")
	if entry == "" || entry == "." {
		entry = lp.info.Main
	}
	w := opts.Width
	if w < 220 {
		w = 340
	}
	h := opts.Height
	if h < 80 {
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
		Title:       title,
		Entry:       entry,
		EntryURL:    s.pluginAssetURL(pluginID, entry),
		Width:       w,
		Height:      h,
		AlwaysOnTop: opts.AlwaysOnTop,
		Data:        opts.Data,
		UpdatedAt:   time.Now().UnixMilli(),
	}

	s.mu.Lock()
	if existing, exists := s.windows[winID]; exists && existing.PluginID != pluginID {
		s.mu.Unlock()
		return FloatingWindowState{}, errors.New("悬浮窗 ID 已被其他插件占用")
	}
	s.windows[winID] = state
	s.mu.Unlock()

	if s.floating != nil {
		if err := s.floating.OpenOrUpdate(state); err != nil {
			return state, err
		}
	}
	return state, nil
}

// ResizeFloatingWindow dynamically resizes an active plugin floating window.
func (s *Service) ResizeFloatingWindow(windowID string, width, height int) (FloatingWindowState, error) {
	s.mu.Lock()
	st, ok := s.windows[windowID]
	if !ok {
		s.mu.Unlock()
		return FloatingWindowState{}, errors.New("未找到指定悬浮窗")
	}
	st.Width = max(220, min(width, 960))
	st.Height = max(80, min(height, 800))
	st.UpdatedAt = time.Now().UnixMilli()
	s.windows[windowID] = st
	s.mu.Unlock()

	if s.floating != nil {
		_ = s.floating.Resize(windowID, st.Width, st.Height)
	}
	return st, nil
}

// CloseFloatingWindow closes an active plugin floating window.
func (s *Service) CloseFloatingWindow(windowID string) error {
	s.mu.Lock()
	delete(s.windows, windowID)
	s.mu.Unlock()
	if s.floating != nil {
		return s.floating.Close(windowID)
	}
	return nil
}

// ListFloatingWindows returns all currently open plugin floating windows.
func (s *Service) ListFloatingWindows() []FloatingWindowState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]FloatingWindowState, 0, len(s.windows))
	for _, st := range s.windows {
		out = append(out, st)
	}
	slices.SortFunc(out, func(a, b FloatingWindowState) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// GetFloatingWindow fetches one floating window state by ID (used by /floating/:id route).
func (s *Service) GetFloatingWindow(windowID string) (FloatingWindowState, error) {
	s.mu.RLock()
	st, ok := s.windows[windowID]
	s.mu.RUnlock()
	if !ok {
		return FloatingWindowState{}, errors.New("悬浮窗已关闭或不存在")
	}
	return st, nil
}

// PostWindowMessage publishes an event payload to targetID (e.g. a floating window ID or plugin main ID).
func (s *Service) PostWindowMessage(targetID, event string, payload any) WindowMessage {
	s.mu.Lock()
	s.msgSeq++
	msg := WindowMessage{
		Seq:      s.msgSeq,
		TargetID: targetID,
		Event:    event,
		Payload:  payload,
	}
	s.messages = append(s.messages, msg)
	if len(s.messages) > 200 {
		s.messages = s.messages[len(s.messages)-200:]
	}
	s.mu.Unlock()
	return msg
}

// PollWindowMessages retrieves messages addressed to targetID with seq > afterSeq.
func (s *Service) PollWindowMessages(targetID string, afterSeq int64) []WindowMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]WindowMessage, 0)
	for _, m := range s.messages {
		if m.TargetID == targetID && m.Seq > afterSeq {
			out = append(out, m)
		}
	}
	return out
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
	info := PluginInfo{
		Manifest:    lp.info,
		Enabled:     lp.enabled,
		IsBuiltin:   lp.isBuiltin,
		InstallPath: lp.dirPath,
		MainURL:     s.pluginAssetURL(lp.info.ID, lp.info.Main),
		InstalledAt: lp.installedAt,
	}
	if lp.info.Logo != "" {
		info.LogoURL = s.pluginAssetURL(lp.info.ID, lp.info.Logo)
	}
	return info
}

func (s *Service) pluginAssetURL(pluginID, relPath string) string {
	if s.media == nil {
		return ""
	}
	cleanRel := strings.TrimPrefix(path.Clean("/"+relPath), "/")
	return fmt.Sprintf("%s/plugins/%s/%s?token=%s", s.media.BaseURL(), pluginID, cleanRel, s.media.Token())
}

func (s *Service) handleSDKJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(pluginSDKScript))
}

func (s *Service) handlePluginAsset(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/plugins/")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		http.NotFound(w, r)
		return
	}
	pluginID := parts[0]
	rel := path.Clean("/" + parts[1])
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" || strings.HasPrefix(rel, "..") || strings.Contains(rel, "../") {
		http.NotFound(w, r)
		return
	}

	s.mu.RLock()
	lp, ok := s.plugins[pluginID]
	s.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}

	var fsys fs.FS
	if lp.embedFS != nil {
		fsys = lp.embedFS
	} else {
		fsys = os.DirFS(lp.dirPath)
	}

	raw, err := fs.ReadFile(fsys, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	ext := strings.ToLower(path.Ext(rel))
	switch ext {
	case ".html", ".htm":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		sdkTag := fmt.Sprintf(`<script src="/plugin-sdk.js?token=%s"></script>`, s.media.Token())
		injected := injectSDKTag(raw, sdkTag)
		_, _ = w.Write(injected)
		return
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	_, _ = w.Write(raw)
}

func injectSDKTag(htmlBytes []byte, tag string) []byte {
	lower := bytes.ToLower(htmlBytes)
	if idx := bytes.Index(lower, []byte("<head>")); idx >= 0 {
		pos := idx + len("<head>")
		out := make([]byte, 0, len(htmlBytes)+len(tag)+1)
		out = append(out, htmlBytes[:pos]...)
		out = append(out, '\n')
		out = append(out, tag...)
		out = append(out, htmlBytes[pos:]...)
		return out
	}
	return append([]byte(tag+"\n"), htmlBytes...)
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
	if m.Main == "" || m.Main == "." {
		return Manifest{}, errors.New("plugin.json 缺少 main 入口页面")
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

// MyGoFloatingDriver creates native frameless, always-on-top, rounded MyGo floating windows
// pointing to the trusted /floating/<id> shell (preserving --app-region: drag + resize while
// isolating plugin code inside an iframe).
type MyGoFloatingDriver struct {
	mu      sync.Mutex
	devURL  string
	windows map[string]*mygo.Window
}

// NewMyGoFloatingDriver constructs a desktop floating window manager.
func NewMyGoFloatingDriver(devURL string) *MyGoFloatingDriver {
	return &MyGoFloatingDriver{
		devURL:  strings.TrimRight(devURL, "/"),
		windows: make(map[string]*mygo.Window),
	}
}

func (d *MyGoFloatingDriver) OpenOrUpdate(st FloatingWindowState) error {
	d.mu.Lock()
	if existing, ok := d.windows[st.ID]; ok && existing != nil {
		existing.SetSize(st.Width, st.Height)
		existing.SetAlwaysOnTop(st.AlwaysOnTop)
		existing.Show()
		existing.Focus()
		d.mu.Unlock()
		return nil
	}
	d.mu.Unlock()

	targetURL := "/floating/" + url.PathEscape(st.ID)
	if d.devURL != "" {
		targetURL = d.devURL + targetURL
	}

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:        st.Title,
		URL:          targetURL,
		Width:        st.Width,
		Height:       st.Height,
		Frameless:    true,
		Transparent:  true,
		AlwaysOnTop:  st.AlwaysOnTop,
		Vibrancy:     mygo.VibrancyGlass,
		CornerRadius: 14,
		SkipTaskbar:  true,
	})
	win.OnClose(func(*mygo.CloseEvent) {
		d.mu.Lock()
		delete(d.windows, st.ID)
		d.mu.Unlock()
	})

	d.mu.Lock()
	d.windows[st.ID] = win
	d.mu.Unlock()
	return nil
}

func (d *MyGoFloatingDriver) Resize(windowID string, width, height int) error {
	d.mu.Lock()
	win := d.windows[windowID]
	d.mu.Unlock()
	if win != nil {
		win.SetSize(width, height)
	}
	return nil
}

func (d *MyGoFloatingDriver) Close(windowID string) error {
	d.mu.Lock()
	win := d.windows[windowID]
	delete(d.windows, windowID)
	d.mu.Unlock()
	if win != nil {
		win.Close()
	}
	return nil
}

// pluginSDKScript is injected into plugin HTML pages, providing a clean uTools-compatible
// window.utools & window.mybox API over postMessage to the trusted MyBox host shell.
const pluginSDKScript = `(function () {
  if (window.utools) return;
  let seq = 0;
  const pending = new Map();
  let enterCb = null;
  let outCb = null;
  let subInputCb = null;
  let msgCb = null;
  let initialEnter = null;

  function invoke(action, payload) {
    return new Promise((resolve, reject) => {
      const id = 'sdk_' + (++seq);
      pending.set(id, { resolve, reject });
      window.parent.postMessage({ __myboxPluginSDK: true, id, action, payload }, '*');
    });
  }

  window.addEventListener('message', (ev) => {
    const data = ev.data;
    if (!data || !data.__myboxHostEvent) return;
    if (data.type === 'response') {
      const p = pending.get(data.id);
      if (!p) return;
      pending.delete(data.id);
      if (data.error) p.reject(new Error(data.error));
      else p.resolve(data.result);
      return;
    }
    if (data.type === 'plugin-enter') {
      initialEnter = data.payload;
      if (enterCb) enterCb(data.payload);
      return;
    }
    if (data.type === 'plugin-out') {
      if (outCb) outCb();
      return;
    }
    if (data.type === 'sub-input-change') {
      if (subInputCb) subInputCb({ text: data.payload?.text ?? '' });
      return;
    }
    if (data.type === 'window-message') {
      if (msgCb) msgCb(data.payload?.event, data.payload?.payload);
      return;
    }
    if (data.type === 'theme-change') {
      document.documentElement.dataset.theme = data.payload?.theme || 'light';
    }
  });

  const pageParams = new URLSearchParams(window.location.search || '');
  const api = {
    mediaBaseUrl: window.location.origin,
    mediaToken: pageParams.get('token') || '',
    onPluginEnter(cb) {
      enterCb = cb;
      if (initialEnter) cb(initialEnter);
    },
    onPluginOut(cb) { outCb = cb; },
    setSubInput(cb, placeholder) {
      subInputCb = cb;
      return invoke('setSubInput', { placeholder: placeholder || '' });
    },
    removeSubInput() {
      subInputCb = null;
      return invoke('removeSubInput', {});
    },
    hideMainWindow() { return invoke('hideMainWindow', {}); },
    showMainWindow() { return invoke('showMainWindow', {}); },
    copyText(text) { return invoke('copyText', { text: String(text ?? '') }); },
    shellOpenExternal(url) { return invoke('shellOpenExternal', { url }); },
    addTodo(req) { return invoke('addTodo', req); },
    httpRequest(req) { return invoke('httpRequest', req); },
    createFloatingWindow(opts) { return invoke('createFloatingWindow', opts); },
    resizeFloatingWindow(id, width, height) { return invoke('resizeFloatingWindow', { id, width, height }); },
    closeFloatingWindow(id) { return invoke('closeFloatingWindow', { id }); },
    postToWindow(targetId, event, payload) { return invoke('postToWindow', { targetId, event, payload }); },
    onWindowMessage(cb) { msgCb = cb; },
    dbStorage: {
      getItem(key) { return invoke('storageGet', { key }); },
      setItem(key, value) { return invoke('storageSet', { key, value: typeof value === 'string' ? value : JSON.stringify(value) }); },
      removeItem(key) { return invoke('storageRemove', { key }); },
    },
  };

  window.utools = api;
  window.mybox = api;
  window.parent.postMessage({ __myboxPluginSDK: true, action: 'ready' }, '*');
})();`
