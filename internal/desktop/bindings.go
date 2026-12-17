package desktop

import (
	"github.com/egoist/mygo"
	"github.com/local/mybox/internal/service/apps"
	"github.com/local/mybox/internal/service/favorites"
	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/settings"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/service/vault"
)

// BindAll registers explicit, JSON-safe IPC facades for every MyBox service so
// internal Go callbacks/lifecycle hooks are never exposed to the frontend WebView.
func BindAll(
	settingsSvc *settings.Service,
	appsSvc *apps.Service,
	fileSvc *filesearch.Service,
	vaultSvc *vault.Service,
	todoSvc *todo.Service,
	favSvc *favorites.Service,
	pluginSvc *plugins.Service,
	winSvc *WindowService,
) {
	mygo.BindAs("SettingsService", &SettingsFacade{s: settingsSvc})
	mygo.BindAs("AppService", &AppFacade{s: appsSvc})
	mygo.BindAs("FileSearchService", &FileSearchFacade{s: fileSvc})
	mygo.BindAs("VaultService", &VaultFacade{s: vaultSvc})
	mygo.BindAs("TodoService", &TodoFacade{s: todoSvc})
	mygo.BindAs("FavoritesService", &FavoritesFacade{s: favSvc})
	mygo.BindAs("PluginService", &PluginFacade{s: pluginSvc})
	mygo.BindAs("WindowService", winSvc)
}

type SettingsFacade struct{ s *settings.Service }

func (f *SettingsFacade) Get() settings.View                                    { return f.s.Get() }
func (f *SettingsFacade) UpdateShortcut(shortcut string) (settings.View, error) { return f.s.UpdateShortcut(shortcut) }
func (f *SettingsFacade) UpdateTheme(theme string) (settings.View, error)       { return f.s.UpdateTheme(theme) }
func (f *SettingsFacade) UpdateHideOnBlur(enabled bool) (settings.View, error)  { return f.s.UpdateHideOnBlur(enabled) }

type AppFacade struct{ s *apps.Service }

func (f *AppFacade) Search(query string, limit int) ([]apps.AppItem, error) { return f.s.Search(query, limit) }
func (f *AppFacade) Refresh() (int, error)                                  { return f.s.Refresh() }
func (f *AppFacade) Launch(appPath string) error                            { return f.s.Launch(appPath) }

type FileSearchFacade struct{ s *filesearch.Service }

func (f *FileSearchFacade) Search(req filesearch.SearchQuery) filesearch.SearchResult { return f.s.Search(req) }
func (f *FileSearchFacade) GetStats() filesearch.IndexStats                           { return f.s.GetStats() }
func (f *FileSearchFacade) AddRoot(dirPath string) (filesearch.IndexStats, error)     { return f.s.AddRoot(dirPath) }
func (f *FileSearchFacade) RemoveRoot(rootID string) (filesearch.IndexStats, error)   { return f.s.RemoveRoot(rootID) }
func (f *FileSearchFacade) UpdateExcludes(excludes []string) (filesearch.IndexStats, error) {
	return f.s.UpdateExcludes(excludes)
}
func (f *FileSearchFacade) RebuildIndex() (filesearch.IndexStats, error) {
	if err := f.s.RebuildIndex(); err != nil {
		return f.s.GetStats(), err
	}
	return f.s.GetStats(), nil
}
func (f *FileSearchFacade) OpenFile(targetPath string) error   { return f.s.OpenFile(targetPath) }
func (f *FileSearchFacade) RevealFile(targetPath string) error { return f.s.RevealFile(targetPath) }

type VaultFacade struct{ s *vault.Service }

func (f *VaultFacade) ScanBaseDir(baseDir string) ([]vault.VaultProject, error) { return f.s.ScanBaseDir(baseDir) }
func (f *VaultFacade) AddProject(department, project, dirPath string) (vault.VaultProject, error) {
	return f.s.AddProject(department, project, dirPath)
}
func (f *VaultFacade) RemoveProject(projectID string) error                 { return f.s.RemoveProject(projectID) }
func (f *VaultFacade) ListProjects() ([]vault.VaultProject, error)          { return f.s.ListProjects() }
func (f *VaultFacade) SyncProject(projectID string) (vault.SyncReport, error) { return f.s.SyncProject(projectID) }
func (f *VaultFacade) SuggestVersion(projectID, sourcePath string) (vault.VersionSuggestion, error) {
	return f.s.SuggestVersion(projectID, sourcePath)
}
func (f *VaultFacade) FileIn(req vault.FileInRequest) (vault.VaultDoc, error) { return f.s.FileIn(req) }
func (f *VaultFacade) SetActiveVersion(docID, versionID string) (vault.VaultDoc, error) {
	return f.s.SetActiveVersion(docID, versionID)
}
func (f *VaultFacade) ListDocs(projectID, query string) ([]vault.VaultDoc, error) { return f.s.ListDocs(projectID, query) }
func (f *VaultFacade) OpenVersion(versionID string) error                         { return f.s.OpenVersion(versionID) }
func (f *VaultFacade) RevealVersion(versionID string) error                       { return f.s.RevealVersion(versionID) }

type TodoFacade struct{ s *todo.Service }

