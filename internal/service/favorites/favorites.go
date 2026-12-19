package favorites

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/local/mybox/internal/netutil"
	"github.com/local/mybox/internal/pinyin"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/store"
)

const StaleThresholdSeconds = 7 * 24 * 3600

// FavoriteItem represents one saved item from Douyin / Zhihu / Xiaohongshu / other.
type FavoriteItem struct {
	ID             string `json:"id"`
	Platform       string `json:"platform"` // "douyin" | "zhihu" | "xiaohongshu" | "other"
	Title          string `json:"title"`
	Author         string `json:"author"`
	URL            string `json:"url"`
	CanonicalURL   string `json:"canonicalUrl"`
	CoverURL       string `json:"coverUrl"`
	Note           string `json:"note"`
	Status         string `json:"status"` // "unread" | "read"
	CollectedAt    int64  `json:"collectedAt"`
	LastRemindedAt int64  `json:"lastRemindedAt"`
	StaleDays      int    `json:"staleDays"`
	IsStale        bool   `json:"isStale"`
}

// ListFilter filters favorites by status, platform, and search query.
type ListFilter struct {
	Status   string `json:"status"`   // "all" | "unread" | "stale" | "read"
	Platform string `json:"platform"` // "" | "all" | "douyin" | "zhihu" | "xiaohongshu" | "other"
	Query    string `json:"query"`
}

// ListResult returns matched favorites alongside unread/stale/read counts and a spotlight pick.
type ListResult struct {
	Items       []FavoriteItem `json:"items"`
	UnreadCount int            `json:"unreadCount"`
	StaleCount  int            `json:"staleCount"`
	ReadCount   int            `json:"readCount"`
	Spotlight   *FavoriteItem  `json:"spotlight,omitempty"`
}

// ImportResult reports newly added vs deduplicated skipped items.
type ImportResult struct {
	Added   int            `json:"added"`
	Skipped int            `json:"skipped"`
	Items   []FavoriteItem `json:"items"`
}

// RawScannedItem represents a candidate favorite extracted from share copy, bookmarks, or import sources.
type RawScannedItem struct {
	Title    string `json:"title"`
	Author   string `json:"author"`
	URL      string `json:"url"`
	CoverURL string `json:"coverUrl"`
}

// Service manages Douyin / Zhihu / Xiaohongshu favorite import, deduplication, stale reminders, and todo conversion.
type Service struct {
	mu         sync.Mutex
	store      *store.Store
	todoSvc    *todo.Service
	directHTTP *http.Client
	fetchMeta  bool
	nowFunc    func() time.Time
}

// Options configures Favorites Service.
type Options struct {
	DisableMetaFetch bool // Skip live HTTP metadata fetch (for fast offline unit tests)
}

var (
	urlRe           = regexp.MustCompile(`https?://[^\s<>"'\]\)]+`)
	bookmarkAnchorRe = regexp.MustCompile(`(?is)<a\b[^>]*href=["']([^"']+)["'][^>]*>(.*?)</a>`)
	htmlTagRe       = regexp.MustCompile(`<[^>]+>`)
	titleTagRe      = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	ogTitleRe       = regexp.MustCompile(`(?is)<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`)
	ogImageRe       = regexp.MustCompile(`(?is)<meta[^>]+property=["']og:image["'][^>]+content=["']([^"']+)["']`)
)

var platformEntryURLs = map[string]struct {
	url   string
	title string
}{
	"douyin":      {url: "https://www.douyin.com/user/self?showTab=favorite_collection", title: "MyBox 收藏扫描 · 抖音"},
	"zhihu":       {url: "https://www.zhihu.com/collections/mine", title: "MyBox 收藏扫描 · 知乎"},
	"xiaohongshu": {url: "https://www.xiaohongshu.com/user/profile/me?tab=collect", title: "MyBox 收藏扫描 · 小红书"},
}

// New constructs FavoritesService.
func New(st *store.Store, todoSvc *todo.Service, opts Options) *Service {
	return &Service{
		store:      st,
		todoSvc:    todoSvc,
		directHTTP: netutil.DirectClient(4 * time.Second),
		fetchMeta:  !opts.DisableMetaFetch,
		nowFunc:    time.Now,
	}
}

