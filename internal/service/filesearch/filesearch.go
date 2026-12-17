package filesearch

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	Path    string `json:"path"`
	Name    string `json:"name"`
	Dir     string `json:"dir"`
	Ext     string `json:"ext"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
	RootID  string `json:"rootId"`
	Score   int    `json:"score"`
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
	path        string
	name        string
	nameLower   string
	dir         string
	dirLower    string
	ext         string
	isDir       bool
	size        int64
	modTime     int64
	rootID      string
	hasHan      bool
	nameMask    uint32
	allCharMask uint32
	py          pinyin.IndexedText
}

type excludeSnapshot struct {
	names map[string]struct{}
	paths []string
}

func (ex *excludeSnapshot) match(name, fullPath string) bool {
	if _, hit := ex.names[strings.ToLower(name)]; hit {
		return true
	}
	if len(ex.paths) > 0 {
		slashed := strings.ToLower(filepath.ToSlash(fullPath))
		for _, sub := range ex.paths {
			if strings.Contains(slashed, sub) {
				return true
			}
		}
	}
	return false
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

// Service implements cross-platform Go file indexing, real-time watching, and sub-millisecond search.
type Service struct {
	store   *store.Store
	watcher Watcher

	mu            sync.RWMutex
	cfg           Config
	excludeSnap   *excludeSnapshot
	idx           *memIndex
	lastIndexedAt int64
	lastScanMs    int64
	indexing      atomic.Bool

	walMu   sync.Mutex
	walFile *os.File
	walOps  int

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

// New initializes FileSearchService, restores cached index from binary snapshot (or SQLite fallback),
// and optionally starts scanning/watching.
func New(st *store.Store, opts Options) (*Service, error) {
	s := &Service{
		store:       st,
		watcher:     opts.Watcher,
		idx:         newMemIndex(64),
		excludeSnap: &excludeSnapshot{},
		watchStops:  make(map[string]context.CancelFunc),
	}
	if err := s.loadConfig(opts.DefaultRoots); err != nil {
		return nil, err
	}
	if err := s.loadCache(); err != nil {
		return nil, err
	}
	if !opts.SkipAutoScan {
		s.mu.RLock()
		empty := s.idx.liveCount == 0 && len(s.cfg.Roots) > 0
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

// Close stops all active file watchers and closes the incremental WAL file cleanly.
func (s *Service) Close() {
	s.watchMu.Lock()
	for id, stop := range s.watchStops {
		stop()
		delete(s.watchStops, id)
	}
	s.watchMu.Unlock()

	s.walMu.Lock()
	if s.walFile != nil {
		_ = s.walFile.Close()
		s.walFile = nil
	}
	s.walMu.Unlock()
}

// GetStats returns index totals, indexing status, and configured roots/exclusions.
func (s *Service) GetStats() IndexStats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return IndexStats{
		TotalEntries:  s.idx.liveCount,
		TotalFiles:    s.idx.totalFiles,
		TotalDirs:     s.idx.totalDirs,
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

// RemoveRoot removes an indexed directory from config, memory index, snapshot cache, and watcher.
func (s *Service) RemoveRoot(rootID string) (IndexStats, error) {
	s.mu.Lock()
	idxPos := slices.IndexFunc(s.cfg.Roots, func(r IndexRoot) bool { return r.ID == rootID })
	if idxPos < 0 {
		s.mu.Unlock()
		return s.GetStats(), errors.New("未找到指定索引目录")
	}
	s.cfg.Roots = slices.Delete(s.cfg.Roots, idxPos, idxPos+1)
	if err := s.saveConfigLocked(); err != nil {
		s.mu.Unlock()
		return s.GetStats(), err
	}
	kept := make([]*indexedEntry, 0, s.idx.liveCount)
	for _, e := range s.idx.slots {
		if e != nil && e.rootID != rootID {
			kept = append(kept, e)
		}
	}
	newIdx := buildMemIndex(kept)
	s.idx = newIdx
	s.mu.Unlock()

	s.stopWatcherForRoot(rootID)
	_ = s.writeIndexSnapshot(newIdx)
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

// RebuildIndex rescans all configured roots concurrently and persists a compact binary snapshot
// without clobbering roots concurrently added or removed while a scan is in flight.
func (s *Service) RebuildIndex() error {
	if !s.indexing.CompareAndSwap(false, true) {
		return nil
	}
	defer s.indexing.Store(false)

	start := time.Now()
	s.mu.RLock()
	roots := slices.Clone(s.cfg.Roots)
	exSnap := s.excludeSnap
	s.mu.RUnlock()

	perRoot := make(map[string][]*indexedEntry, len(roots))
	scannedRoots := make(map[string]bool, len(roots))
	for _, root := range roots {
		perRoot[root.ID] = s.walkRoot(root, exSnap)
		scannedRoots[root.ID] = true
	}

	now := time.Now().Unix()
	elapsedMs := time.Since(start).Milliseconds()

	s.mu.Lock()
	activeRoots := make(map[string]bool, len(s.cfg.Roots))
	for _, r := range s.cfg.Roots {
		activeRoots[r.ID] = true
	}

	merged := make([]*indexedEntry, 0, s.idx.liveCount+1024)
	// Preserve entries belonging to roots concurrently added while this rebuild was walking.
	for _, e := range s.idx.slots {
		if e != nil && activeRoots[e.rootID] && !scannedRoots[e.rootID] {
			merged = append(merged, e)
		}
	}
	// Apply freshly scanned entries for roots that remain active.
	for _, root := range roots {
		if !activeRoots[root.ID] {
			continue
		}
		merged = append(merged, perRoot[root.ID]...)
	}

	newIdx := buildMemIndex(merged)
	s.idx = newIdx
	s.lastIndexedAt = now
	s.lastScanMs = elapsedMs
	s.mu.Unlock()

	if err := s.writeIndexSnapshot(newIdx); err != nil {
		return err
	}

	s.startAllWatchers()
	return nil
}

// Search performs Everything-style instant search across the inverted in-memory index.
func (s *Service) Search(req SearchQuery) SearchResult {
	start := time.Now()
	limit := req.Limit
	if limit <= 0 || limit > 200 {
		limit = 80
	}

	parsed := parseQuery(req.Query, req.Kind)

	s.mu.RLock()
	idx := s.idx
	items, totalMatched := idx.search(parsed, limit)
	stats := IndexStats{
		TotalEntries:  idx.liveCount,
		TotalFiles:    idx.totalFiles,
		TotalDirs:     idx.totalDirs,
		Indexing:      s.indexing.Load(),
		LastIndexedAt: s.lastIndexedAt,
		LastScanMs:    s.lastScanMs,
		Roots:         slices.Clone(s.cfg.Roots),
		Excludes:      slices.Clone(s.cfg.Excludes),
	}
	s.mu.RUnlock()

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

type parsedTerm struct {
	raw      string
	normPath string
	isPath   bool
	mask     uint32
}

type parsedQuery struct {
	terms        []parsedTerm
	combinedMask uint32
	extFilter    string
	onlyDir      bool
	onlyFile     bool
	onlyDoc      bool
	onlyImage    bool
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
			isPath := strings.ContainsAny(tok, `/\`)
			normPath := ""
			if isPath {
				normPath = strings.ReplaceAll(tok, `\`, "/")
			}
			mask := pinyin.CharMask(tok)
			pq.terms = append(pq.terms, parsedTerm{
				raw:      tok,
				normPath: normPath,
				isPath:   isPath,
				mask:     mask,
			})
			pq.combinedMask |= mask
		}
	}
	return pq
}

func (s *Service) scanAndSaveRoot(root IndexRoot) error {
	start := time.Now()
	s.mu.RLock()
	exSnap := s.excludeSnap
	s.mu.RUnlock()

	entries := s.walkRoot(root, exSnap)

	s.mu.Lock()
	merged := make([]*indexedEntry, 0, s.idx.liveCount+len(entries))
	for _, e := range s.idx.slots {
		if e != nil && e.rootID != root.ID {
			merged = append(merged, e)
		}
	}
	merged = append(merged, entries...)
	newIdx := buildMemIndex(merged)
	s.idx = newIdx
	s.lastIndexedAt = time.Now().Unix()
	s.lastScanMs = time.Since(start).Milliseconds()
	s.mu.Unlock()

	return s.writeIndexSnapshot(newIdx)
}

// walkRoot uses an immutable lock-free exclude snapshot and dynamic parallel directory traversal
// across bounded workers so deeply nested single subtrees still saturate all CPU/NVMe queues.
func (s *Service) walkRoot(root IndexRoot, exSnap *excludeSnapshot) []*indexedEntry {
	info, err := os.Stat(root.Path)
	if err != nil || !info.IsDir() {
		return nil
	}

	topEntries, err := os.ReadDir(root.Path)
	if err != nil {
		return nil
	}

	var resultMu sync.Mutex
	results := make([]*indexedEntry, 0, 1024)
	initialDirs := make([]string, 0, len(topEntries))

	for _, d := range topEntries {
		name := d.Name()
		fullPath := filepath.Join(root.Path, name)
		if exSnap.match(name, fullPath) {
			continue
		}
		if d.Type()&os.ModeSymlink != 0 {
			continue
		}
		fi, err := d.Info()
		if err != nil {
			continue
		}
		results = append(results, buildEntry(fullPath, name, root.Path, d.IsDir(), fi.Size(), fi.ModTime().Unix(), root.ID))
		if d.IsDir() {
			initialDirs = append(initialDirs, fullPath)
		}
	}

	if len(initialDirs) == 0 {
		return results
	}

	workers := min(max(runtime.NumCPU()*2, 4), 16)
	var queueMu sync.Mutex
	queue := initialDirs
	active := 0
	cond := sync.NewCond(&queueMu)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			local := make([]*indexedEntry, 0, 256)
			for {
				queueMu.Lock()
				for len(queue) == 0 && active > 0 {
					cond.Wait()
				}
				if len(queue) == 0 {
					queueMu.Unlock()
					break
				}
				// Pop from tail (LIFO keeps directory cache hot).
				dir := queue[len(queue)-1]
				queue = queue[:len(queue)-1]
				active++
				queueMu.Unlock()

				dirEntries, readErr := os.ReadDir(dir)
				var discoveredDirs []string
				if readErr == nil {
					for _, d := range dirEntries {
						name := d.Name()
						p := filepath.Join(dir, name)
						if exSnap.match(name, p) {
							continue
						}
						if d.Type()&os.ModeSymlink != 0 {
							continue
						}
						fi, err := d.Info()
						if err != nil {
							continue
						}
						isDir := d.IsDir()
						local = append(local, buildEntry(p, name, dir, isDir, fi.Size(), fi.ModTime().Unix(), root.ID))
						if isDir {
							discoveredDirs = append(discoveredDirs, p)
						}
					}
				}

				queueMu.Lock()
				if len(discoveredDirs) > 0 {
					queue = append(queue, discoveredDirs...)
					cond.Broadcast()
				}
				active--
				if active == 0 && len(queue) == 0 {
					cond.Broadcast()
				}
				queueMu.Unlock()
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
	e := &indexedEntry{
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
	computeEntryMasks(e)
	return e
}

func containsHan(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			for _, r := range s[i:] {
				if (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && unicode.Is(unicode.Han, r)) {
					return true
				}
			}
			return false
		}
	}
	return false
}

func (s *Service) isExcluded(name, fullPath string) bool {
	s.mu.RLock()
	ex := s.excludeSnap
	s.mu.RUnlock()
	return ex.match(name, fullPath)
}

func (s *Service) rebuildExcludeMatchersLocked() {
	names := make(map[string]struct{}, len(s.cfg.Excludes))
	paths := make([]string, 0, 4)
	for _, ex := range s.cfg.Excludes {
		norm := strings.ToLower(filepath.ToSlash(strings.TrimSpace(ex)))
		if norm == "" {
			continue
		}
		if strings.Contains(norm, "/") {
			paths = append(paths, "/"+strings.Trim(norm, "/"))
		} else {
			names[norm] = struct{}{}
		}
	}
	s.excludeSnap = &excludeSnapshot{names: names, paths: paths}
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

	var compacted *memIndex
	s.mu.Lock()
	s.idx.upsert(entry)
	if s.idx.shouldCompact() {
		compacted = buildMemIndex(s.idx.allLiveEntries())
		s.idx = compacted
	}
	s.mu.Unlock()

	if compacted != nil {
		_ = s.writeIndexSnapshot(compacted)
		return
	}
	s.appendWALUpsert(entry)
	s.maybeCompactWAL()
}

func (s *Service) deletePath(fullPath string) {
	var compacted *memIndex
	s.mu.Lock()
	removed, _ := s.idx.deletePath(fullPath)
	if removed && s.idx.shouldCompact() {
		compacted = buildMemIndex(s.idx.allLiveEntries())
		s.idx = compacted
	}
	s.mu.Unlock()

	if !removed {
		return
	}
	if compacted != nil {
		_ = s.writeIndexSnapshot(compacted)
		return
	}
	s.appendWALDelete(fullPath)
	s.maybeCompactWAL()
}

func (s *Service) maybeCompactWAL() {
	s.walMu.Lock()
	need := s.walOps >= 10000
	s.walMu.Unlock()
	if !need {
		return
	}
	s.mu.RLock()
	live := s.idx.allLiveEntries()
	s.mu.RUnlock()
	_ = s.writeIndexSnapshot(buildMemIndex(live))
}

func (s *Service) replaceAllEntries(entries []*indexedEntry) {
	newIdx := buildMemIndex(entries)
	s.mu.Lock()
	s.idx = newIdx
	s.mu.Unlock()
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

// loadCache tries the ultra-fast binary snapshot first, falling back seamlessly to legacy SQLite file_index.
func (s *Service) loadCache() error {
	if idx, ok, err := s.loadSnapshotFile(); err == nil && ok {
		s.mu.Lock()
		s.idx = idx
		s.mu.Unlock()
		return nil
	}
	return s.loadLegacyCacheFromDB()
}

func (s *Service) loadLegacyCacheFromDB() error {
	rows, err := s.store.DB().Query(`
SELECT path, name, name_lower, pinyin_full, pinyin_abbr, ext, dir, is_dir, size, mod_time, root_id
FROM file_index`)
	if err != nil {
		return err
	}
	defer rows.Close()

	entries := make([]*indexedEntry, 0, 1024)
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
			e.py = pinyin.Build(e.name)
		}
		computeEntryMasks(&e)
		ptr := &e
		entries = append(entries, ptr)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}

	idx := buildMemIndex(entries)
	s.mu.Lock()
	s.idx = idx
	s.mu.Unlock()
	// Upgrade legacy SQLite cache into fast binary snapshot automatically.
	_ = s.writeIndexSnapshot(idx)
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
