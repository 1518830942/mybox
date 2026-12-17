package devbridge

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/local/mybox/internal/desktop"
	"github.com/local/mybox/internal/service/apps"
	"github.com/local/mybox/internal/service/favorites"
	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/settings"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/service/vault"
)

// Server exposes the exact same Go service methods over local HTTP JSON-RPC
// for browser-based development & automated UI verification (--web-dev mode).
type Server struct {
	settings   *settings.Service
	apps       *apps.Service
	filesearch *filesearch.Service
	vault      *vault.Service
	todo       *todo.Service
	favorites  *favorites.Service
	plugins    *plugins.Service
	window     *desktop.WindowService
	distFS     fs.FS
}

// New creates a devbridge HTTP handler.
func New(
	settingsSvc *settings.Service,
	appsSvc *apps.Service,
	fileSvc *filesearch.Service,
	vaultSvc *vault.Service,
	todoSvc *todo.Service,
	favSvc *favorites.Service,
	pluginSvc *plugins.Service,
	winSvc *desktop.WindowService,
	distFS fs.FS,
) *Server {
	return &Server{
		settings:   settingsSvc,
		apps:       appsSvc,
		filesearch: fileSvc,
		vault:      vaultSvc,
		todo:       todoSvc,
		favorites:  favSvc,
		plugins:    pluginSvc,
		window:     winSvc,
		distFS:     distFS,
	}
}

type rpcRequest struct {
	Args []json.RawMessage `json:"args"`
}

type rpcResponse struct {
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

// Handler returns the HTTP handler serving /api/rpc/* and optional static SPA files.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/rpc/", s.handleRPC)

	if s.distFS != nil {
		fileSrv := http.FileServer(http.FS(s.distFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/")
			if path == "" {
				path = "index.html"
			}
			if _, err := fs.Stat(s.distFS, path); err != nil {
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/"
				fileSrv.ServeHTTP(w, r2)
				return
			}
			fileSrv.ServeHTTP(w, r)
		})
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, rpcResponse{Error: "method not allowed"})
		return
	}
	method := strings.TrimPrefix(r.URL.Path, "/api/rpc/")
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResponse{Error: "invalid json body"})
		return
	}

	data, err := s.dispatch(method, req.Args)
	if err != nil {
		writeJSON(w, http.StatusOK, rpcResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rpcResponse{Data: data})
}

