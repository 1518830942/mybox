package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/local/mybox/internal/netutil"
)

const biliBrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

var validBVIDRe = regexp.MustCompile(`^BV[0-9A-Za-z]{10}$`)

type cachedAudioStream struct {
	streamURL string
	mimeType  string
	expiresAt time.Time
}

type biliMediaProxy struct {
	mu      sync.RWMutex
	apiBase string
	client  *http.Client
	cache   map[string]cachedAudioStream
}

func newBiliMediaProxy() *biliMediaProxy {
	return &biliMediaProxy{
		apiBase: "https://api.bilibili.com",
		// Dedicated CN-direct streaming client (ResponseHeaderTimeout=15s, no body timeout).
		client: netutil.DirectStreamClient(),
		cache:  make(map[string]cachedAudioStream),
	}
}

func (p *biliMediaProxy) handleAudio(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	bvid := strings.TrimSpace(r.URL.Query().Get("bvid"))
	if !validBVIDRe.MatchString(bvid) {
		http.Error(w, "invalid bvid", http.StatusBadRequest)
		return
	}

	var cid int64
	if rawCID := strings.TrimSpace(r.URL.Query().Get("cid")); rawCID != "" {
		parsed, err := strconv.ParseInt(rawCID, 10, 64)
		if err != nil || parsed <= 0 {
			http.Error(w, "invalid cid", http.StatusBadRequest)
			return
		}
		cid = parsed
	}

	streamURL, mimeType, err := p.resolveAudioStream(r.Context(), bvid, cid)
	if err != nil {
		http.Error(w, "resolve bili audio failed: "+err.Error(), http.StatusBadGateway)
		return
	}

	if err := p.proxyStream(w, r, streamURL, mimeType); err != nil {
		// Retry once after invalidating cache in case CDN URL expired early.
		p.invalidate(bvid, cid)
		if freshURL, freshMime, err2 := p.resolveAudioStream(r.Context(), bvid, cid); err2 == nil && freshURL != streamURL {
			if err3 := p.proxyStream(w, r, freshURL, freshMime); err3 == nil {
				return
			}
		}
		http.Error(w, "stream bili audio failed: "+err.Error(), http.StatusBadGateway)
	}
}

