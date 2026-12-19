package apps

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/pinyin"
	"github.com/local/mybox/internal/store"
)

// InstalledApp mirrors mygo.InstalledApp without binding callers directly to GUI runtime.
type InstalledApp struct {
	Name string
	ID   string
	Path string
}

// Provider abstracts OS application discovery, icon rendering, and launching.
type Provider interface {
	ListInstalled() ([]InstalledApp, error)
	IconPNG(path string, size int) ([]byte, error)
	Launch(app InstalledApp) error
}

// AppItem is the DTO returned to the frontend launcher.
type AppItem struct {
	Name        string `json:"name"`
	ID          string `json:"id"`
	Path        string `json:"path"`
	PinyinFull  string `json:"pinyinFull"`
	PinyinAbbr  string `json:"pinyinAbbr"`
	IconURL     string `json:"iconUrl,omitempty"`
	LaunchCount int    `json:"launchCount"`
	LastUsedAt  int64  `json:"lastUsedAt"`
	Score       int    `json:"score"`
}

type cachedApp struct {
	raw         InstalledApp
	indexed     pinyin.IndexedText
	baseIndexed pinyin.IndexedText
	charMask    uint32
	iconKey     string
}

type usageStats struct {
	launchCount int
	lastUsedAt  int64
}

// Service provides Pinyin + fuzzy application search and MRU launch tracking.
type Service struct {
	mu        sync.RWMutex
	store     *store.Store
	media     *media.Server
	provider  Provider
	onLaunch  func()
	apps      []cachedApp
	byPath    map[string]int
	usage     map[string]usageStats
	latched   map[string]string
	refreshed bool
}

