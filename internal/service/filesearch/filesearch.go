package filesearch

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/local/mybox/internal/pinyin"
	"github.com/local/mybox/internal/store"
)

// IndexRoot represents a user-configured indexed root directory.
type IndexRoot struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// Config persists indexed roots and excluded directory/file names.
type Config struct {
	Roots    []IndexRoot `json:"roots"`
	Excludes []string    `json:"excludes"`
}

// FileItem is the DTO returned for each search hit.
type FileItem struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Dir       string `json:"dir"`
	Ext       string `json:"ext"`
	IsDir     bool   `json:"isDir"`
	Size      int64  `json:"size"`
	ModTime   int64  `json:"modTime"`
	RootID    string `json:"rootId"`
	Score     int    `json:"score"`
}

// IndexStats describes the live index status.
type IndexStats struct {
	TotalEntries  int         `json:"totalEntries"`
	TotalFiles    int         `json:"totalFiles"`
	TotalDirs     int         `json:"totalDirs"`
	Indexing      bool        `json:"indexing"`
	LastIndexedAt int64       `json:"lastIndexedAt"`
	LastScanMs    int64       `json:"lastScanMs"`
	Roots         []IndexRoot `json:"roots"`
	Excludes      []string    `json:"excludes"`
}

// SearchQuery defines query filters for Everything-style search.
type SearchQuery struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`  // "all" | "file" | "dir" | "doc" | "image"
	Limit int    `json:"limit"` // default 80, max 200
}

// SearchResult wraps matched entries with query latency and live index stats.
type SearchResult struct {
	Items        []FileItem `json:"items"`
	TotalMatched int        `json:"totalMatched"`
	ElapsedMs    float64    `json:"elapsedMs"`
	Stats        IndexStats `json:"stats"`
}

type indexedEntry struct {
	path      string
	name      string
	nameLower string
	dir       string
	dirLower  string
	ext       string
	isDir     bool
	size      int64
	modTime   int64
	rootID    string
	hasHan    bool
	py        pinyin.IndexedText
}

var defaultExcludes = []string{
	".git",
	".svn",
	".hg",
	"node_modules",
	".cache",
	".Trash",
	".DS_Store",
	"__pycache__",
	".venv",
	"Library/Caches",
	"$RECYCLE.BIN",
	"System Volume Information",
	"AppData/Local/Temp",
}

var docExts = map[string]struct{}{
	"pdf": {}, "doc": {}, "docx": {}, "xls": {}, "xlsx": {},
	"ppt": {}, "pptx": {}, "txt": {}, "md": {}, "csv": {}, "rtf": {}, "pages": {}, "numbers": {}, "key": {},
}

var imageExts = map[string]struct{}{
	"png": {}, "jpg": {}, "jpeg": {}, "gif": {}, "webp": {},
	"svg": {}, "bmp": {}, "heic": {}, "ico": {}, "tif": {}, "tiff": {},
}

// Service implements cross-platform Go file indexing, real-time watching, and sub-20ms search.
type Service struct {
	store   *store.Store
	watcher Watcher

	mu            sync.RWMutex
	cfg           Config
	excludeSet    map[string]struct{}
	excludePaths  []string
	entries       []*indexedEntry
	byPath        map[string]*indexedEntry
	totalFiles    int
	totalDirs     int
	lastIndexedAt int64
	lastScanMs    int64
	indexing      atomic.Bool

	watchMu    sync.Mutex
	watchStops map[string]context.CancelFunc

	onOpenAction func()
}

// Options configures Service creation.
type Options struct {
	DefaultRoots []string // Override automatic user-home defaults (handy for tests)
	Watcher      Watcher
	SkipAutoScan bool
}

// New initializes FileSearchService, restores cached index from SQLite, and optionally starts scanning/watching.
func New(st *store.Store, opts Options) (*Service, error) {
	s := &Service{
		store:      st,
		watcher:    opts.Watcher,
		byPath:     make(map[string]*indexedEntry),
		watchStops: make(map[string]context.CancelFunc),
	}
	if err := s.loadConfig(opts.DefaultRoots); err != nil {
		return nil, err
	}
	if err := s.loadCacheFromDB(); err != nil {
		return nil, err
	}
	if !opts.SkipAutoScan {
		s.mu.RLock()
		empty := len(s.entries) == 0 && len(s.cfg.Roots) > 0
		s.mu.RUnlock()
		if empty {
			go func() {
				_ = s.RebuildIndex()
			}()
		} else {
			s.startAllWatchers()
		}
	}
	return s, nil
}

// SetOnOpenAction registers an optional hook called before opening a file (e.g. hide panel).
func (s *Service) SetOnOpenAction(fn func()) {
	s.mu.Lock()
	s.onOpenAction = fn
	s.mu.Unlock()
}

// Close stops all active file watchers cleanly.
func (s *Service) Close() {
	s.watchMu.Lock()
	for id, stop := range s.watchStops {
		stop()
		delete(s.watchStops, id)
	}
	s.watchMu.Unlock()
}

// GetStats returns index totals, indexing status, and configured roots/exclusions.
func (s *Service) GetStats() IndexStats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return IndexStats{
		TotalEntries:  len(s.entries),
		TotalFiles:    s.totalFiles,
		TotalDirs:     s.totalDirs,
		Indexing:      s.indexing.Load(),
		LastIndexedAt: s.lastIndexedAt,
		LastScanMs:    s.lastScanMs,
		Roots:         slices.Clone(s.cfg.Roots),
		Excludes:      slices.Clone(s.cfg.Excludes),
	}
}

// AddRoot registers a new directory to index, immediately scans it, and starts watching.
func (s *Service) AddRoot(dirPath string) (IndexStats, error) {
	cleaned, err := normalizeExistingDir(dirPath)
	if err != nil {
		return s.GetStats(), err
	}

	s.mu.Lock()
	for _, r := range s.cfg.Roots {
		if samePath(r.Path, cleaned) {
			s.mu.Unlock()
			return s.GetStats(), errors.New("该目录已在索引列表中")
		}
	}
	root := IndexRoot{
		ID:   rootIDOf(cleaned),
		Name: rootDisplayName(cleaned),
		Path: cleaned,
	}
	s.cfg.Roots = append(s.cfg.Roots, root)
	if err := s.saveConfigLocked(); err != nil {
		s.mu.Unlock()
		return s.GetStats(), err
	}
	s.mu.Unlock()

	if err := s.scanAndSaveRoot(root); err != nil {
		return s.GetStats(), err
	}
	s.startWatcherForRoot(root)
	return s.GetStats(), nil
}

// RemoveRoot removes an indexed directory from config, memory index, SQLite cache, and watcher.
func (s *Service) RemoveRoot(rootID string) (IndexStats, error) {
	s.mu.Lock()
	idx := slices.IndexFunc(s.cfg.Roots, func(r IndexRoot) bool { return r.ID == rootID })
	if idx < 0 {
		s.mu.Unlock()
		return s.GetStats(), errors.New("未找到指定索引目录")
	}
	s.cfg.Roots = slices.Delete(s.cfg.Roots, idx, idx+1)
	if err := s.saveConfigLocked(); err != nil {
		s.mu.Unlock()
		return s.GetStats(), err
	}
	s.removeRootEntriesLocked(rootID)
	s.mu.Unlock()

	s.stopWatcherForRoot(rootID)
	_, _ = s.store.DB().Exec(`DELETE FROM file_index WHERE root_id = ?`, rootID)
	return s.GetStats(), nil
}

// UpdateExcludes updates noise exclusion rules and triggers an index rebuild.
func (s *Service) UpdateExcludes(excludes []string) (IndexStats, error) {
	cleaned := make([]string, 0, len(excludes))
	for _, e := range excludes {
		v := strings.TrimSpace(e)
		if v == "" || slices.Contains(cleaned, v) {
			continue
		}
		cleaned = append(cleaned, v)
	}
	s.mu.Lock()
	s.cfg.Excludes = cleaned
	s.rebuildExcludeMatchersLocked()
	err := s.saveConfigLocked()
	s.mu.Unlock()
	if err != nil {
		return s.GetStats(), err
	}
	if err := s.RebuildIndex(); err != nil {
		return s.GetStats(), err
	}
	return s.GetStats(), nil
}

// RebuildIndex rescans all configured roots concurrently and refreshes the SQLite cache
// without clobbering roots concurrently added or removed while a scan is in flight.
func (s *Service) RebuildIndex() error {
	if !s.indexing.CompareAndSwap(false, true) {
		return nil
	}
	defer s.indexing.Store(false)

	start := time.Now()
	s.mu.RLock()
	roots := slices.Clone(s.cfg.Roots)
	s.mu.RUnlock()

	perRoot := make(map[string][]*indexedEntry, len(roots))
	scannedRoots := make(map[string]bool, len(roots))
	for _, root := range roots {
		perRoot[root.ID] = s.walkRoot(root)
		scannedRoots[root.ID] = true
	}

	now := time.Now().Unix()
	elapsedMs := time.Since(start).Milliseconds()

	s.mu.Lock()
	activeRoots := make(map[string]bool, len(s.cfg.Roots))
	for _, r := range s.cfg.Roots {
		activeRoots[r.ID] = true
	}

	allByPath := make(map[string]*indexedEntry, len(s.entries)+1024)
	allEntries := make([]*indexedEntry, 0, len(s.entries)+1024)
	totalFiles := 0
	totalDirs := 0

	appendEntry := func(e *indexedEntry) {
		if _, exists := allByPath[e.path]; exists {
			return
		}
		allByPath[e.path] = e
		allEntries = append(allEntries, e)
		if e.isDir {
			totalDirs++
		} else {
			totalFiles++
		}
	}

	// Preserve entries belonging to roots concurrently added while this rebuild was walking.
	for _, e := range s.entries {
		if activeRoots[e.rootID] && !scannedRoots[e.rootID] {
			appendEntry(e)
		}
	}
	// Apply freshly scanned entries for roots that remain active.
	activeScanned := make([]string, 0, len(roots))
	for _, root := range roots {
		if !activeRoots[root.ID] {
			continue
		}
		activeScanned = append(activeScanned, root.ID)
		for _, e := range perRoot[root.ID] {
			appendEntry(e)
		}
	}

	s.entries = allEntries
	s.byPath = allByPath
	s.totalFiles = totalFiles
	s.totalDirs = totalDirs
	s.lastIndexedAt = now
	s.lastScanMs = elapsedMs
	s.mu.Unlock()

	// Persist each scanned active root individually so concurrently added roots in SQLite stay intact.
	for _, rid := range activeScanned {
		if err := s.replaceRootInDB(rid, perRoot[rid]); err != nil {
			return err
		}
	}

	s.startAllWatchers()
	return nil
}

// Search performs Everything-style instant search across the in-memory index.
func (s *Service) Search(req SearchQuery) SearchResult {
	start := time.Now()
	limit := req.Limit
	if limit <= 0 || limit > 200 {
		limit = 80
	}

	parsed := parseQuery(req.Query, req.Kind)

	s.mu.RLock()
	entries := s.entries
	stats := IndexStats{
		TotalEntries:  len(s.entries),
		TotalFiles:    s.totalFiles,
		TotalDirs:     s.totalDirs,
		Indexing:      s.indexing.Load(),
		LastIndexedAt: s.lastIndexedAt,
		LastScanMs:    s.lastScanMs,
		Roots:         slices.Clone(s.cfg.Roots),
		Excludes:      slices.Clone(s.cfg.Excludes),
	}
	s.mu.RUnlock()

	type scored struct {
		entry *indexedEntry
		score int
	}

	matches := make([]scored, 0, min(limit*2, 256))
	totalMatched := 0

	for _, e := range entries {
		if parsed.onlyDir && !e.isDir {
			continue
		}
		if parsed.onlyFile && e.isDir {
			continue
		}
		if parsed.onlyDoc {
			if e.isDir {
				continue
			}
			if _, ok := docExts[e.ext]; !ok {
				continue
			}
		}
		if parsed.onlyImage {
			if e.isDir {
				continue
			}
			if _, ok := imageExts[e.ext]; !ok {
				continue
			}
		}
		if parsed.extFilter != "" && e.ext != parsed.extFilter {
			continue
		}

		score := scoreEntry(e, parsed.terms)
		if score == 0 {
			continue
		}
		totalMatched++
		matches = append(matches, scored{entry: e, score: score})
	}

	slices.SortFunc(matches, func(a, b scored) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		if a.entry.modTime != b.entry.modTime {
			if a.entry.modTime > b.entry.modTime {
				return -1
			}
			return 1
		}
		return strings.Compare(a.entry.nameLower, b.entry.nameLower)
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}

	items := make([]FileItem, 0, len(matches))
	for _, m := range matches {
		e := m.entry
		items = append(items, FileItem{
			Path:    e.path,
			Name:    e.name,
			Dir:     e.dir,
			Ext:     e.ext,
			IsDir:   e.isDir,
			Size:    e.size,
			ModTime: e.modTime,
			RootID:  e.rootID,
			Score:   m.score,
		})
	}

	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
	return SearchResult{
		Items:        items,
		TotalMatched: totalMatched,
		ElapsedMs:    elapsedMs,
		Stats:        stats,
	}
}

// OpenFile opens the target file or directory using the OS default application.
func (s *Service) OpenFile(targetPath string) error {
	if _, err := os.Stat(targetPath); err != nil {
		return fmt.Errorf("文件不存在或无法访问：%w", err)
	}
	s.mu.RLock()
	hook := s.onOpenAction
	s.mu.RUnlock()
	if hook != nil {
		hook()
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", targetPath).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", targetPath).Start()
	default:
		return exec.Command("xdg-open", targetPath).Start()
	}
}

// RevealFile highlights the target file inside Finder / Windows Explorer / Linux file manager.
func (s *Service) RevealFile(targetPath string) error {
	if _, err := os.Stat(targetPath); err != nil {
		return fmt.Errorf("路径不存在：%w", err)
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", targetPath).Start()
	case "windows":
		return exec.Command("explorer", "/select,", targetPath).Start()
	default:
		dir := targetPath
		if info, err := os.Stat(targetPath); err == nil && !info.IsDir() {
			dir = filepath.Dir(targetPath)
		}
		return exec.Command("xdg-open", dir).Start()
	}
}

type parsedQuery struct {
	terms     []string
	extFilter string
	onlyDir   bool
	onlyFile  bool
	onlyDoc   bool
	onlyImage bool
}

func parseQuery(raw string, kind string) parsedQuery {
	pq := parsedQuery{}
	switch kind {
	case "dir":
		pq.onlyDir = true
	case "file":
		pq.onlyFile = true
	case "doc":
		pq.onlyDoc = true
	case "image":
		pq.onlyImage = true
	}

	for _, tok := range strings.Fields(strings.ToLower(strings.TrimSpace(raw))) {
		switch {
		case tok == "dir:" || tok == "folder:":
			pq.onlyDir = true
		case tok == "file:":
			pq.onlyFile = true
		case strings.HasPrefix(tok, "ext:") && len(tok) > 4:
			pq.extFilter = strings.TrimPrefix(tok[4:], ".")
		case strings.HasPrefix(tok, ".") && len(tok) >= 2 && len(tok) <= 8 && !strings.ContainsAny(tok[1:], "/\\."):
			pq.extFilter = tok[1:]
		default:
			pq.terms = append(pq.terms, tok)
		}
	}
	return pq
}

func scoreEntry(e *indexedEntry, terms []string) int {
	if len(terms) == 0 {
		return 1
	}
	total := 0
	for _, term := range terms {
		s := scoreSingleTerm(e, term)
		if s == 0 {
			return 0
		}
		total += s
	}
	return total / len(terms)
}

func scoreSingleTerm(e *indexedEntry, term string) int {
	// Path-qualified query (contains / or \) matches against full path.
	if strings.ContainsAny(term, `/\`) {
		normTerm := strings.ReplaceAll(term, `\`, "/")
		fullLower := filepath.ToSlash(e.dirLower) + "/" + e.nameLower
		if idx := strings.Index(fullLower, normTerm); idx >= 0 {
			return 650 - min(idx, 120)
		}
		return 0
	}

	if e.nameLower == term {
		return 1000
	}
	if strings.HasPrefix(e.nameLower, term) {
		return 900 - min(len(e.nameLower)-len(term), 80)
	}
	if idx := strings.Index(e.nameLower, term); idx >= 0 {
		return 740 - min(idx*3, 120)
	}
	if e.hasHan {
		if ps := pinyin.MatchScore(e.py, term); ps > 0 {
			return ps
		}
	}
	if idx := strings.Index(e.dirLower, term); idx >= 0 {
		return 420 - min(idx, 100)
	}
	// Fuzzy subsequence fallback for longer ASCII tokens.
	if len(term) >= 2 {
		if fs := pinyin.MatchScore(pinyin.IndexedText{Lower: e.nameLower}, term); fs > 0 {
			return fs
		}
	}
	return 0
}

func (s *Service) scanAndSaveRoot(root IndexRoot) error {
	start := time.Now()
	entries := s.walkRoot(root)

	if err := s.replaceRootInDB(root.ID, entries); err != nil {
		return err
	}

	s.mu.Lock()
	s.removeRootEntriesLocked(root.ID)
	for _, e := range entries {
		if _, exists := s.byPath[e.path]; exists {
			continue
		}
		s.byPath[e.path] = e
		s.entries = append(s.entries, e)
		if e.isDir {
			s.totalDirs++
		} else {
			s.totalFiles++
		}
	}
	s.lastIndexedAt = time.Now().Unix()
	s.lastScanMs = time.Since(start).Milliseconds()
	s.mu.Unlock()
	return nil
}

func (s *Service) walkRoot(root IndexRoot) []*indexedEntry {
	info, err := os.Stat(root.Path)
	if err != nil || !info.IsDir() {
		return nil
	}

	// Fan out top-level subdirectories across bounded worker goroutines for fast parallel scanning.
	topEntries, err := os.ReadDir(root.Path)
	if err != nil {
		return nil
	}

	var resultMu sync.Mutex
	results := make([]*indexedEntry, 0, 1024)
	subDirs := make([]string, 0, len(topEntries))

	for _, d := range topEntries {
		name := d.Name()
		fullPath := filepath.Join(root.Path, name)
		if s.isExcluded(name, fullPath) {
			continue
		}
		if d.Type()&os.ModeSymlink != 0 {
			continue
		}
		fi, err := d.Info()
		if err != nil {
			continue
		}
		entry := buildEntry(fullPath, name, root.Path, d.IsDir(), fi.Size(), fi.ModTime().Unix(), root.ID)
		results = append(results, entry)
		if d.IsDir() {
			subDirs = append(subDirs, fullPath)
		}
	}

	if len(subDirs) == 0 {
		return results
	}

	workers := min(max(runtime.NumCPU(), 2), len(subDirs), 8)
	jobs := make(chan string, len(subDirs))
	for _, sd := range subDirs {
		jobs <- sd
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			local := make([]*indexedEntry, 0, 256)
			for sub := range jobs {
				_ = filepath.WalkDir(sub, func(p string, d fs.DirEntry, walkErr error) error {
					if walkErr != nil {
						return nil
					}
					if p == sub {
						return nil
					}
					name := d.Name()
					if s.isExcluded(name, p) {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
					if d.Type()&os.ModeSymlink != 0 {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
					fi, err := d.Info()
					if err != nil {
						return nil
					}
					local = append(local, buildEntry(p, name, filepath.Dir(p), d.IsDir(), fi.Size(), fi.ModTime().Unix(), root.ID))
					return nil
				})
			}
			if len(local) > 0 {
				resultMu.Lock()
				results = append(results, local...)
				resultMu.Unlock()
			}
		}()
	}
	wg.Wait()
	return results
}

func buildEntry(fullPath, name, dir string, isDir bool, size, modTime int64, rootID string) *indexedEntry {
	nameLower := strings.ToLower(name)
	ext := ""
	if !isDir {
		ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	}
	hasHan := containsHan(name)
	var py pinyin.IndexedText
	if hasHan {
		py = pinyin.Build(name)
	}
	return &indexedEntry{
		path:      fullPath,
		name:      name,
		nameLower: nameLower,
		dir:       dir,
		dirLower:  strings.ToLower(dir),
		ext:       ext,
		isDir:     isDir,
		size:      size,
		modTime:   modTime,
		rootID:    rootID,
		hasHan:    hasHan,
		py:        py,
	}
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func (s *Service) isExcluded(name, fullPath string) bool {
	s.mu.RLock()
	_, hitName := s.excludeSet[strings.ToLower(name)]
	subPaths := s.excludePaths
	s.mu.RUnlock()
	if hitName {
		return true
	}
	if len(subPaths) > 0 {
		slashed := strings.ToLower(filepath.ToSlash(fullPath))
		for _, sub := range subPaths {
			if strings.Contains(slashed, sub) {
				return true
			}
		}
	}
	return false
}

func (s *Service) rebuildExcludeMatchersLocked() {
	s.excludeSet = make(map[string]struct{}, len(s.cfg.Excludes))
	s.excludePaths = s.excludePaths[:0]
	for _, ex := range s.cfg.Excludes {
		norm := strings.ToLower(filepath.ToSlash(strings.TrimSpace(ex)))
		if norm == "" {
			continue
		}
		if strings.Contains(norm, "/") {
			s.excludePaths = append(s.excludePaths, "/"+strings.Trim(norm, "/"))
		} else {
			s.excludeSet[norm] = struct{}{}
		}
	}
}

func (s *Service) removeRootEntriesLocked(rootID string) {
	kept := s.entries[:0]
	files, dirs := 0, 0
	for _, e := range s.entries {
		if e.rootID == rootID {
			delete(s.byPath, e.path)
			continue
		}
		kept = append(kept, e)
		if e.isDir {
			dirs++
		} else {
			files++
		}
	}
	s.entries = kept
	s.totalFiles = files
	s.totalDirs = dirs
}

func (s *Service) upsertPath(fullPath, rootID string) {
	name := filepath.Base(fullPath)
	if s.isExcluded(name, fullPath) {
		return
	}
	info, err := os.Lstat(fullPath)
	if err != nil {
		s.deletePath(fullPath)
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return
	}
	entry := buildEntry(fullPath, name, filepath.Dir(fullPath), info.IsDir(), info.Size(), info.ModTime().Unix(), rootID)

	s.mu.Lock()
	if prev, ok := s.byPath[fullPath]; ok {
		if prev.isDir != entry.isDir {
			if prev.isDir {
				s.totalDirs--
				s.totalFiles++
			} else {
				s.totalFiles--
				s.totalDirs++
			}
		}
		*prev = *entry
	} else {
		s.byPath[fullPath] = entry
		s.entries = append(s.entries, entry)
		if entry.isDir {
			s.totalDirs++
		} else {
			s.totalFiles++
		}
	}
	s.mu.Unlock()

	_, _ = s.store.DB().Exec(`
