package main

import (
	"context"
	"embed"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/local/mybox/internal/desktop"
	"github.com/local/mybox/internal/devbridge"
	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/service/apps"
	"github.com/local/mybox/internal/service/favorites"
	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/settings"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/service/vault"
	"github.com/local/mybox/internal/store"
)

//go:embed all:frontend/dist
var embeddedFrontend embed.FS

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
	webDev := flag.Bool("web-dev", false, "Run local HTTP JSON-RPC + static UI preview server without desktop GUI loop")
	addr := flag.String("addr", "127.0.0.1:18420", "Listen address in --web-dev mode")
	dataDir := flag.String("data-dir", "", "Override local SQLite data directory")
	indexRootsFlag := flag.String("index-roots", "", "Optional comma-separated initial index roots")
	devURL := flag.String("dev-url", "", "Optional Vite dev server URL for MyGo desktop window")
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

	var provider apps.Provider = apps.MyGoProvider{}
	var watcher filesearch.Watcher = filesearch.MyGoWatcher{}
	if *webDev {
		provider = apps.OSFallbackProvider{}
		watcher = filesearch.PeriodicWatcher{Interval: 10 * time.Second}
	}

	appsSvc, err := apps.New(st, mediaSrv, provider)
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
		Watcher:      watcher,
		SkipAutoScan: !*webDev,
	})
	if err != nil {
		log.Fatalf("init filesearch service: %v", err)
	}
	defer fileSvc.Close()

	vaultSvc := vault.New(st)

	var clipReader todo.ClipboardReader = todo.MyGoClipboard{}
	if *webDev {
		clipReader = nil
	}
	todoSvc, err := todo.New(st, mediaSrv, clipReader)
	if err != nil {
		log.Fatalf("init todo service: %v", err)
	}

	var favScanner favorites.ScannerDriver = favorites.NewMyGoScanner()
	if *webDev {
		favScanner = nil
	}
	favSvc := favorites.New(st, todoSvc, favorites.Options{Scanner: favScanner})

	builtinPluginsFS, _ := fs.Sub(embeddedBuiltinPlugins, "builtin-plugins")
	var floatDriver plugins.FloatingDriver = plugins.NewMyGoFloatingDriver(*devURL)
	if *webDev {
		floatDriver = nil
	}
	pluginSvc, err := plugins.New(st, mediaSrv, todoSvc, plugins.Options{
		BuiltinFS: builtinPluginsFS,
		Floating:  floatDriver,
	})
	if err != nil {
		log.Fatalf("init plugins service: %v", err)
	}

	shell := desktop.NewShell(settingsSvc, appsSvc, *devURL)
	winSvc := desktop.NewWindowService(shell)

	distFS, _ := fs.Sub(embeddedFrontend, "frontend/dist")

	if *webDev {
		settingsSvc.SetShortcutStatus(settingsSvc.CurrentConfig().Shortcut, true, "")
		if count, err := appsSvc.Refresh(); err != nil {
			log.Printf("initial app scan warning: %v", err)
		} else {
			log.Printf("indexed %d installed applications", count)
		}
		bridge := devbridge.New(settingsSvc, appsSvc, fileSvc, vaultSvc, todoSvc, favSvc, pluginSvc, winSvc, distFS)
		log.Printf("MyBox web preview listening on http://%s (data: %s)", *addr, dir)
		srv := &http.Server{
			Addr:              *addr,
			Handler:           bridge.Handler(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		if err := srv.ListenAndServe(); err != nil {
			log.Fatal(err)
		}
		return
	}

	fileSvc.SetOnOpenAction(shell.Hide)
	vaultSvc.SetOnOpenAction(shell.Hide)
	todoSvc.SetOnOpenAction(shell.Hide)
	shell.SetOnReadyHook(func() {
		go func() {
			if err := fileSvc.RebuildIndex(); err != nil {
				log.Printf("initial file index error: %v", err)
			}
		}()
	})

	mygo.SetFrontend(distFS)
	mygo.BindAs("SettingsService", settingsSvc)
	mygo.BindAs("AppService", appsSvc)
	mygo.BindAs("FileSearchService", fileSvc)
	mygo.BindAs("VaultService", vaultSvc)
	mygo.BindAs("TodoService", todoSvc)
	mygo.BindAs("FavoritesService", favSvc)
	mygo.BindAs("PluginService", pluginSvc)
	mygo.BindAs("WindowService", winSvc)

	if err := shell.Run(); err != nil {
		log.Fatal(err)
	}
}