func (s *Server) dispatch(method string, args []json.RawMessage) (any, error) {
	switch method {
	case "SettingsService.Get":
		return s.settings.Get(), nil
	case "SettingsService.UpdateShortcut":
		var sc string
		if err := decodeArg(args, 0, &sc); err != nil {
			return nil, err
		}
		return s.settings.UpdateShortcut(sc)
	case "SettingsService.UpdateTheme":
		var theme string
		if err := decodeArg(args, 0, &theme); err != nil {
			return nil, err
		}
		return s.settings.UpdateTheme(theme)
	case "SettingsService.UpdateHideOnBlur":
		var enabled bool
		if err := decodeArg(args, 0, &enabled); err != nil {
			return nil, err
		}
		return s.settings.UpdateHideOnBlur(enabled)

	case "AppService.Search":
		var q string
		limit := 30
		_ = decodeArg(args, 0, &q)
		if len(args) > 1 {
			_ = decodeArg(args, 1, &limit)
		}
		return s.apps.Search(q, limit)
	case "AppService.Refresh":
		return s.apps.Refresh()
	case "AppService.Launch":
		var appPath string
		if err := decodeArg(args, 0, &appPath); err != nil {
			return nil, err
		}
		return nil, s.apps.Launch(appPath)

	case "FileSearchService.Search":
		var req filesearch.SearchQuery
		if len(args) > 0 {
			if err := decodeArg(args, 0, &req); err != nil {
				return nil, err
			}
		}
		return s.filesearch.Search(req), nil
	case "FileSearchService.GetStats":
		return s.filesearch.GetStats(), nil
	case "FileSearchService.AddRoot":
		var dirPath string
		if err := decodeArg(args, 0, &dirPath); err != nil {
			return nil, err
		}
		return s.filesearch.AddRoot(dirPath)
	case "FileSearchService.RemoveRoot":
		var rootID string
		if err := decodeArg(args, 0, &rootID); err != nil {
			return nil, err
		}
		return s.filesearch.RemoveRoot(rootID)
	case "FileSearchService.UpdateExcludes":
		var excludes []string
		if err := decodeArg(args, 0, &excludes); err != nil {
			return nil, err
		}
		return s.filesearch.UpdateExcludes(excludes)
	case "FileSearchService.RebuildIndex":
		if err := s.filesearch.RebuildIndex(); err != nil {
			return nil, err
		}
		return s.filesearch.GetStats(), nil
	case "FileSearchService.OpenFile":
		var p string
		if err := decodeArg(args, 0, &p); err != nil {
			return nil, err
		}
		return nil, s.filesearch.OpenFile(p)
	case "FileSearchService.RevealFile":
		var p string
		if err := decodeArg(args, 0, &p); err != nil {
			return nil, err
		}
		return nil, s.filesearch.RevealFile(p)

	case "VaultService.ScanBaseDir":
		var baseDir string
		if err := decodeArg(args, 0, &baseDir); err != nil {
			return nil, err
		}
		return s.vault.ScanBaseDir(baseDir)
	case "VaultService.AddProject":
		var dept, proj, dirPath string
		if err := decodeArg(args, 0, &dept); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &proj); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 2, &dirPath); err != nil {
			return nil, err
		}
		return s.vault.AddProject(dept, proj, dirPath)
	case "VaultService.RemoveProject":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return nil, s.vault.RemoveProject(id)
	case "VaultService.ListProjects":
		return s.vault.ListProjects()
	case "VaultService.SyncProject":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return s.vault.SyncProject(id)
	case "VaultService.SuggestVersion":
		var projID, srcPath string
		_ = decodeArg(args, 0, &projID)
		if err := decodeArg(args, 1, &srcPath); err != nil {
			return nil, err
		}
		return s.vault.SuggestVersion(projID, srcPath)
	case "VaultService.FileIn":
		var req vault.FileInRequest
		if err := decodeArg(args, 0, &req); err != nil {
			return nil, err
		}
		return s.vault.FileIn(req)
	case "VaultService.SetActiveVersion":
		var docID, verID string
		if err := decodeArg(args, 0, &docID); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &verID); err != nil {
			return nil, err
		}
		return s.vault.SetActiveVersion(docID, verID)
	case "VaultService.ListDocs":
		var projID, q string
		if len(args) > 0 {
			_ = decodeArg(args, 0, &projID)
		}
		if len(args) > 1 {
			_ = decodeArg(args, 1, &q)
		}
		return s.vault.ListDocs(projID, q)
	case "VaultService.OpenVersion":
		var verID string
		if err := decodeArg(args, 0, &verID); err != nil {
			return nil, err
		}
		return nil, s.vault.OpenVersion(verID)
	case "VaultService.RevealVersion":
		var verID string
		if err := decodeArg(args, 0, &verID); err != nil {
			return nil, err
		}
		return nil, s.vault.RevealVersion(verID)

	case "TodoService.QuickAdd":
		var req todo.QuickAddRequest
		if err := decodeArg(args, 0, &req); err != nil {
			return nil, err
		}
		return s.todo.QuickAdd(req)
	case "TodoService.QuickAddFromClipboard":
		return s.todo.QuickAddFromClipboard()
	case "TodoService.List":
		filter := "all"
		var q string
		if len(args) > 0 {
			_ = decodeArg(args, 0, &filter)
		}
		if len(args) > 1 {
			_ = decodeArg(args, 1, &q)
		}
		return s.todo.List(filter, q)
	case "TodoService.ToggleStatus":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return s.todo.ToggleStatus(id)
	case "TodoService.AddAttachment":
		var todoID string
		var input todo.AttachmentInput
		if err := decodeArg(args, 0, &todoID); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &input); err != nil {
			return nil, err
		}
		return s.todo.AddAttachment(todoID, input)
	case "TodoService.RemoveAttachment":
		var attID string
		if err := decodeArg(args, 0, &attID); err != nil {
			return nil, err
		}
		return nil, s.todo.RemoveAttachment(attID)
	case "TodoService.Delete":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return nil, s.todo.Delete(id)
	case "TodoService.OpenAttachment":
		var attID string
		if err := decodeArg(args, 0, &attID); err != nil {
			return nil, err
		}
		return nil, s.todo.OpenAttachment(attID)
	case "TodoService.RevealAttachment":
		var attID string
		if err := decodeArg(args, 0, &attID); err != nil {
			return nil, err
		}
		return nil, s.todo.RevealAttachment(attID)

	case "FavoritesService.OpenScanner":
		var plat string
		if err := decodeArg(args, 0, &plat); err != nil {
			return nil, err
		}
		return nil, s.favorites.OpenScanner(plat)
	case "FavoritesService.ScanActiveWindow":
		var plat string
		if err := decodeArg(args, 0, &plat); err != nil {
			return nil, err
		}
		return s.favorites.ScanActiveWindow(plat)
	case "FavoritesService.ImportTextOrLinks":
		var rawText string
		if err := decodeArg(args, 0, &rawText); err != nil {
			return nil, err
		}
		return s.favorites.ImportTextOrLinks(rawText)
	case "FavoritesService.ImportBookmarkHTML":
		var htmlOrPath string
		onlyCN := true
		if err := decodeArg(args, 0, &htmlOrPath); err != nil {
			return nil, err
		}
		if len(args) > 1 {
			_ = decodeArg(args, 1, &onlyCN)
		}
		return s.favorites.ImportBookmarkHTML(htmlOrPath, onlyCN)
	case "FavoritesService.List":
		var f favorites.ListFilter
		if len(args) > 0 {
			_ = decodeArg(args, 0, &f)
		}
		return s.favorites.List(f)
	case "FavoritesService.MarkStatus":
		var id, status string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &status); err != nil {
			return nil, err
		}
		return s.favorites.MarkStatus(id, status)
	case "FavoritesService.SendToTodo":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return s.favorites.SendToTodo(id)
	case "FavoritesService.OpenURL":
		var rawURL string
		if err := decodeArg(args, 0, &rawURL); err != nil {
			return nil, err
		}
		return nil, s.favorites.OpenURL(rawURL)
	case "FavoritesService.Delete":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return nil, s.favorites.Delete(id)

	case "PluginService.List":
		return s.plugins.List(), nil
	case "PluginService.Reload":
		if err := s.plugins.Reload(); err != nil {
			return nil, err
		}
		return s.plugins.List(), nil
	case "PluginService.SearchCommands":
		var q string
		if len(args) > 0 {
			_ = decodeArg(args, 0, &q)
		}
		return s.plugins.SearchCommands(q), nil
	case "PluginService.InstallFromDir":
		var srcDir string
		if err := decodeArg(args, 0, &srcDir); err != nil {
			return nil, err
		}
		return s.plugins.InstallFromDir(srcDir)
	case "PluginService.SetEnabled":
		var id string
		var en bool
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &en); err != nil {
			return nil, err
		}
		return s.plugins.SetEnabled(id, en)
	case "PluginService.Uninstall":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return nil, s.plugins.Uninstall(id)
	case "PluginService.StorageGet":
		var pid, key string
		if err := decodeArg(args, 0, &pid); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &key); err != nil {
			return nil, err
		}
		return s.plugins.StorageGet(pid, key)
	case "PluginService.StorageSet":
		var pid, key, val string
		if err := decodeArg(args, 0, &pid); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &key); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 2, &val); err != nil {
			return nil, err
		}
		return nil, s.plugins.StorageSet(pid, key, val)
	case "PluginService.StorageRemove":
		var pid, key string
		if err := decodeArg(args, 0, &pid); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &key); err != nil {
			return nil, err
		}
		return nil, s.plugins.StorageRemove(pid, key)
	case "PluginService.PluginHTTPRequest":
		var pid string
		var req plugins.HTTPRequest
		if err := decodeArg(args, 0, &pid); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &req); err != nil {
			return nil, err
		}
		return s.plugins.PluginHTTPRequest(pid, req)
	case "PluginService.PluginAddTodo":
		var pid string
		var req todo.QuickAddRequest
		if err := decodeArg(args, 0, &pid); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &req); err != nil {
			return nil, err
		}
		return s.plugins.PluginAddTodo(pid, req)
	case "PluginService.OpenExternalURL":
		var rawURL string
		if err := decodeArg(args, 0, &rawURL); err != nil {
			return nil, err
		}
		return nil, s.plugins.OpenExternalURL(rawURL)
	case "PluginService.CreateFloatingWindow":
		var pid string
		var opts plugins.FloatingWindowOptions
		if err := decodeArg(args, 0, &pid); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &opts); err != nil {
			return nil, err
		}
		return s.plugins.CreateFloatingWindow(pid, opts)
	case "PluginService.ResizeFloatingWindow":
		var winID string
		var w, h int
		if err := decodeArg(args, 0, &winID); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &w); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 2, &h); err != nil {
			return nil, err
		}
		return s.plugins.ResizeFloatingWindow(winID, w, h)
	case "PluginService.CloseFloatingWindow":
		var winID string
		if err := decodeArg(args, 0, &winID); err != nil {
			return nil, err
		}
		return nil, s.plugins.CloseFloatingWindow(winID)
	case "PluginService.ListFloatingWindows":
		return s.plugins.ListFloatingWindows(), nil
	case "PluginService.GetFloatingWindow":
		var winID string
		if err := decodeArg(args, 0, &winID); err != nil {
			return nil, err
		}
		return s.plugins.GetFloatingWindow(winID)
	case "PluginService.PostWindowMessage":
		var targetID, event string
		var payload any
		if err := decodeArg(args, 0, &targetID); err != nil {
			return nil, err
		}
		if err := decodeArg(args, 1, &event); err != nil {
			return nil, err
		}
		if len(args) > 2 {
			_ = decodeArg(args, 2, &payload)
		}
		return s.plugins.PostWindowMessage(targetID, event, payload), nil
	case "PluginService.PollWindowMessages":
		var targetID string
		var afterSeq int64
		if err := decodeArg(args, 0, &targetID); err != nil {
			return nil, err
		}
		if len(args) > 1 {
			_ = decodeArg(args, 1, &afterSeq)
		}
		return s.plugins.PollWindowMessages(targetID, afterSeq), nil

	case "WindowService.Hide":
		s.window.Hide()
		return nil, nil
	case "WindowService.SetPinned":
		var pinned bool
		if err := decodeArg(args, 0, &pinned); err != nil {
			return nil, err
		}
		return s.window.SetPinned(pinned), nil
	case "WindowService.GetState":
		return s.window.GetState(), nil

	default:
		return nil, fmt.Errorf("unknown rpc method: %s", method)
	}
}

func decodeArg(args []json.RawMessage, idx int, dst any) error {
	if idx >= len(args) {
		return fmt.Errorf("missing argument %d", idx)
	}
	return json.Unmarshal(args[idx], dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
