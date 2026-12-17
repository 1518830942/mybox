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