func (f *TodoFacade) QuickAdd(req todo.QuickAddRequest) (todo.TodoItem, error) { return f.s.QuickAdd(req) }
func (f *TodoFacade) QuickAddFromClipboard() (todo.TodoItem, error)            { return f.s.QuickAddFromClipboard() }
func (f *TodoFacade) List(filter, query string) (todo.Summary, error)          { return f.s.List(filter, query) }
func (f *TodoFacade) ToggleStatus(id string) (todo.TodoItem, error)            { return f.s.ToggleStatus(id) }
func (f *TodoFacade) AddAttachment(todoID string, req todo.AttachmentInput) (todo.Attachment, error) {
	return f.s.AddAttachment(todoID, req)
}
func (f *TodoFacade) RemoveAttachment(attachmentID string) error { return f.s.RemoveAttachment(attachmentID) }
func (f *TodoFacade) Delete(id string) error                     { return f.s.Delete(id) }
func (f *TodoFacade) OpenAttachment(attachmentID string) error   { return f.s.OpenAttachment(attachmentID) }
func (f *TodoFacade) RevealAttachment(attachmentID string) error { return f.s.RevealAttachment(attachmentID) }

type FavoritesFacade struct{ s *favorites.Service }

func (f *FavoritesFacade) OpenScanner(platform string) error { return f.s.OpenScanner(platform) }
func (f *FavoritesFacade) ScanActiveWindow(platform string) (favorites.ImportResult, error) {
	return f.s.ScanActiveWindow(platform)
}
func (f *FavoritesFacade) ImportTextOrLinks(rawText string) (favorites.ImportResult, error) {
	return f.s.ImportTextOrLinks(rawText)
}
func (f *FavoritesFacade) ImportBookmarkHTML(htmlOrPath string, onlyCNPlatforms bool) (favorites.ImportResult, error) {
	return f.s.ImportBookmarkHTML(htmlOrPath, onlyCNPlatforms)
}
func (f *FavoritesFacade) List(filter favorites.ListFilter) (favorites.ListResult, error) { return f.s.List(filter) }
func (f *FavoritesFacade) MarkStatus(id, status string) (favorites.FavoriteItem, error) {
	return f.s.MarkStatus(id, status)
}
func (f *FavoritesFacade) SendToTodo(id string) (todo.TodoItem, error) { return f.s.SendToTodo(id) }
func (f *FavoritesFacade) OpenURL(rawURL string) error                 { return f.s.OpenURL(rawURL) }
func (f *FavoritesFacade) Delete(id string) error                      { return f.s.Delete(id) }

type PluginFacade struct{ s *plugins.Service }

func (f *PluginFacade) List() []plugins.PluginInfo { return f.s.List() }
func (f *PluginFacade) Reload() ([]plugins.PluginInfo, error) {
	if err := f.s.Reload(); err != nil {
		return nil, err
	}
	return f.s.List(), nil
}
func (f *PluginFacade) SearchCommands(query string) []plugins.CommandMatch { return f.s.SearchCommands(query) }
func (f *PluginFacade) InstallFromDir(srcDir string) (plugins.PluginInfo, error) {
	return f.s.InstallFromDir(srcDir)
}
func (f *PluginFacade) SetEnabled(pluginID string, enabled bool) (plugins.PluginInfo, error) {
	return f.s.SetEnabled(pluginID, enabled)
}
func (f *PluginFacade) Uninstall(pluginID string) error                 { return f.s.Uninstall(pluginID) }
func (f *PluginFacade) StorageGet(pluginID, key string) (string, error) { return f.s.StorageGet(pluginID, key) }
func (f *PluginFacade) StorageSet(pluginID, key, value string) error    { return f.s.StorageSet(pluginID, key, value) }
func (f *PluginFacade) StorageRemove(pluginID, key string) error        { return f.s.StorageRemove(pluginID, key) }
func (f *PluginFacade) PluginHTTPRequest(pluginID string, req plugins.HTTPRequest) (plugins.HTTPResponse, error) {
	return f.s.PluginHTTPRequest(pluginID, req)
}
func (f *PluginFacade) PluginAddTodo(pluginID string, req todo.QuickAddRequest) (todo.TodoItem, error) {
	return f.s.PluginAddTodo(pluginID, req)
}
func (f *PluginFacade) OpenExternalURL(rawURL string) error { return f.s.OpenExternalURL(rawURL) }
func (f *PluginFacade) CreateFloatingWindow(pluginID string, opts plugins.FloatingWindowOptions) (plugins.FloatingWindowState, error) {
	return f.s.CreateFloatingWindow(pluginID, opts)
}
func (f *PluginFacade) ResizeFloatingWindow(windowID string, width, height int) (plugins.FloatingWindowState, error) {
	return f.s.ResizeFloatingWindow(windowID, width, height)
}
func (f *PluginFacade) CloseFloatingWindow(windowID string) error { return f.s.CloseFloatingWindow(windowID) }
func (f *PluginFacade) ListFloatingWindows() []plugins.FloatingWindowState {
	return f.s.ListFloatingWindows()
}
func (f *PluginFacade) GetFloatingWindow(windowID string) (plugins.FloatingWindowState, error) {
	return f.s.GetFloatingWindow(windowID)
}
func (f *PluginFacade) PostWindowMessage(targetID, event string, payload any) plugins.WindowMessage {
	return f.s.PostWindowMessage(targetID, event, payload)
}
func (f *PluginFacade) PollWindowMessages(targetID string, afterSeq int64) []plugins.WindowMessage {
	return f.s.PollWindowMessages(targetID, afterSeq)
}
