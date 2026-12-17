package netutil

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// DirectTransport returns an http.Transport that explicitly bypasses all system
// and environment proxy variables (HTTP_PROXY / HTTPS_PROXY). Use this for
// domestic Chinese services (Bilibili, Douyin, Zhihu, Xiaohongshu, etc.).
func DirectTransport() *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

// DirectClient returns an http.Client that always connects directly without
// going through local proxy settings.
func DirectClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &http.Client{
		Transport: DirectTransport(),
		Timeout:   timeout,
	}
}

// DirectStreamClient returns a CN-direct http.Client with no overall body timeout
// (relying on Transport dial/TLS/ResponseHeaderTimeout) so long audio streams never abort mid-song.
func DirectStreamClient() *http.Client {
	return &http.Client{
		Transport: DirectTransport(),
		Timeout:   0,
	}
}

// WithRedirectCheck returns a shallow copy of base with a custom CheckRedirect policy,
// reusing base's underlying Transport and Timeout.
func WithRedirectCheck(base *http.Client, check func(req *http.Request, via []*http.Request) error) *http.Client {
	cp := *base
	cp.CheckRedirect = check
	return &cp
}

// SystemProxyClient returns an http.Client that honors system/env proxy
// settings for international destinations.
func SystemProxyClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	tr := DirectTransport()
	tr.Proxy = http.ProxyFromEnvironment
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

var domesticHostSuffixes = []string{
	".bilibili.com",
	".bilivideo.com",
	".bilivideo.cn",
	".hdslb.com",
	".b23.tv",
	".douyin.com",
	".iesdouyin.com",
	".douyinvod.com",
	".zhihu.com",
	".zhimg.com",
	".xiaohongshu.com",
	".xhscdn.com",
	".xhslink.com",
	".qq.com",
	".163.com",
	".baidu.com",
	".cn",
}

// IsDomesticURL reports whether rawURL targets a known domestic Chinese host
// that must bypass local proxy settings.
func IsDomesticURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	for _, suffix := range domesticHostSuffixes {
		bare := strings.TrimPrefix(suffix, ".")
		if host == bare || strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
