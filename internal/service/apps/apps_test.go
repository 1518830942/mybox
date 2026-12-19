package apps

import (
	"context"
	"testing"

	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/store"
)

type fakeProvider struct {
	apps     []InstalledApp
	launched []string
}

func (f *fakeProvider) ListInstalled() ([]InstalledApp, error) { return f.apps, nil }
func (f *fakeProvider) IconPNG(path string, size int) ([]byte, error) {
	return []byte{0x89, 'P', 'N', 'G'}, nil
}
func (f *fakeProvider) Launch(app InstalledApp) error {
	f.launched = append(f.launched, app.Path)
	return nil
}

func TestAppSearchPinyinFuzzyAndMRUBoost(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	m, err := media.Start()
	if err != nil {
		t.Fatalf("start media: %v", err)
	}
	defer m.Close(context.Background())

	fp := &fakeProvider{
		apps: []InstalledApp{
			{Name: "微信", ID: "com.tencent.xinWeChat", Path: "/Applications/WeChat.app"},
			{Name: "网易云音乐", ID: "com.netease.163music", Path: "/Applications/NeteaseMusic.app"},
			{Name: "Visual Studio Code", ID: "com.microsoft.VSCode", Path: "/Applications/Visual Studio Code.app"},
			{Name: "企业微信", ID: "com.tencent.WeWorkMac", Path: "/Applications/WeCom.app"},
		},
	}

	svc, err := New(st, m, fp)
	if err != nil {
		t.Fatalf("new app service: %v", err)
	}

	// Abbr match "wx" -> 微信 should rank first.
	res, err := svc.Search("wx", 10)
	if err != nil {
		t.Fatalf("search wx: %v", err)
	}
	if len(res) < 2 || res[0].Name != "微信" {
		t.Fatalf("expected 微信 first for 'wx', got %+v", res)
	}
	if res[0].IconURL == "" {
		t.Fatalf("expected iconUrl to be populated via media server")
	}

	// Full pinyin match "wangyiyun" -> 网易云音乐.
	res2, err := svc.Search("wangyiyun", 10)
	if err != nil || len(res2) == 0 || res2[0].Name != "网易云音乐" {
		t.Fatalf("expected 网易云音乐 for 'wangyiyun', got %+v err=%v", res2, err)
	}

	// Fuzzy initials "vsc" -> Visual Studio Code.
	res3, err := svc.Search("vsc", 10)
	if err != nil || len(res3) == 0 || res3[0].Name != "Visual Studio Code" {
		t.Fatalf("expected Visual Studio Code for 'vsc', got %+v err=%v", res3, err)
	}

	// Launch 企业微信 repeatedly and confirm MRU frequency boost persists across reload.
	for range 3 {
		if err := svc.Launch("/Applications/WeCom.app"); err != nil {
			t.Fatalf("launch WeCom: %v", err)
		}
	}
	if len(fp.launched) != 3 {
		t.Fatalf("expected 3 launches, got %d", len(fp.launched))
	}

	svc2, err := New(st, m, fp)
	if err != nil {
		t.Fatalf("reload app service: %v", err)
	}
	emptyRes, err := svc2.Search("", 10)
	if err != nil || len(emptyRes) == 0 {
		t.Fatalf("empty search failed: %v", err)
	}
	if emptyRes[0].Name != "企业微信" || emptyRes[0].LaunchCount != 3 {
		t.Fatalf("expected 企业微信 boosted first with launchCount=3, got %+v", emptyRes[0])
	}
}

func TestAppPrefixLatchingPersistsAndOverridesHighFrequencyCompetitor(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	fp := &fakeProvider{
		apps: []InstalledApp{
			{Name: "微信", ID: "com.tencent.xinWeChat", Path: "/Applications/WeChat.app"},
			{Name: "企业微信", ID: "com.tencent.WeWorkMac", Path: "/Applications/WeCom.app"},
			{Name: "Safari", ID: "com.apple.Safari", Path: "/Applications/Safari.app"},
		},
	}

	svc, err := New(st, nil, fp)
	if err != nil {
		t.Fatalf("new app service: %v", err)
	}
	if _, err := svc.Refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	// Build a big launch-count lead for 微信 without latching "wx".
	for range 12 {
		if err := svc.Launch("/Applications/WeChat.app"); err != nil {
			t.Fatalf("launch WeChat: %v", err)
		}
	}

	before, err := svc.Search("wx", 10)
	if err != nil || len(before) < 2 {
		t.Fatalf("search wx before latch failed: %+v err=%v", before, err)
	}
	if before[0].Path != "/Applications/WeChat.app" {
		t.Fatalf("expected WeChat first before latch, got %+v", before)
	}

	// Latch prefix "WX" (mixed case + whitespace) to 企业微信.
	if err := svc.LaunchWithQuery("/Applications/WeCom.app", "  WX "); err != nil {
		t.Fatalf("LaunchWithQuery failed: %v", err)
	}

	// Immediately overrides WeChat despite WeChat's 12 launches vs WeCom's 1 launch.
	after, err := svc.Search("wx", 10)
	if err != nil || len(after) < 2 {
		t.Fatalf("search wx after latch failed: %+v err=%v", after, err)
	}
	if after[0].Path != "/Applications/WeCom.app" {
		t.Fatalf("expected latched WeCom first for 'wx', got %+v", after)
	}
	if after[0].Score < 50000 {
		t.Fatalf("expected +50000 latch bonus in score, got %d", after[0].Score)
	}

	// Reload from SQLite and verify latch persists across restarts.
	svc2, err := New(st, nil, fp)
	if err != nil {
		t.Fatalf("reload app service: %v", err)
	}
	reloaded, err := svc2.Search("wx", 10)
	if err != nil || len(reloaded) < 2 {
		t.Fatalf("reloaded search wx failed: %+v err=%v", reloaded, err)
	}
	if reloaded[0].Path != "/Applications/WeCom.app" {
		t.Fatalf("expected persisted latch for WeCom on reload, got %+v", reloaded)
	}

	// Latching "wx" must not force WeCom into unrelated queries like "safari".
	unrelated, err := svc2.Search("safari", 10)
	if err != nil || len(unrelated) != 1 || unrelated[0].Path != "/Applications/Safari.app" {
		t.Fatalf("expected only Safari for 'safari', got %+v err=%v", unrelated, err)
	}

	// Overlong query (> 24 bytes) must not create a latch entry.
	longQuery := "abcdefghijklmnopqrstuvwxyz"
	if err := svc2.LaunchWithQuery("/Applications/Safari.app", longQuery); err != nil {
		t.Fatalf("launch with overlong query: %v", err)
	}
	var count int
	if err := st.ReadDB().QueryRow(`SELECT COUNT(1) FROM app_prefix_latch WHERE prefix = ?`, longQuery).Scan(&count); err != nil {
		t.Fatalf("query latch table: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected overlong prefix not to be latched, got count=%d", count)
	}
}