// OpenOfficialSite opens the platform's official favorites page in the OS default browser (zero embedded WebView).
func (s *Service) OpenOfficialSite(platform string) error {
	p := normalizePlatform(platform)
	info, ok := platformEntryURLs[p]
	if !ok {
		return fmt.Errorf("暂不支持该平台：%s", platform)
	}
	return s.OpenURL(info.url)
}

// ImportTextOrLinks extracts URLs and titles from pasted Douyin/Zhihu/Xiaohongshu share text or URL lists.
func (s *Service) ImportTextOrLinks(rawText string) (ImportResult, error) {
	trimmed := strings.TrimSpace(rawText)
	if trimmed == "" {
		return ImportResult{}, errors.New("请粘贴至少一条分享文案或链接")
	}

	lines := strings.Split(trimmed, "\n")
	rawItems := make([]RawScannedItem, 0)
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		matches := urlRe.FindAllString(line, -1)
		if len(matches) == 0 {
			continue
		}
		// Use surrounding share copy text (without the URL) as a helpful fallback title!
		cleanedLine := strings.TrimSpace(urlRe.ReplaceAllString(line, ""))
		cleanedLine = cleanShareCopyNoise(cleanedLine)
		for _, u := range matches {
			u = strings.TrimRight(u, ".,;:!?，。；：！？)）]】》")
			title := cleanedLine
			if title == "" {
				title = u
			}
			rawItems = append(rawItems, RawScannedItem{
				Title: title,
				URL:   u,
			})
		}
	}

	if len(rawItems) == 0 {
		return ImportResult{}, errors.New("未在输入内容中识别到有效的 http/https 链接")
	}
	return s.upsertBatch("", rawItems, s.fetchMeta)
}

// ImportBookmarkHTML parses browser-exported HTML bookmarks (either raw HTML content or a local .html path).
// When onlyCNPlatforms is true, only Douyin / Zhihu / Xiaohongshu links are imported.
func (s *Service) ImportBookmarkHTML(htmlOrPath string, onlyCNPlatforms bool) (ImportResult, error) {
	content := strings.TrimSpace(htmlOrPath)
	if content == "" {
		return ImportResult{}, errors.New("请提供书签 HTML 内容或本地书签文件路径")
	}
	if !strings.Contains(content, "<") {
		p := content
		if strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, p[2:])
			}
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return ImportResult{}, fmt.Errorf("读取书签文件失败：%w", err)
		}
		content = string(b)
	}

	matches := bookmarkAnchorRe.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return ImportResult{}, errors.New("未在书签文件中找到任何链接条目")
	}

	rawItems := make([]RawScannedItem, 0)
	for _, m := range matches {
		u := strings.TrimSpace(html.UnescapeString(m[1]))
		if !strings.HasPrefix(strings.ToLower(u), "http://") && !strings.HasPrefix(strings.ToLower(u), "https://") {
			continue
		}
		plat := detectPlatform(u)
		if onlyCNPlatforms && plat == "other" {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(htmlTagRe.ReplaceAllString(m[2], "")))
		if title == "" {
			title = u
		}
		rawItems = append(rawItems, RawScannedItem{
			Title: title,
			URL:   u,
		})
	}
	if len(rawItems) == 0 {
		if onlyCNPlatforms {
			return ImportResult{}, errors.New("书签中未找到抖音、知乎或小红书链接（可取消「仅导入三端平台」后重试）")
		}
		return ImportResult{}, errors.New("未提取到有效书签链接")
	}
	// Bookmarks already carry titles; avoid hammering external sites for hundreds of bookmarks.
	return s.upsertBatch("", rawItems, false)
}

