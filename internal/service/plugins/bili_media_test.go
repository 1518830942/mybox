package plugins

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/store"
)

func setupPluginTest(t *testing.T) (*Service, *media.Server, func()) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	m, err := media.Start()
	if err != nil {
		st.Close()
		t.Fatalf("start media: %v", err)
	}
	svc, err := New(st, m, nil, Options{})
	if err != nil {
		_ = m.Close(context.Background())
		st.Close()
		t.Fatalf("new plugins service: %v", err)
	}
	return svc, m, func() {
		_ = m.Close(context.Background())
		st.Close()
	}
}

func TestBiliMediaProxyAudioRangeAndCache(t *testing.T) {
	audioPayload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	var playurlHits atomic.Int32

	var mockSrv *httptest.Server
	mockSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/web-interface/view":
			if r.URL.Query().Get("bvid") != "BV1BZbSzZEGT" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"cid":123456}}`))
		case "/x/player/playurl":
			playurlHits.Add(1)
			fmt.Fprintf(w, `{"code":0,"data":{"dash":{"audio":[{"id":30280,"bandwidth":192000,"baseUrl":"%s/cdn/track.m4s","mimeType":"application/octet-stream"}]}}}`, mockSrv.URL)
		case "/cdn/track.m4s":
			if r.Header.Get("Referer") != "https://www.bilibili.com/" {
				http.Error(w, "missing referer", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Accept-Ranges", "bytes")
			if r.Header.Get("Range") == "bytes=0-9" {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-9/%d", len(audioPayload)))
				w.Header().Set("Content-Length", "10")
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(audioPayload[:10])
				return
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(audioPayload)))
			_, _ = w.Write(audioPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	svc, mediaSrv, cleanup := setupPluginTest(t)
	defer cleanup()
	svc.biliProxy.apiBase = mockSrv.URL
	svc.biliProxy.client = mockSrv.Client()

	// 1. Missing token must be 401.
	resp, err := http.Get(mediaSrv.BaseURL() + "/media/bili/audio?bvid=BV1BZbSzZEGT")
	if err != nil {
		t.Fatalf("get without token: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// 2. Invalid BVID must be 400 (no SSRF).
	resp, err = http.Get(fmt.Sprintf("%s/media/bili/audio?bvid=https://evil.com&token=%s", mediaSrv.BaseURL(), mediaSrv.Token()))
	if err != nil {
		t.Fatalf("get invalid bvid: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid bvid, got %d", resp.StatusCode)
	}

	// 3. Valid Range request returns 206, normalized audio/mp4 Content-Type, and exact 10 bytes.
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/media/bili/audio?bvid=BV1BZbSzZEGT&token=%s", mediaSrv.BaseURL(), mediaSrv.Token()), nil)
	req.Header.Set("Range", "bytes=0-9")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("range audio request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "audio/mp4" {
		t.Fatalf("expected normalized Content-Type audio/mp4, got %q", ct)
	}
	if string(body) != "0123456789" {
		t.Fatalf("expected bytes 0-9 '0123456789', got %q", string(body))
	}

	// 4. Repeat request uses cached playurl without hitting upstream playurl API again.
	resp2, err := http.Get(fmt.Sprintf("%s/media/bili/audio?bvid=BV1BZbSzZEGT&token=%s", mediaSrv.BaseURL(), mediaSrv.Token()))
	if err != nil {
		t.Fatalf("second audio request: %v", err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if string(body2) != string(audioPayload) {
		t.Fatalf("expected full audio payload, got %q", string(body2))
	}
	if hits := playurlHits.Load(); hits != 1 {
		t.Fatalf("expected cached playurl (1 hit), got %d hits", hits)
	}
}

func TestBiliCoverHostAllowlist(t *testing.T) {
	_, mediaSrv, cleanup := setupPluginTest(t)
	defer cleanup()

	// Reject arbitrary non-hdslb.com hosts.
	resp, err := http.Get(fmt.Sprintf("%s/media/bili/cover?src=https://example.com/a.jpg&token=%s", mediaSrv.BaseURL(), mediaSrv.Token()))
	if err != nil {
		t.Fatalf("cover request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-hdslb.com cover host, got %d", resp.StatusCode)
	}
}

func TestBuiltinBiliMusicManifestAndPrefixMatch(t *testing.T) {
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

	svc, err := New(st, m, nil, Options{BuiltinFS: os.DirFS("../../../builtin-plugins")})
	if err != nil {
		t.Fatalf("new plugins with real builtin-plugins: %v", err)
	}

	found := false
	for _, p := range svc.List() {
		if p.Manifest.ID == "bili-music" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected builtin bili-music plugin to load")
	}

	// Verify prefix command with query argument ("bz 晴天" and "music 周杰伦") matches bili-music.
	for _, q := range []string{"bz", "bz 晴天", "music 周杰伦", "B站音乐"} {
		matches := svc.SearchCommands(q)
		if len(matches) == 0 || matches[0].PluginID != "bili-music" {
			t.Fatalf("expected query %q to match bili-music, got %+v", q, matches)
		}
	}

	// Verify disabling a plugin closes its open floating windows cleanly.
	if _, err := svc.CreateFloatingWindow("bili-music", FloatingWindowOptions{ID: "bili-music-mini", Kind: "music", Width: 360, Height: 146}); err != nil {
		t.Fatalf("create floating window: %v", err)
	}
	if _, err := svc.SetEnabled("bili-music", false); err != nil {
		t.Fatalf("disable plugin: %v", err)
	}
	if wins := svc.ListFloatingWindows(); len(wins) != 0 {
		t.Fatalf("expected floating windows to close when plugin disabled, got %+v", wins)
	}
}

func TestPluginHTTPRequestBlocksDisallowedRedirect(t *testing.T) {
	// Allowed loopback server redirects to a disallowed host (example.com).
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/secret", http.StatusFound)
	}))
	defer redirector.Close()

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

	dir := t.TempDir()
	_ = os.WriteFile(dir+"/plugin.json", []byte(`{
		"id": "redir-test",
		"name": "Redirect Test",
		"version": "1.0.0",
		"main": "main.js",
		"permissions": ["http:127.0.0.1"],
		"features": [{"code": "run", "explain": "test", "cmds": ["rt"]}]
	}`), 0o644)
	_ = os.WriteFile(dir+"/main.js", []byte(`utools.onPluginEnter(function(){});`), 0o644)

	svc, err := New(st, m, nil, Options{})
	if err != nil {
		t.Fatalf("new plugins: %v", err)
	}
	if _, err := svc.InstallFromDir(dir); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := svc.PluginHTTPRequest("redir-test", HTTPRequest{URL: redirector.URL, DirectCN: true}); err == nil {
		t.Fatalf("expected redirect to disallowed host example.com to be blocked")
	}
}