INSERT INTO file_index(path, name, name_lower, pinyin_full, pinyin_abbr, ext, dir, is_dir, size, mod_time, root_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(path) DO UPDATE SET
  name=excluded.name, name_lower=excluded.name_lower,
  pinyin_full=excluded.pinyin_full, pinyin_abbr=excluded.pinyin_abbr,
  ext=excluded.ext, dir=excluded.dir, is_dir=excluded.is_dir,
  size=excluded.size, mod_time=excluded.mod_time, root_id=excluded.root_id`,
		entry.path, entry.name, entry.nameLower, entry.py.PinyinFull, entry.py.PinyinAbbr,
		entry.ext, entry.dir, boolToInt(entry.isDir), entry.size, entry.modTime, entry.rootID)
}

func (s *Service) deletePath(fullPath string) {
	prefix := fullPath + string(filepath.Separator)
	s.mu.Lock()
	if _, ok := s.byPath[fullPath]; !ok {
		// Still check if a deleted directory had indexed children.
		hasChild := false
		for p := range s.byPath {
			if strings.HasPrefix(p, prefix) {
				hasChild = true
				break
			}
		}
		if !hasChild {
			s.mu.Unlock()
			return
		}
	}
	kept := s.entries[:0]
	files, dirs := 0, 0
	for _, e := range s.entries {
		if e.path == fullPath || strings.HasPrefix(e.path, prefix) {
			delete(s.byPath, e.path)
			continue
		}
		kept = append(kept, e)
		if e.isDir {
			dirs++
		} else {
			files++
		}
	}
	s.entries = kept
	s.totalFiles = files
	s.totalDirs = dirs
	s.mu.Unlock()

	_, _ = s.store.DB().Exec(`DELETE FROM file_index WHERE path = ? OR path LIKE ?`, fullPath, prefix+"%")
}

func (s *Service) loadConfig(overrideDefaults []string) error {
	var raw string
	err := s.store.DB().QueryRow(`SELECT value FROM settings WHERE key = 'filesearch_config'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		roots := buildDefaultRoots(overrideDefaults)
		s.cfg = Config{
			Roots:    roots,
			Excludes: slices.Clone(defaultExcludes),
		}
		s.rebuildExcludeMatchersLocked()
		return s.saveConfigLocked()
	}
	if err != nil {
		return err
	}
	var loaded Config
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return err
	}
	if len(loaded.Excludes) == 0 {
		loaded.Excludes = slices.Clone(defaultExcludes)
	}
	s.cfg = loaded
	s.rebuildExcludeMatchersLocked()
	return nil
}