// List queries favorites with status/platform/pinyin filtering and computes stale (吃灰) metrics.
func (s *Service) List(f ListFilter) (ListResult, error) {
	now := s.nowFunc().Unix()
	staleCutoff := now - StaleThresholdSeconds

	var unreadCnt, staleCnt, readCnt int
	_ = s.store.DB().QueryRow(`SELECT COUNT(1) FROM favorites WHERE status = 'unread'`).Scan(&unreadCnt)
	_ = s.store.DB().QueryRow(`SELECT COUNT(1) FROM favorites WHERE status = 'unread' AND collected_at <= ?`, staleCutoff).Scan(&staleCnt)
	_ = s.store.DB().QueryRow(`SELECT COUNT(1) FROM favorites WHERE status = 'read'`).Scan(&readCnt)

	sqlStr := `
SELECT id, platform, title, author, url, canonical_url, cover_url, note, status, collected_at, last_reminded_at
FROM favorites WHERE 1=1`
	var args []any

	switch f.Status {
	case "unread":
		sqlStr += ` AND status = 'unread'`
	case "stale":
		sqlStr += ` AND status = 'unread' AND collected_at <= ?`
		args = append(args, staleCutoff)
	case "read":
		sqlStr += ` AND status = 'read'`
	}

	plat := strings.ToLower(strings.TrimSpace(f.Platform))
	if plat != "" && plat != "all" {
		sqlStr += ` AND platform = ?`
		args = append(args, plat)
	}
	sqlStr += ` ORDER BY CASE status WHEN 'unread' THEN 0 ELSE 1 END, collected_at ASC`

	rows, err := s.store.DB().Query(sqlStr, args...)
	if err != nil {
		return ListResult{}, err
	}
	defer rows.Close()

	q := strings.TrimSpace(f.Query)
	items := make([]FavoriteItem, 0)
	for rows.Next() {
		var it FavoriteItem
		if err := rows.Scan(
			&it.ID, &it.Platform, &it.Title, &it.Author, &it.URL, &it.CanonicalURL,
			&it.CoverURL, &it.Note, &it.Status, &it.CollectedAt, &it.LastRemindedAt,
		); err != nil {
			return ListResult{}, err
		}
		ageSec := max(int64(0), now-it.CollectedAt)
		it.StaleDays = int(ageSec / 86400)
		it.IsStale = it.Status == "unread" && it.CollectedAt <= staleCutoff

		if q != "" {
			combined := it.Title + " " + it.Author + " " + it.Platform + " " + it.Note + " " + it.URL
			if pinyin.MatchScore(pinyin.Build(combined), q) == 0 {
				continue
			}
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}

	var spotlight *FavoriteItem
	if pick, err := s.pickSpotlightLocked(now, staleCutoff); err == nil && pick != nil {
		spotlight = pick
	}

	return ListResult{
		Items:       items,
		UnreadCount: unreadCnt,
		StaleCount:  staleCnt,
		ReadCount:   readCnt,
		Spotlight:   spotlight,
	}, nil
}

// MarkStatus updates a favorite between "unread" and "read".
func (s *Service) MarkStatus(id, status string) (FavoriteItem, error) {
	if status != "unread" && status != "read" {
		return FavoriteItem{}, fmt.Errorf("不支持的状态：%s", status)
	}
	s.mu.Lock()
	res, err := s.store.DB().Exec(`UPDATE favorites SET status = ? WHERE id = ?`, status, id)
	s.mu.Unlock()
	if err != nil {
		return FavoriteItem{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return FavoriteItem{}, errors.New("未找到指定收藏")
	}
	return s.getByID(id)
}

// SendToTodo converts a favorite item into a simple Todo with link attachment.
func (s *Service) SendToTodo(id string) (todo.TodoItem, error) {
	if s.todoSvc == nil {
		return todo.TodoItem{}, errors.New("待办服务未初始化")
	}
	fav, err := s.getByID(id)
	if err != nil {
		return todo.TodoItem{}, err
	}
	platLabel := platformDisplayName(fav.Platform)
	return s.todoSvc.QuickAdd(todo.QuickAddRequest{
		Title:      fmt.Sprintf("[%s收藏] %s", platLabel, fav.Title),
		Note:       fav.Author,
		SourceType: "favorite",
		SourceRef:  fav.URL,
		Attachments: []todo.AttachmentInput{
			{Kind: "url", Label: fav.Title, Target: fav.URL},
		},
	})
}

// OpenURL opens the favorite link in the user's default browser.
func (s *Service) OpenURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(strings.ToLower(trimmed), "http://") && !strings.HasPrefix(strings.ToLower(trimmed), "https://") {
		return errors.New("无效链接地址")
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", trimmed).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", trimmed).Start()
	default:
		return exec.Command("xdg-open", trimmed).Start()
	}
}

// Delete removes a favorite item from the local inbox.
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	res, err := s.store.DB().Exec(`DELETE FROM favorites WHERE id = ?`, id)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("未找到指定收藏")
	}
	return nil
}

