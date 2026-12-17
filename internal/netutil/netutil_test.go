package netutil

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDirectClientBypassesProxyEnv(t *testing.T) {
	// Point proxy env vars to an unreachable local port to prove DirectClient ignores them.
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("direct-ok"))
	}))
	defer srv.Close()

	client := DirectClient(5 * time.Second)
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("DirectClient should bypass proxy env, got error: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "direct-ok" {
		t.Fatalf("unexpected body: %q", string(body))
	}
}

func TestIsDomesticURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://api.bilibili.com/x/web-interface/nav", true},
		{"https://www.zhihu.com/collections", true},
		{"https://www.douyin.com/user/self", true},
		{"https://www.xiaohongshu.com/explore/123", true},
		{"https://v.douyin.com/abc", true},
		{"https://github.com/egoist/mygo", false},
		{"https://example.org", false},
	}
	for _, tc := range cases {
		if got := IsDomesticURL(tc.url); got != tc.want {
			t.Errorf("IsDomesticURL(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}