// New constructs an AppService backed by SQLite usage stats and the given OS provider.
func New(st *store.Store, m *media.Server, provider Provider) (*Service, error) {
	s := &Service{
		store:    st,
		media:    m,
		provider: provider,
		usage:    make(map[string]usageStats),
		latched:  make(map[string]string),
	}
	if err := s.loadUsage(); err != nil {
		return nil, err
	}
	if err := s.loadLatched(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetOnLaunch sets an optional callback invoked before launching (e.g. hiding the launcher panel).
func (s *Service) SetOnLaunch(fn func()) {
	s.mu.Lock()
	s.onLaunch = fn
	s.mu.Unlock()
}

// Refresh rescans installed applications from the OS provider and updates the Pinyin index.
func (s *Service) Refresh() (int, error) {
	if s.provider == nil {
		return 0, errors.New("app provider not configured")
	}
	rawApps, err := s.provider.ListInstalled()
	if err != nil {
		return 0, err
	}

	built := make([]cachedApp, 0, len(rawApps))
	byPath := make(map[string]int, len(rawApps))
	for _, a := range rawApps {
		if strings.TrimSpace(a.Name) == "" || strings.TrimSpace(a.Path) == "" {
			continue
		}
		if _, dup := byPath[a.Path]; dup {
			continue
		}
		sum := sha1.Sum([]byte(a.Path))
		idx := pinyin.Build(a.Name)
		baseIdx := pinyin.Build(filepath.Base(a.Path))
		mask := computeAppMask(&idx) | computeAppMask(&baseIdx)
		byPath[a.Path] = len(built)
		built = append(built, cachedApp{
			raw:         a,
			indexed:     idx,
			baseIndexed: baseIdx,
			charMask:    mask,
			iconKey:     hex.EncodeToString(sum[:8]),
		})
	}

	s.mu.Lock()
	s.apps = built
	s.byPath = byPath
	s.refreshed = true
	s.mu.Unlock()
	return len(built), nil
}

func computeAppMask(it *pinyin.IndexedText) uint32 {
	m := pinyin.CharMask(it.Lower) | pinyin.CharMask(it.PinyinFull) | pinyin.CharMask(it.PinyinAbbr)
	for _, a := range it.AltFulls {
		m |= pinyin.CharMask(a)
	}
	for _, a := range it.AltAbbrs {
		m |= pinyin.CharMask(a)
	}
	return m
}

// Search matches installed apps by English/Chinese name, full pinyin, initials, and fuzzy subsequence.
func (s *Service) Search(query string, limit int) ([]AppItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	s.mu.RLock()
	needRefresh := !s.refreshed
	s.mu.RUnlock()
	if needRefresh {
		if _, err := s.Refresh(); err != nil {
			return nil, err
		}
	}

	qLower, qCompact := pinyin.NormalizeQuery(query)
	qMask := pinyin.CharMask(qCompact)

	type scored struct {
		idx   int
		usage usageStats
		score int
	}

	s.mu.RLock()
	latchedPath := ""
	if qLower != "" {
		latchedPath = s.latched[qLower]
	}
	matches := make([]scored, 0, min(len(s.apps), limit))
	for i := range s.apps {
		a := &s.apps[i]
		u := s.usage[a.raw.Path]
		if qLower == "" {
			freqBoost := int(math.Log2(float64(u.launchCount)+1) * 100)
			matches = append(matches, scored{idx: i, usage: u, score: 1 + freqBoost})
			continue
		}
		if qMask != 0 && (a.charMask&qMask) != qMask {
			continue
		}
		base := pinyin.MatchScoreNormalized(&a.indexed, qLower, qCompact)
		if base == 0 {
			base = pinyin.MatchScoreNormalized(&a.baseIndexed, qLower, qCompact)
			if base > 0 {
				base = base * 7 / 10
			}
		}
		if base == 0 {
			continue
		}
		freqBoost := int(math.Log2(float64(u.launchCount)+1) * 28)
		score := base + freqBoost
		if latchedPath != "" && a.raw.Path == latchedPath {
			score += 50000
		}
		matches = append(matches, scored{
			idx:   i,
			usage: u,
			score: score,
		})
	}

	slices.SortFunc(matches, func(a, b scored) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		if a.usage.lastUsedAt != b.usage.lastUsedAt {
			if a.usage.lastUsedAt > b.usage.lastUsedAt {
				return -1
			}
			return 1
		}
		return strings.Compare(s.apps[a.idx].indexed.Lower, s.apps[b.idx].indexed.Lower)
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}

	topApps := make([]cachedApp, len(matches))
	for i, m := range matches {
		topApps[i] = s.apps[m.idx]
	}
	s.mu.RUnlock()

	res := make([]AppItem, len(matches))
	for i, m := range matches {
		a := &topApps[i]
		iconURL := s.resolveIconURL(*a)
		res[i] = AppItem{
			Name:        a.raw.Name,
			ID:          a.raw.ID,
			Path:        a.raw.Path,
			PinyinFull:  a.indexed.PinyinFull,
			PinyinAbbr:  a.indexed.PinyinAbbr,
			IconURL:     iconURL,
			LaunchCount: m.usage.launchCount,
			LastUsedAt:  m.usage.lastUsedAt,
			Score:       m.score,
		}
	}
	return res, nil
}

// IconBytes returns raw PNG bytes for an app directly from memory (extracting once on cache miss),
// allowing Native UI to decode app icons without loopback HTTP round-trips.
func (s *Service) IconBytes(appPath string) ([]byte, bool) {
	if s.media == nil || s.provider == nil {
		return nil, false
	}
	s.mu.RLock()
	idx, ok := s.byPath[appPath]
	var a cachedApp
	if ok && idx < len(s.apps) {
		a = s.apps[idx]
	}
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if data, cached := s.media.IconBytes(a.iconKey); cached && len(data) > 0 {
		return data, true
	}
	pngBytes, err := s.provider.IconPNG(a.raw.Path, 64)
	if err != nil || len(pngBytes) == 0 {
		return nil, false
	}
	s.media.RegisterIcon(a.iconKey, pngBytes)
	return pngBytes, true
}

// IconBytesByURL serves raw icon PNG bytes straight from memory when given a loopback /icons/<key>.png URL.
func (s *Service) IconBytesByURL(imgURL string) ([]byte, bool) {
	if s.media == nil {
		return nil, false
	}
	const marker = "/icons/"
	pos := strings.Index(imgURL, marker)
	if pos < 0 {
		return nil, false
	}
	rest := imgURL[pos+len(marker):]
	if q := strings.IndexByte(rest, '?'); q >= 0 {
		rest = rest[:q]
	}
	key := strings.TrimSuffix(rest, ".png")
	if key == "" {
		return nil, false
	}
	return s.media.IconBytes(key)
}

// Launch starts the application identified by appPath and records MRU frequency.
func (s *Service) Launch(appPath string) error {
	return s.LaunchWithQuery(appPath, "")
}

// LaunchWithQuery starts the application identified by appPath, records MRU frequency,
// and latches non-empty search prefixes so the selected app ranks first on future searches.
func (s *Service) LaunchWithQuery(appPath, query string) error {
	s.mu.RLock()
	var target *InstalledApp
	for _, a := range s.apps {
		if a.raw.Path == appPath {
			cp := a.raw
			target = &cp
			break
		}
	}
	onLaunch := s.onLaunch
	s.mu.RUnlock()

	if target == nil {
		return errors.New("未找到指定应用，请刷新应用列表后重试")
	}

	if onLaunch != nil {
		onLaunch()
	}
	if err := s.provider.Launch(*target); err != nil {
		return err
	}

	latchPrefix := ""
	if strings.TrimSpace(query) != "" {
		qLower, _ := pinyin.NormalizeQuery(query)
		if len(qLower) > 0 && len(qLower) <= 24 {
			latchPrefix = qLower
		}
	}

	now := time.Now().Unix()
	s.mu.Lock()
	u := s.usage[appPath]
	u.launchCount++
	u.lastUsedAt = now
	s.usage[appPath] = u
	if latchPrefix != "" {
		s.latched[latchPrefix] = appPath
	}
	s.mu.Unlock()

	if _, err := s.store.DB().Exec(`
INSERT INTO app_usage(app_path, launch_count, last_used_at) VALUES (?, 1, ?)
ON CONFLICT(app_path) DO UPDATE SET launch_count = app_usage.launch_count + 1, last_used_at = excluded.last_used_at`,
		appPath, now); err != nil {
		return err
	}
	if latchPrefix != "" {
		if _, err := s.store.DB().Exec(`
INSERT INTO app_prefix_latch(prefix, app_path, hit_count, updated_at) VALUES (?, ?, 1, ?)
ON CONFLICT(prefix) DO UPDATE SET
  hit_count = CASE WHEN app_prefix_latch.app_path = excluded.app_path THEN app_prefix_latch.hit_count + 1 ELSE 1 END,
  app_path = excluded.app_path,
  updated_at = excluded.updated_at`,
			latchPrefix, appPath, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) resolveIconURL(a cachedApp) string {
	if s.media == nil || s.provider == nil {
		return ""
	}
	if url := s.media.IconURL(a.iconKey); url != "" {
		return url
	}
	pngBytes, err := s.provider.IconPNG(a.raw.Path, 64)
	if err != nil || len(pngBytes) == 0 {
		return ""
	}
	return s.media.RegisterIcon(a.iconKey, pngBytes)
}

func (s *Service) loadUsage() error {
	rows, err := s.store.ReadDB().Query(`SELECT app_path, launch_count, last_used_at FROM app_usage`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var cnt int
		var last int64
		if err := rows.Scan(&p, &cnt, &last); err != nil {
			return err
		}
		s.usage[p] = usageStats{launchCount: cnt, lastUsedAt: last}
	}
	return rows.Err()
}

func (s *Service) loadLatched() error {
	rows, err := s.store.ReadDB().Query(`SELECT prefix, app_path FROM app_prefix_latch`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var prefix, appPath string
		if err := rows.Scan(&prefix, &appPath); err != nil {
			return err
		}
		s.latched[prefix] = appPath
	}
	return rows.Err()
}

// MyGoProvider uses MyGo's native cross-platform Shell APIs (used in desktop mode).
type MyGoProvider struct{}

func (MyGoProvider) ListInstalled() ([]InstalledApp, error) {
	list, err := mygo.Shell.InstalledApps()
	if err != nil {
		return nil, err
	}
	out := make([]InstalledApp, 0, len(list))
	for _, a := range list {
		out = append(out, InstalledApp{Name: a.Name, ID: a.ID, Path: a.Path})
	}
	return out, nil
}

func (MyGoProvider) IconPNG(path string, size int) ([]byte, error) {
	return mygo.Shell.FileIcon(path, size)
}

func (MyGoProvider) Launch(app InstalledApp) error {
	return mygo.Shell.LaunchApp(mygo.InstalledApp{
		Name: app.Name,
		ID:   app.ID,
		Path: app.Path,
	})
}

// OSFallbackProvider discovers real applications without requiring MyGo's GUI event loop.
// Used in --web-dev browser preview mode.
type OSFallbackProvider struct{}

func (OSFallbackProvider) ListInstalled() ([]InstalledApp, error) {
	var apps []InstalledApp
	switch runtime.GOOS {
	case "darwin":
		home, _ := os.UserHomeDir()
		dirs := []string{"/Applications", "/System/Applications", filepath.Join(home, "Applications")}
		for _, dir := range dirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !strings.HasSuffix(e.Name(), ".app") {
					continue
				}
				name := strings.TrimSuffix(e.Name(), ".app")
				full := filepath.Join(dir, e.Name())
				apps = append(apps, InstalledApp{Name: name, ID: full, Path: full})
			}
		}
	case "linux":
		home, _ := os.UserHomeDir()
		dirs := []string{"/usr/share/applications", filepath.Join(home, ".local/share/applications")}
		for _, dir := range dirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !strings.HasSuffix(e.Name(), ".desktop") {
					continue
				}
				name := strings.TrimSuffix(e.Name(), ".desktop")
				full := filepath.Join(dir, e.Name())
				apps = append(apps, InstalledApp{Name: name, ID: e.Name(), Path: full})
			}
		}
	case "windows":
		dirs := []string{
			filepath.Join(os.Getenv("ProgramData"), "Microsoft", "Windows", "Start Menu", "Programs"),
			filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs"),
		}
		for _, dir := range dirs {
			_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				if strings.EqualFold(filepath.Ext(d.Name()), ".lnk") {
					name := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
					apps = append(apps, InstalledApp{Name: name, ID: p, Path: p})
				}
				return nil
			})
		}
	}
	return apps, nil
}

func (OSFallbackProvider) IconPNG(string, int) ([]byte, error) { return nil, nil }

func (OSFallbackProvider) Launch(app InstalledApp) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", app.Path).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", app.Path).Start()
	default:
		return exec.Command("xdg-open", app.Path).Start()
	}
}