// Restore re-inserts a previously deleted FavoriteItem preserving its ID, metadata, status,
// and timestamps to support Tier-1 true undo (⌘Z).
func (s *Service) Restore(item FavoriteItem) (FavoriteItem, error) {
	rawURL := strings.TrimSpace(item.URL)
	if rawURL == "" {
		return FavoriteItem{}, errors.New("收藏链接不能为空")
	}
	id := strings.TrimSpace(item.ID)
	if id == "" {
		id = newID("fav")
	}
	plat := strings.TrimSpace(item.Platform)
	if plat == "" {
		plat = detectPlatform(rawURL)
	}
	canon := strings.TrimSpace(item.CanonicalURL)
	if canon == "" {
		canon = canonicalizeURL(rawURL)
	}
	if canon == "" {
		canon = rawURL
	}
	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = rawURL
	}
	status := strings.TrimSpace(item.Status)
	if status != "unread" && status != "read" {
		status = "unread"
	}
	collectedAt := item.CollectedAt
	if collectedAt <= 0 {
		collectedAt = s.nowFunc().Unix()
	}

	s.mu.Lock()
	_, err := s.store.DB().Exec(`
INSERT INTO favorites(id, platform, title, author, url, canonical_url, cover_url, note, status, collected_at, last_reminded_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  platform = excluded.platform,
  title = excluded.title,
  author = excluded.author,
  url = excluded.url,
  canonical_url = excluded.canonical_url,
  cover_url = excluded.cover_url,
  note = excluded.note,
  status = excluded.status,
  collected_at = excluded.collected_at,
  last_reminded_at = excluded.last_reminded_at`,
		id, plat, title, strings.TrimSpace(item.Author), rawURL, canon,
		strings.TrimSpace(item.CoverURL), strings.TrimSpace(item.Note),
		status, collectedAt, item.LastRemindedAt)
	s.mu.Unlock()
	if err != nil {
		return FavoriteItem{}, err
	}
	return s.getByID(id)
}

func (s *Service) upsertBatch(forcedPlatform string, rawItems []RawScannedItem, enrichMeta bool) (ImportResult, error) {
	res := ImportResult{Items: make([]FavoriteItem, 0)}
	now := s.nowFunc().Unix()

	for _, raw := range rawItems {
		rawURL := strings.TrimSpace(raw.URL)
		if rawURL == "" {
			continue
		}
		plat := forcedPlatform
		if plat == "" {
			plat = detectPlatform(rawURL)
		}
		canon := canonicalizeURL(rawURL)
		if canon == "" {
			continue
		}

		// Idempotent deduplication check: never overwrite user's read status or duplicate rows.
		var existingID string
		err := s.store.DB().QueryRow(`SELECT id FROM favorites WHERE platform = ? AND canonical_url = ?`, plat, canon).Scan(&existingID)
		if err == nil {
			res.Skipped++
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return res, err
		}

		title := strings.TrimSpace(raw.Title)
		cover := strings.TrimSpace(raw.CoverURL)
		if enrichMeta && (title == "" || title == rawURL || strings.HasPrefix(title, "http")) {
			if fetchedTitle, fetchedCover := s.fetchPublicMeta(rawURL); fetchedTitle != "" {
				title = fetchedTitle
				if cover == "" {
					cover = fetchedCover
				}
			}
		}
		if title == "" {
			title = rawURL
		}

		id := newID("fav")
		s.mu.Lock()
		_, err = s.store.DB().Exec(`
INSERT INTO favorites(id, platform, title, author, url, canonical_url, cover_url, note, status, collected_at, last_reminded_at)
VALUES (?, ?, ?, ?, ?, ?, ?, '', 'unread', ?, 0)`,
			id, plat, title, strings.TrimSpace(raw.Author), rawURL, canon, cover, now)
		s.mu.Unlock()
		if err != nil {
			// Handle rare race on UNIQUE constraint cleanly.
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				res.Skipped++
				continue
			}
			return res, err
		}
		item, err := s.getByID(id)
		if err == nil {
			res.Items = append(res.Items, item)
		}
		res.Added++
	}
	return res, nil
}