func (p *biliMediaProxy) handleCover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	rawSrc := strings.TrimSpace(r.URL.Query().Get("src"))
	if strings.HasPrefix(rawSrc, "//") {
		rawSrc = "https:" + rawSrc
	}
	u, err := url.Parse(rawSrc)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		http.Error(w, "invalid cover url", http.StatusBadRequest)
		return
	}
	host := strings.ToLower(u.Hostname())
	// Strictly allow only Bilibili's official image CDN hosts (prevent SSRF).
	if host != "hdslb.com" && !strings.HasSuffix(host, ".hdslb.com") {
		http.Error(w, "cover host not allowed", http.StatusForbidden)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, r.Method, u.String(), nil)
	if err != nil {
		http.Error(w, "bad cover request", http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", biliBrowserUA)
	req.Header.Set("Referer", "https://www.bilibili.com/")

	resp, err := p.client.Do(req)
	if err != nil {
		http.Error(w, "fetch cover failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		http.Error(w, "cover upstream error", resp.StatusCode)
		return
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/jpeg"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, io.LimitReader(resp.Body, 4<<20))
	}
}

func (p *biliMediaProxy) cacheKey(bvid string, cid int64) string {
	return fmt.Sprintf("%s:%d", bvid, cid)
}

func (p *biliMediaProxy) invalidate(bvid string, cid int64) {
	p.mu.Lock()
	delete(p.cache, p.cacheKey(bvid, cid))
	p.mu.Unlock()
}

func (p *biliMediaProxy) resolveAudioStream(ctx context.Context, bvid string, cid int64) (string, string, error) {
	key := p.cacheKey(bvid, cid)
	p.mu.RLock()
	cached, ok := p.cache[key]
	p.mu.RUnlock()
	if ok && time.Now().Before(cached.expiresAt) {
		return cached.streamURL, cached.mimeType, nil
	}

	resolveCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	if cid == 0 {
		fetchedCID, err := p.fetchFirstCID(resolveCtx, bvid)
		if err != nil {
			return "", "", err
		}
		cid = fetchedCID
	}

	streamURL, mimeType, err := p.fetchPlayURL(resolveCtx, bvid, cid)
	if err != nil {
		return "", "", err
	}

	entry := cachedAudioStream{
		streamURL: streamURL,
		mimeType:  mimeType,
		expiresAt: time.Now().Add(10 * time.Minute),
	}
	p.mu.Lock()
	p.cache[key] = entry
	p.cache[p.cacheKey(bvid, cid)] = entry
	p.mu.Unlock()
	return streamURL, mimeType, nil
}

func (p *biliMediaProxy) fetchFirstCID(ctx context.Context, bvid string) (int64, error) {
	endpoint := fmt.Sprintf("%s/x/web-interface/view?bvid=%s", strings.TrimRight(p.apiBase, "/"), url.QueryEscape(bvid))
	body, err := p.getJSON(ctx, endpoint, "https://www.bilibili.com/")
	if err != nil {
		return 0, err
	}
	var payload struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			CID int64 `json:"cid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, fmt.Errorf("parse view response: %w", err)
	}
	if payload.Code != 0 || payload.Data.CID <= 0 {
		return 0, fmt.Errorf("view api code=%d msg=%s", payload.Code, payload.Message)
	}
	return payload.Data.CID, nil
}

func (p *biliMediaProxy) fetchPlayURL(ctx context.Context, bvid string, cid int64) (string, string, error) {
	base := strings.TrimRight(p.apiBase, "/")
	referer := fmt.Sprintf("https://www.bilibili.com/video/%s/", bvid)

	// 1. Prefer pure DASH audio stream (much smaller bandwidth & instant seek).
	dashEndpoint := fmt.Sprintf("%s/x/player/playurl?bvid=%s&cid=%d&qn=64&fnval=16&try_look=1", base, url.QueryEscape(bvid), cid)
	if body, err := p.getJSON(ctx, dashEndpoint, referer); err == nil {
		var payload struct {
			Code int `json:"code"`
			Data struct {
				Dash struct {
					Audio []struct {
						ID        int    `json:"id"`
						BaseURL   string `json:"baseUrl"`
						BaseURL2  string `json:"base_url"`
						MimeType  string `json:"mimeType"`
						MimeType2 string `json:"mime_type"`
						Bandwidth int    `json:"bandwidth"`
					} `json:"audio"`
				} `json:"dash"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &payload) == nil && payload.Code == 0 && len(payload.Data.Dash.Audio) > 0 {
			best := payload.Data.Dash.Audio[0]
			for _, candidate := range payload.Data.Dash.Audio[1:] {
				if candidate.Bandwidth > best.Bandwidth {
					best = candidate
				}
			}
			u := best.BaseURL
			if u == "" {
				u = best.BaseURL2
			}
			mt := best.MimeType
			if mt == "" {
				mt = best.MimeType2
			}
			if mt == "" || mt == "application/octet-stream" {
				mt = "audio/mp4"
			}
			if u != "" {
				return u, mt, nil
			}
		}
	}

	// 2. Fallback to HTML5 MP4 progressive stream (playable by <audio> on all platforms).
	html5Endpoint := fmt.Sprintf("%s/x/player/playurl?bvid=%s&cid=%d&qn=32&platform=html5&high_quality=1", base, url.QueryEscape(bvid), cid)
	body, err := p.getJSON(ctx, html5Endpoint, referer)
	if err != nil {
		return "", "", err
	}
	var fallback struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			DURL []struct {
				URL string `json:"url"`
			} `json:"durl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &fallback); err != nil {
		return "", "", fmt.Errorf("parse html5 playurl: %w", err)
	}
	if fallback.Code != 0 || len(fallback.Data.DURL) == 0 || fallback.Data.DURL[0].URL == "" {
		return "", "", fmt.Errorf("playurl unavailable code=%d msg=%s", fallback.Code, fallback.Message)
	}
	return fallback.Data.DURL[0].URL, "video/mp4", nil
}

func (p *biliMediaProxy) getJSON(ctx context.Context, endpoint, referer string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", biliBrowserUA)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("Referer", referer)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("http %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

func (p *biliMediaProxy) proxyStream(w http.ResponseWriter, r *http.Request, streamURL, mimeType string) error {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, streamURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", biliBrowserUA)
	req.Header.Set("Referer", "https://www.bilibili.com/")
	req.Header.Set("Origin", "https://www.bilibili.com")
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("cdn status %d", resp.StatusCode)
	}

	ct := mimeType
	if ct == "" {
		ct = resp.Header.Get("Content-Type")
	}
	if ct == "" || ct == "application/octet-stream" {
		ct = "audio/mp4"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Accept-Ranges", "bytes")
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)

	if r.Method == http.MethodHead {
		return nil
	}
	_, copyErr := io.Copy(w, resp.Body)
	if copyErr != nil && !errors.Is(copyErr, context.Canceled) {
		return nil
	}
	return nil
}
