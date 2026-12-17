package filesearch

import (
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/local/mybox/internal/pinyin"
)

type recentSnapshot struct {
	all   []*indexedEntry
	file  []*indexedEntry
	dir   []*indexedEntry
	doc   []*indexedEntry
	image []*indexedEntry
}

// csrTrigrams stores the immutable bulk trigram inverted index in three flat slices
// (Compressed Sparse Row) so it can be serialized/loaded in milliseconds with near-zero GC overhead.
type csrTrigrams struct {
	keys     []uint32 // sorted ascending unique 3-byte trigrams
	offsets  []uint32 // len = len(keys)+1; postings for keys[i] are postings[offsets[i]:offsets[i+1]]
	postings []uint32 // strictly ascending slot IDs per trigram
}

func (c *csrTrigrams) lookup(tri uint32) []uint32 {
	if len(c.keys) == 0 {
		return nil
	}
	lo, hi := 0, len(c.keys)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if c.keys[mid] < tri {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(c.keys) && c.keys[lo] == tri {
		return c.postings[c.offsets[lo]:c.offsets[lo+1]]
	}
	return nil
}

// memIndex is an Everything-class in-memory inverted index supporting:
// - O(1) path lookup and file deletion via monotonic uint32 slot IDs
// - O(subtree) directory deletion via childrenByDir adjacency list
// - Flat CSR 3-byte trigram posting lists + tiny delta map for incremental updates
// - Extension & kind posting lists (byExt, dirIDs, docIDs, imageIDs)
// - 32-bit character presence bitmasks for 1-cycle rejection on short/fuzzy queries
// - Lock-free atomic top-200 recency cache for instant O(1) empty-query results
type memIndex struct {
	slots         []*indexedEntry
	byPath        map[string]uint32
	childrenByDir map[string][]uint32

	csr           csrTrigrams
	deltaTrigrams map[uint32][]uint32
	byExt         map[string][]uint32
	dirIDs        []uint32
	docIDs        []uint32
	imageIDs      []uint32

	totalFiles int
	totalDirs  int
	liveCount  int

	// Cached top-200 most recently modified entries per kind (race-free under RLock via atomic.Pointer).
	recent atomic.Pointer[recentSnapshot]
}

func newMemIndex(capHint int) *memIndex {
	if capHint < 64 {
		capHint = 64
	}
	return &memIndex{
		slots:         make([]*indexedEntry, 0, capHint),
		byPath:        make(map[string]uint32, capHint),
		childrenByDir: make(map[string][]uint32, max(capHint/16, 64)),
		byExt:         make(map[string][]uint32, 64),
	}
}

func buildMemIndex(entries []*indexedEntry) *memIndex {
	idx := newMemIndex(len(entries))
	// Build dynamic trigram lists temporarily, then freeze into compact flat CSR for instant persistence & zero GC scan.
	tempTri := make(map[uint32][]uint32, min(len(entries)*2, 32768))
	var triScratch [128]uint32

	for _, e := range entries {
		if e == nil {
			continue
		}
		if _, dup := idx.byPath[e.path]; dup {
			continue
		}
		id := idx.appendSlotOnly(e)
		tris := collectEntryTrigrams(e, triScratch[:0])
		for _, tri := range tris {
			tempTri[tri] = append(tempTri[tri], id)
		}
	}

	// Freeze tempTri into sorted flat CSR arrays.
	keys := make([]uint32, 0, len(tempTri))
	totalPostings := 0
	for k, pl := range tempTri {
		keys = append(keys, k)
		totalPostings += len(pl)
	}
	slices.Sort(keys)

	offsets := make([]uint32, len(keys)+1)
	postings := make([]uint32, totalPostings)
	pos := 0
	for i, k := range keys {
		offsets[i] = uint32(pos)
		pl := tempTri[k]
		copy(postings[pos:], pl)
		pos += len(pl)
	}
	offsets[len(keys)] = uint32(pos)

	idx.csr = csrTrigrams{
		keys:     keys,
		offsets:  offsets,
		postings: postings,
	}
	return idx
}

func (idx *memIndex) appendSlotOnly(e *indexedEntry) uint32 {
	id := uint32(len(idx.slots))
	idx.slots = append(idx.slots, e)
	idx.byPath[e.path] = id
	idx.childrenByDir[e.dir] = append(idx.childrenByDir[e.dir], id)
	idx.liveCount++
	if e.isDir {
		idx.totalDirs++
		idx.dirIDs = append(idx.dirIDs, id)
	} else {
		idx.totalFiles++
		if e.ext != "" {
			idx.byExt[e.ext] = append(idx.byExt[e.ext], id)
			if _, ok := docExts[e.ext]; ok {
				idx.docIDs = append(idx.docIDs, id)
			}
			if _, ok := imageExts[e.ext]; ok {
				idx.imageIDs = append(idx.imageIDs, id)
			}
		}
	}
	return id
}

func (idx *memIndex) appendDelta(e *indexedEntry, triScratch []uint32) uint32 {
	id := idx.appendSlotOnly(e)
	if idx.deltaTrigrams == nil {
		idx.deltaTrigrams = make(map[uint32][]uint32, 256)
	}
	tris := collectEntryTrigrams(e, triScratch[:0])
	for _, tri := range tris {
		idx.deltaTrigrams[tri] = append(idx.deltaTrigrams[tri], id)
	}
	idx.recent.Store(nil)
	return id
}

// lookupTrigram returns the sorted posting list(s) for tri (CSR + optional delta overlay).
func (idx *memIndex) lookupTrigram(tri uint32) []uint32 {
	base := idx.csr.lookup(tri)
	if len(idx.deltaTrigrams) == 0 {
		return base
	}
	delta := idx.deltaTrigrams[tri]
	if len(delta) == 0 {
		return base
	}
	if len(base) == 0 {
		return delta
	}
	// Since slot IDs are strictly monotonic, all delta IDs are > all CSR IDs.
	merged := make([]uint32, len(base)+len(delta))
	copy(merged, base)
	copy(merged[len(base):], delta)
	return merged
}

// upsert inserts or replaces an entry in O(1) amortized time while keeping posting lists strictly sorted.
func (idx *memIndex) upsert(e *indexedEntry) {
	if oldID, ok := idx.byPath[e.path]; ok {
		old := idx.slots[oldID]
		if old != nil {
			if old.name == e.name && old.dir == e.dir && old.ext == e.ext && old.isDir == e.isDir && old.rootID == e.rootID {
				old.size = e.size
				old.modTime = e.modTime
				idx.recent.Store(nil)
				return
			}
			idx.tombstoneSlot(oldID, old)
		}
	}
	var scratch [128]uint32
	idx.appendDelta(e, scratch[:0])
}

func (idx *memIndex) tombstoneSlot(id uint32, e *indexedEntry) {
	idx.slots[id] = nil
	delete(idx.byPath, e.path)
	idx.liveCount--
	if e.isDir {
		idx.totalDirs--
	} else {
		idx.totalFiles--
	}
	if children := idx.childrenByDir[e.dir]; len(children) > 0 {
		for i, cid := range children {
			if cid == id {
				last := len(children) - 1
				children[i] = children[last]
				children = children[:last]
				break
			}
		}
		if len(children) == 0 {
			delete(idx.childrenByDir, e.dir)
		} else {
			idx.childrenByDir[e.dir] = children
		}
	}
	idx.recent.Store(nil)
}

// deletePath removes a file in O(1) or a directory subtree in O(subtree).
func (idx *memIndex) deletePath(fullPath string) (removed bool, wasDir bool) {
	if id, ok := idx.byPath[fullPath]; ok {
		e := idx.slots[id]
		if e != nil {
			wasDir = e.isDir
			idx.tombstoneSlot(id, e)
			removed = true
		}
	}
	if wasDir || len(idx.childrenByDir[fullPath]) > 0 {
		queue := []string{fullPath}
		for len(queue) > 0 {
			dir := queue[0]
			queue = queue[1:]
			children := idx.childrenByDir[dir]
			if len(children) == 0 {
				continue
			}
			cp := slices.Clone(children)
			delete(idx.childrenByDir, dir)
			for _, cid := range cp {
				ce := idx.slots[cid]
				if ce == nil {
					continue
				}
				removed = true
				wasDir = true
				if ce.isDir {
					queue = append(queue, ce.path)
				}
				idx.slots[cid] = nil
				delete(idx.byPath, ce.path)
				idx.liveCount--
				if ce.isDir {
					idx.totalDirs--
				} else {
					idx.totalFiles--
				}
			}
		}
		if removed {
			idx.recent.Store(nil)
		}
	}
	return removed, wasDir
}

func (idx *memIndex) allLiveEntries() []*indexedEntry {
	out := make([]*indexedEntry, 0, idx.liveCount)
	for _, e := range idx.slots {
		if e != nil {
			out = append(out, e)
		}
	}
	return out
}

func (idx *memIndex) shouldCompact() bool {
	return len(idx.slots) > 4096 && idx.liveCount*10 < len(idx.slots)*7
}

func (idx *memIndex) ensureRecentCache() *recentSnapshot {
	if snap := idx.recent.Load(); snap != nil {
		return snap
	}
	const topN = 200
	var allH, fileH, dirH, docH, imgH recencyHeap
	for _, e := range idx.slots {
		if e == nil {
			continue
		}
		allH.push(e, topN)
		if e.isDir {
			dirH.push(e, topN)
		} else {
			fileH.push(e, topN)
			if e.ext != "" {
				if _, ok := docExts[e.ext]; ok {
					docH.push(e, topN)
				}
				if _, ok := imageExts[e.ext]; ok {
					imgH.push(e, topN)
				}
			}
		}
	}
	snap := &recentSnapshot{
		all:   allH.sortedDesc(),
		file:  fileH.sortedDesc(),
		dir:   dirH.sortedDesc(),
		doc:   docH.sortedDesc(),
		image: imgH.sortedDesc(),
	}
	idx.recent.Store(snap)
	return snap
}

// collectEntryTrigrams extracts deduplicated 3-byte trigrams from searchable text fields.
func collectEntryTrigrams(e *indexedEntry, out []uint32) []uint32 {
	out = appendTrigrams(out, e.nameLower)
	if e.hasHan {
		out = appendTrigrams(out, e.py.PinyinAbbr)
		out = appendTrigrams(out, e.py.PinyinFull)
		for _, a := range e.py.AltAbbrs {
			out = appendTrigrams(out, a)
		}
		for _, f := range e.py.AltFulls {
			out = appendTrigrams(out, f)
		}
	}
	out = appendTrigrams(out, e.dirLower)
	if len(out) <= 1 {
		return out
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func appendTrigrams(out []uint32, s string) []uint32 {
	n := len(s)
	if n < 3 {
		return out
	}
	for i := 0; i <= n-3; i++ {
		tri := uint32(s[i])<<16 | uint32(s[i+1])<<8 | uint32(s[i+2])
		out = append(out, tri)
	}
	return out
}

func queryTrigrams(term string) []uint32 {
	if len(term) < 3 {
		return nil
	}
	out := make([]uint32, 0, len(term)-2)
	out = appendTrigrams(out, term)
	if len(out) > 1 {
		slices.Sort(out)
		out = slices.Compact(out)
	}
	return out
}

// intersectSorted intersects two strictly ascending uint32 slices into dst.
func intersectSorted(a, b, dst []uint32) []uint32 {
	dst = dst[:0]
	if len(a) == 0 || len(b) == 0 {
		return dst
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b) > len(a)*8 {
		bi := 0
		for _, av := range a {
			step := 1
			for bi+step < len(b) && b[bi+step] < av {
				bi += step
				step <<= 1
			}
			hi := min(bi+step+1, len(b))
			lo := bi
			for lo < hi {
				mid := int(uint(lo+hi) >> 1)
				if b[mid] < av {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
			bi = lo
			if bi >= len(b) {
				break
			}
			if b[bi] == av {
				dst = append(dst, av)
				bi++
			}
		}
		return dst
	}

	i, j := 0, 0
	for i < len(a) && j < len(b) {
		av, bv := a[i], b[j]
		if av == bv {
			dst = append(dst, av)
			i++
			j++
		} else if av < bv {
			i++
		} else {
			j++
		}
	}
	return dst
}

// search executes the full Everything-style query using inverted postings + Top-K min-heap.
func (idx *memIndex) search(parsed parsedQuery, limit int) (items []FileItem, totalMatched int) {
	// 1. O(1) fast path for empty query without ext filter.
	if len(parsed.terms) == 0 && parsed.extFilter == "" {
		snap := idx.ensureRecentCache()
		var cached []*indexedEntry
		switch {
		case parsed.onlyDir:
			cached = snap.dir
			totalMatched = idx.totalDirs
		case parsed.onlyDoc:
			cached = snap.doc
			totalMatched = idx.countLive(idx.docIDs)
		case parsed.onlyImage:
			cached = snap.image
			totalMatched = idx.countLive(idx.imageIDs)
		case parsed.onlyFile:
			cached = snap.file
			totalMatched = idx.totalFiles
		default:
			cached = snap.all
			totalMatched = idx.liveCount
		}
		n := min(len(cached), limit)
		items = make([]FileItem, n)
		for i := 0; i < n; i++ {
			items[i] = entryToFileItem(cached[i], 1)
		}
		return items, totalMatched
	}

	// 2. Narrow candidate set via structural filters (ext / kind).
	var basePostings []uint32
	hasBase := false
	if parsed.extFilter != "" {
		if parsed.onlyDir {
			return nil, 0
		}
		if parsed.onlyDoc {
			if _, ok := docExts[parsed.extFilter]; !ok {
				return nil, 0
			}
		}
		if parsed.onlyImage {
			if _, ok := imageExts[parsed.extFilter]; !ok {
				return nil, 0
			}
		}
		basePostings = idx.byExt[parsed.extFilter]
		if len(basePostings) == 0 {
			return nil, 0
		}
		hasBase = true
	} else if parsed.onlyDir {
		basePostings = idx.dirIDs
		hasBase = true
	} else if parsed.onlyDoc {
		basePostings = idx.docIDs
		hasBase = true
	} else if parsed.onlyImage {
		basePostings = idx.imageIDs
		hasBase = true
	}

	if len(parsed.terms) == 0 {
		return idx.scorePostingList(basePostings, parsed, limit, true)
	}

	// 3. Collect trigram posting lists for terms of length >= 3.
	var postings [][]uint32
	if hasBase {
		postings = append(postings, basePostings)
	}
	trigramMissing := false
	usedTrigrams := false
	for _, t := range parsed.terms {
		if t.isPath {
			for _, part := range strings.Split(t.normPath, "/") {
				if len(part) < 3 {
					continue
				}
				usedTrigrams = true
				for _, tri := range queryTrigrams(part) {
					pl := idx.lookupTrigram(tri)
					if len(pl) == 0 {
						trigramMissing = true
						break
					}
					postings = append(postings, pl)
				}
				if trigramMissing {
					break
				}
			}
			continue
		}
		if len(t.raw) >= 3 {
			usedTrigrams = true
			for _, tri := range queryTrigrams(t.raw) {
				pl := idx.lookupTrigram(tri)
				if len(pl) == 0 {
					trigramMissing = true
					break
				}
				postings = append(postings, pl)
			}
		}
	}

	// 4. Fast trigram-intersected candidate path.
	if usedTrigrams && !trigramMissing && len(postings) > 0 {
		slices.SortFunc(postings, func(a, b []uint32) int { return len(a) - len(b) })

		var cand []uint32
		if len(postings) == 1 {
			cand = postings[0]
		} else {
			bufA := make([]uint32, 0, min(len(postings[0]), 4096))
			bufB := make([]uint32, 0, min(len(postings[0]), 4096))
			cand = intersectSorted(postings[0], postings[1], bufA)
			for i := 2; i < len(postings) && len(cand) > 0; i++ {
				if i%2 == 0 {
					cand = intersectSorted(cand, postings[i], bufB)
				} else {
					cand = intersectSorted(cand, postings[i], bufA)
				}
			}
		}

		if len(cand) > 0 {
			items, totalMatched = idx.scorePostingList(cand, parsed, limit, hasBase)
			if totalMatched > 0 {
				return items, totalMatched
			}
		}
	}

	// 5. Fallback for short terms (<3 bytes) or non-contiguous fuzzy subsequences.
	if hasBase {
		return idx.scorePostingList(basePostings, parsed, limit, true)
	}
	return idx.scoreAllSlots(parsed, limit)
}

func (idx *memIndex) countLive(ids []uint32) int {
	n := 0
	slots := idx.slots
	for _, id := range ids {
		if int(id) < len(slots) && slots[id] != nil {
			n++
		}
	}
	return n
}

func (idx *memIndex) scorePostingList(ids []uint32, parsed parsedQuery, limit int, kindPreFiltered bool) ([]FileItem, int) {
	slots := idx.slots
	var h scoredHeap
	h.items = make([]scoredEntry, 0, limit)
	totalMatched := 0
	reqMask := parsed.combinedMask

	for _, id := range ids {
		if int(id) >= len(slots) {
			continue
		}
		e := slots[id]
		if e == nil {
			continue
		}
		if !kindPreFiltered && !matchesFilters(e, parsed) {
			continue
		}
		if kindPreFiltered && parsed.onlyFile && e.isDir {
			continue
		}
		if reqMask != 0 && (e.allCharMask&reqMask) != reqMask {
			continue
		}
		score := scoreEntryFast(e, parsed.terms)
		if score == 0 {
			continue
		}
		totalMatched++
		h.push(scoredEntry{entry: e, score: score}, limit)
	}

	return h.toFileItems(), totalMatched
}

func (idx *memIndex) scoreAllSlots(parsed parsedQuery, limit int) ([]FileItem, int) {
	var h scoredHeap
	h.items = make([]scoredEntry, 0, limit)
	totalMatched := 0
	reqMask := parsed.combinedMask

	for _, e := range idx.slots {
		if e == nil {
			continue
		}
		if !matchesFilters(e, parsed) {
			continue
		}
		if reqMask != 0 && (e.allCharMask&reqMask) != reqMask {
			continue
		}
		score := scoreEntryFast(e, parsed.terms)
		if score == 0 {
			continue
		}
		totalMatched++
		h.push(scoredEntry{entry: e, score: score}, limit)
	}
	return h.toFileItems(), totalMatched
}

func matchesFilters(e *indexedEntry, parsed parsedQuery) bool {
	if parsed.onlyDir && !e.isDir {
		return false
	}
	if parsed.onlyFile && e.isDir {
		return false
	}
	if parsed.onlyDoc {
		if e.isDir {
			return false
		}
		if _, ok := docExts[e.ext]; !ok {
			return false
		}
	}
	if parsed.onlyImage {
		if e.isDir {
			return false
		}
		if _, ok := imageExts[e.ext]; !ok {
			return false
		}
	}
	if parsed.extFilter != "" && e.ext != parsed.extFilter {
		return false
	}
	return true
}

func entryToFileItem(e *indexedEntry, score int) FileItem {
	return FileItem{
		Path:    e.path,
		Name:    e.name,
		Dir:     e.dir,
		Ext:     e.ext,
		IsDir:   e.isDir,
		Size:    e.size,
		ModTime: e.modTime,
		RootID:  e.rootID,
		Score:   score,
	}
}

type scoredEntry struct {
	entry *indexedEntry
	score int
}

func betterScored(a, b scoredEntry) bool {
	if a.score != b.score {
		return a.score > b.score
	}
	if a.entry.modTime != b.entry.modTime {
		return a.entry.modTime > b.entry.modTime
	}
	return a.entry.nameLower < b.entry.nameLower
}

type scoredHeap struct {
	items []scoredEntry
}

func (h *scoredHeap) push(x scoredEntry, limit int) {
	if len(h.items) < limit {
		h.items = append(h.items, x)
		h.siftUp(len(h.items) - 1)
		return
	}
	if limit <= 0 || !betterScored(x, h.items[0]) {
		return
	}
	h.items[0] = x
	h.siftDown(0)
}

func (h *scoredHeap) siftUp(i int) {
	for i > 0 {
		p := (i - 1) >> 1
		if !betterScored(h.items[p], h.items[i]) {
			break
		}
		h.items[p], h.items[i] = h.items[i], h.items[p]
		i = p
	}
}

func (h *scoredHeap) siftDown(i int) {
	n := len(h.items)
	for {
		l := i*2 + 1
		if l >= n {
			break
		}
		worst := l
		if r := l + 1; r < n && betterScored(h.items[worst], h.items[r]) {
			worst = r
		}
		if !betterScored(h.items[i], h.items[worst]) {
			break
		}
		h.items[i], h.items[worst] = h.items[worst], h.items[i]
		i = worst
	}
}

func (h *scoredHeap) toFileItems() []FileItem {
	if len(h.items) == 0 {
		return []FileItem{}
	}
	slices.SortFunc(h.items, func(a, b scoredEntry) int {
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
	out := make([]FileItem, len(h.items))
	for i, m := range h.items {
		out[i] = entryToFileItem(m.entry, m.score)
	}
	return out
}

type recencyHeap struct {
	items []*indexedEntry
}

func betterRecency(a, b *indexedEntry) bool {
	if a.modTime != b.modTime {
		return a.modTime > b.modTime
	}
	return a.nameLower < b.nameLower
}

func (h *recencyHeap) push(x *indexedEntry, limit int) {
	if len(h.items) < limit {
		h.items = append(h.items, x)
		i := len(h.items) - 1
		for i > 0 {
			p := (i - 1) >> 1
			if !betterRecency(h.items[p], h.items[i]) {
				break
			}
			h.items[p], h.items[i] = h.items[i], h.items[p]
			i = p
		}
		return
	}
	if !betterRecency(x, h.items[0]) {
		return
	}
	h.items[0] = x
	n := len(h.items)
	i := 0
	for {
		l := i*2 + 1
		if l >= n {
			break
		}
		worst := l
		if r := l + 1; r < n && betterRecency(h.items[worst], h.items[r]) {
			worst = r
		}
		if !betterRecency(h.items[i], h.items[worst]) {
			break
		}
		h.items[i], h.items[worst] = h.items[worst], h.items[i]
		i = worst
	}
}

func (h *recencyHeap) sortedDesc() []*indexedEntry {
	slices.SortFunc(h.items, func(a, b *indexedEntry) int {
		if a.modTime != b.modTime {
			if a.modTime > b.modTime {
				return -1
			}
			return 1
		}
		return strings.Compare(a.nameLower, b.nameLower)
	})
	return h.items
}

func computeEntryMasks(e *indexedEntry) {
	nameMask := pinyin.CharMask(e.nameLower)
	allMask := nameMask | pinyin.CharMask(e.dirLower)
	if e.hasHan {
		allMask |= pinyin.CharMask(e.py.PinyinFull) | pinyin.CharMask(e.py.PinyinAbbr)
		for _, a := range e.py.AltFulls {
			allMask |= pinyin.CharMask(a)
		}
		for _, a := range e.py.AltAbbrs {
			allMask |= pinyin.CharMask(a)
		}
	}
	e.nameMask = nameMask
	e.allCharMask = allMask
}

func scoreEntryFast(e *indexedEntry, terms []parsedTerm) int {
	if len(terms) == 0 {
		return 1
	}
	total := 0
	for i := range terms {
		s := scoreSingleTermFast(e, &terms[i])
		if s == 0 {
			return 0
		}
		total += s
	}
	return total / len(terms)
}

func scoreSingleTermFast(e *indexedEntry, t *parsedTerm) int {
	if t.isPath {
		if filepath.Separator == '/' {
			if idx := indexJoinedSlash(e.dirLower, e.nameLower, t.normPath); idx >= 0 {
				return 650 - min(idx, 120)
			}
			return 0
		}
		fullLower := filepath.ToSlash(e.dirLower) + "/" + e.nameLower
		if idx := strings.Index(fullLower, t.normPath); idx >= 0 {
			return 650 - min(idx, 120)
		}
		return 0
	}

	term := t.raw
	if e.nameLower == term {
		return 1000
	}
	if strings.HasPrefix(e.nameLower, term) {
		return 900 - min(len(e.nameLower)-len(term), 80)
	}
	if (e.nameMask & t.mask) == t.mask {
		if idx := strings.Index(e.nameLower, term); idx >= 0 {
			return 740 - min(idx*3, 120)
		}
	}
	if e.hasHan {
		if ps := pinyin.MatchScoreNormalized(&e.py, term, term); ps > 0 {
			return ps
		}
	}
	if idx := strings.Index(e.dirLower, term); idx >= 0 {
		return 420 - min(idx, 100)
	}
	if len(term) >= 2 && (e.nameMask&t.mask) == t.mask {
		if score := pinyin.FuzzySubsequenceScore(e.nameLower, term); score > 0 {
			return 300 + score
		}
	}
	return 0
}

func indexJoinedSlash(a, b, needle string) int {
	if idx := strings.Index(a, needle); idx >= 0 {
		return idx
	}
	nLen := len(needle)
	aLen := len(a)
	start := max(0, aLen-nLen+1)
	totalLen := aLen + 1 + len(b)
	for pos := start; pos <= aLen && pos+nLen <= totalLen; pos++ {
		matched := true
		for k := 0; k < nLen; k++ {
			var ch byte
			p := pos + k
			if p < aLen {
				ch = a[p]
			} else if p == aLen {
				ch = '/'
			} else {
				ch = b[p-aLen-1]
			}
			if ch != needle[k] {
				matched = false
				break
			}
		}
		if matched {
			return pos
		}
	}
	if idx := strings.Index(b, needle); idx >= 0 {
		return aLen + 1 + idx
	}
	return -1
}