// fetchPublicMeta gently fetches public HTML <title>/og:title using CN-direct HTTP client
// (bypassing local proxy for domestic sites). Fails silently so import never blocks.
func (s *Service) fetchPublicMeta(rawURL string) (title, cover string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()

	client := s.directHTTP
	if !netutil.IsDomesticURL(rawURL) {
		client = netutil.SystemProxyClient(4 * time.Second)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := client.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", ""
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil {
		return "", ""
	}
	page := string(bodyBytes)
	if m := ogTitleRe.FindStringSubmatch(page); len(m) == 2 {
		title = strings.TrimSpace(html.UnescapeString(m[1]))
	} else if m := titleTagRe.FindStringSubmatch(page); len(m) == 2 {
		title = strings.TrimSpace(html.UnescapeString(m[1]))
	}
	if m := ogImageRe.FindStringSubmatch(page); len(m) == 2 {
		cover = strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return title, cover
}

func (s *Service) pickSpotlightLocked(now, staleCutoff int64) (*FavoriteItem, error) {
	// Prefer oldest unread stale item first; fallback to oldest unread item.
	row := s.store.DB().QueryRow(`
SELECT id, platform, title, author, url, canonical_url, cover_url, note, status, collected_at, last_reminded_at
FROM favorites
WHERE status = 'unread'
ORDER BY CASE WHEN collected_at <= ? THEN 0 ELSE 1 END, collected_at ASC
LIMIT 1`, staleCutoff)
	var it FavoriteItem
	if err := row.Scan(
		&it.ID, &it.Platform, &it.Title, &it.Author, &it.URL, &it.CanonicalURL,
		&it.CoverURL, &it.Note, &it.Status, &it.CollectedAt, &it.LastRemindedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	it.StaleDays = int(max(int64(0), now-it.CollectedAt) / 86400)
	it.IsStale = it.CollectedAt <= staleCutoff
	return &it, nil
}

func (s *Service) getByID(id string) (FavoriteItem, error) {
	now := s.nowFunc().Unix()
	staleCutoff := now - StaleThresholdSeconds
	var it FavoriteItem
	err := s.store.DB().QueryRow(`
SELECT id, platform, title, author, url, canonical_url, cover_url, note, status, collected_at, last_reminded_at
FROM favorites WHERE id = ?`, id).Scan(
		&it.ID, &it.Platform, &it.Title, &it.Author, &it.URL, &it.CanonicalURL,
		&it.CoverURL, &it.Note, &it.Status, &it.CollectedAt, &it.LastRemindedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return FavoriteItem{}, errors.New("未找到指定收藏")
	}
	if err != nil {
		return FavoriteItem{}, err
	}
	it.StaleDays = int(max(int64(0), now-it.CollectedAt) / 86400)
	it.IsStale = it.Status == "unread" && it.CollectedAt <= staleCutoff
	return it, nil
}

func detectPlatform(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "other"
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case strings.Contains(h, "douyin.com") || strings.Contains(h, "iesdouyin.com"):
		return "douyin"
	case strings.Contains(h, "zhihu.com"):
		return "zhihu"
	case strings.Contains(h, "xiaohongshu.com") || strings.Contains(h, "xhslink.com"):
		return "xiaohongshu"
	default:
		return "other"
	}
}

func normalizePlatform(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "douyin", "dy", "抖音":
		return "douyin"
	case "zhihu", "zh", "知乎":
		return "zhihu"
	case "xiaohongshu", "xhs", "小红书":
		return "xiaohongshu"
	default:
		return "other"
	}
}

func platformDisplayName(p string) string {
	switch p {
	case "douyin":
		return "抖音"
	case "zhihu":
		return "知乎"
	case "xiaohongshu":
		return "小红书"
	default:
		return "网页"
	}
}

// canonicalizeURL normalizes scheme/host and strips volatile tracking params for reliable deduplication.
func canonicalizeURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") ||
			lk == "xsec_token" || lk == "xsec_source" ||
			lk == "share_source" || lk == "previous_page" ||
			lk == "enter_from" || lk == "from" || lk == "vd_source" {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String()
}

func cleanShareCopyNoise(s string) string {
	replacements := []string{
		"复制此链接，打开Dou音搜索，直接观看视频！",
		"复制打开抖音，看看",
		"复制本条信息，打开小红书",
		"打开小红书App查看",
	}
	out := s
	for _, r := range replacements {
		out = strings.ReplaceAll(out, r, "")
	}
	return strings.TrimSpace(out)
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
