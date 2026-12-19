package main

import (
	"context"
	"embed"
	"flag"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/local/mybox/internal/desktop"
	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/nativeui"
	"github.com/local/mybox/internal/service/apps"
	"github.com/local/mybox/internal/service/favorites"
	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/settings"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/service/updater"
	"github.com/local/mybox/internal/service/vault"
	"github.com/local/mybox/internal/store"
)

//go:embed all:builtin-plugins
var embeddedBuiltinPlugins embed.FS

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".mybox-data"
	}
	return filepath.Join(home, ".mybox")
}

func main() {
	dataDir := flag.String("data-dir", "", "Override local SQLite data directory")
	indexRootsFlag := flag.String("index-roots", "", "Optional comma-separated initial index roots")
	flag.Parse()

	dir := *dataDir
	if dir == "" {
		dir = defaultDataDir()
	}

	st, err := store.Open(dir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	mediaSrv, err := media.Start()
	if err != nil {
		log.Fatalf("start media server: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = mediaSrv.Close(ctx)
	}()

	settingsSvc, err := settings.New(st, mediaSrv.BaseURL())
	if err != nil {
		log.Fatalf("init settings service: %v", err)
	}

	appsSvc, err := apps.New(st, mediaSrv, apps.MyGoProvider{})
	if err != nil {
		log.Fatalf("init apps service: %v", err)
	}

	var defaultRoots []string
	if strings.TrimSpace(*indexRootsFlag) != "" {
		for _, part := range strings.Split(*indexRootsFlag, ",") {
			if p := strings.TrimSpace(part); p != "" {
				defaultRoots = append(defaultRoots, p)
			}
		}
	}

	fileSvc, err := filesearch.New(st, filesearch.Options{
		DefaultRoots: defaultRoots,
		Watcher:      filesearch.MyGoWatcher{},
		SkipAutoScan: true,
	})
	if err != nil {
		log.Fatalf("init filesearch service: %v", err)
	}
	defer fileSvc.Close()

	vaultSvc := vault.New(st)

	todoSvc, err := todo.New(st, mediaSrv, todo.MyGoClipboard{})
	if err != nil {
		log.Fatalf("init todo service: %v", err)
	}

	favSvc := favorites.New(st, todoSvc, favorites.Options{})

	builtinPluginsFS, _ := fs.Sub(embeddedBuiltinPlugins, "builtin-plugins")
	pluginSvc, err := plugins.New(st, mediaSrv, todoSvc, plugins.Options{
		BuiltinFS: builtinPluginsFS,
	})
	if err != nil {
		log.Fatalf("init plugins service: %v", err)
	}

	updaterSvc := updater.New(updater.Options{})

	uiApp := nativeui.New(nativeui.Services{
		Settings:  settingsSvc,
		Apps:      appsSvc,
		Files:     fileSvc,
		Vault:     vaultSvc,
		Todo:      todoSvc,
		Favorites: favSvc,
		Plugins:   pluginSvc,
		Updater:   updaterSvc,
	})
	pluginSvc.SetFloatingDriver(nativeui.NewFloatingDriver(uiApp))

	shell := desktop.NewShell(settingsSvc, appsSvc, uiApp.MainView)
	uiApp.SetWindowHooks(shell.Hide, shell.SetPinned)
	shell.SetOnShow(uiApp.OnWindowShow)
	shell.SetOnHide(uiApp.OnWindowHide)
	shell.SetOnFileDrop(uiApp.ReceiveDroppedFiles)
	shell.SetOnCheckUpdates(uiApp.OpenUpdateCheck)

	fileSvc.SetOnOpenAction(shell.Hide)
	vaultSvc.SetOnOpenAction(shell.Hide)
	todoSvc.SetOnOpenAction(shell.Hide)

	shell.SetOnReadyHook(func() {
		updaterSvc.ConfirmStart()
		go func() {
			if _, err := appsSvc.Refresh(); err != nil {
				log.Printf("initial app scan warning: %v", err)
			}
			if err := fileSvc.RebuildIndex(); err != nil {
				log.Printf("initial file index error: %v", err)
			}
			uiApp.RefreshAllAsync()
			time.Sleep(4 * time.Second)
			updaterSvc.CheckAsync()
		}()
	})

	if err := shell.Run(); err != nil {
		log.Fatal(err)
	}
}