func (s *Service) saveConfigLocked() error {
	b, err := json.Marshal(s.cfg)
	if err != nil {
		return err
	}
	_, err = s.store.DB().Exec(`
INSERT INTO settings(key, value, updated_at) VALUES ('filesearch_config', ?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		string(b), time.Now().Unix())
	return err
}

func (s *Service) loadCacheFromDB() error {
	rows, err := s.store.DB().Query(`
SELECT path, name, name_lower, pinyin_full, pinyin_abbr, ext, dir, is_dir, size, mod_time, root_id
FROM file_index`)
	if err != nil {
		return err
	}
	defer rows.Close()

	entries := make([]*indexedEntry, 0, 1024)
	byPath := make(map[string]*indexedEntry, 1024)
	files, dirs := 0, 0
	for rows.Next() {
		var e indexedEntry
		var isDirInt int
		var pyFull, pyAbbr string
		if err := rows.Scan(&e.path, &e.name, &e.nameLower, &pyFull, &pyAbbr, &e.ext, &e.dir, &isDirInt, &e.size, &e.modTime, &e.rootID); err != nil {
			return err
		}
		e.isDir = isDirInt == 1
		e.dirLower = strings.ToLower(e.dir)
		e.hasHan = containsHan(e.name)
		if e.hasHan {
			// Rebuild bounded polyphone variants cleanly for Han filenames on load.
			e.py = pinyin.Build(e.name)
		}
		ptr := &e
		entries = append(entries, ptr)
		byPath[e.path] = ptr
		if e.isDir {
			dirs++
		} else {
			files++
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	s.entries = entries
	s.byPath = byPath
	s.totalFiles = files
	s.totalDirs = dirs
	s.mu.Unlock()
	return nil
}

func (s *Service) replaceRootInDB(rootID string, entries []*indexedEntry) error {
	tx, err := s.store.DB().Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM file_index WHERE root_id = ?`, rootID); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := insertBatch(tx, entries); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func insertBatch(tx *sql.Tx, entries []*indexedEntry) error {
	stmt, err := tx.Prepare(`
INSERT OR REPLACE INTO file_index(path, name, name_lower, pinyin_full, pinyin_abbr, ext, dir, is_dir, size, mod_time, root_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, e := range entries {
		if _, err := stmt.Exec(
			e.path, e.name, e.nameLower, e.py.PinyinFull, e.py.PinyinAbbr,
			e.ext, e.dir, boolToInt(e.isDir), e.size, e.modTime, e.rootID,
		); err != nil {
			return err
		}
	}
	return nil
}

func buildDefaultRoots(override []string) []IndexRoot {
	var candidates []string
	if len(override) > 0 {
		candidates = override
	} else if home, err := os.UserHomeDir(); err == nil {
		candidates = []string{
			filepath.Join(home, "Desktop"),
			filepath.Join(home, "Documents"),
			filepath.Join(home, "Downloads"),
		}
	}
	roots := make([]IndexRoot, 0, len(candidates))
	for _, c := range candidates {
		cleaned, err := normalizeExistingDir(c)
		if err != nil {
			continue
		}
		roots = append(roots, IndexRoot{
			ID:   rootIDOf(cleaned),
			Name: rootDisplayName(cleaned),
			Path: cleaned,
		})
	}
	return roots
}

func normalizeExistingDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("目录路径不能为空")
	}
	if strings.HasPrefix(trimmed, "~/") || trimmed == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			if trimmed == "~" {
				trimmed = home
			} else {
				trimmed = filepath.Join(home, trimmed[2:])
			}
		}
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("无效目录路径：%w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("目录不存在或无访问权限：%w", err)
	}
	if !info.IsDir() {
		return "", errors.New("所选路径不是文件夹")
	}
	return filepath.Clean(abs), nil
}

func rootIDOf(absPath string) string {
	sum := sha1.Sum([]byte(strings.ToLower(absPath)))
	return hex.EncodeToString(sum[:6])
}

func rootDisplayName(absPath string) string {
	base := filepath.Base(absPath)
	if base == "" || base == string(filepath.Separator) {
		return absPath
	}
	return base
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
