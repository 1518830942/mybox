package filesearch

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"

	"github.com/local/mybox/internal/pinyin"
)

const (
	snapshotMagic   = "MYBXIDX2"
	snapshotVersion = uint32(2)
	walMagic        = "MYBXWAL1"

	walOpUpsert byte = 1
	walOpDelete byte = 2

	entryRecordSize = 116
)

type stringSlabBuilder struct {
	buf    []byte
	intern map[string]strSpan
}

type strSpan struct {
	off uint32
	ln  uint32
}

func newStringSlabBuilder(capHint int) *stringSlabBuilder {
	return &stringSlabBuilder{
		buf:    make([]byte, 0, capHint),
		intern: make(map[string]strSpan, 4096),
	}
}

func (b *stringSlabBuilder) addRaw(s string) strSpan {
	if len(s) == 0 {
		return strSpan{}
	}
	off := uint32(len(b.buf))
	b.buf = append(b.buf, s...)
	return strSpan{off: off, ln: uint32(len(s))}
}

func (b *stringSlabBuilder) addInterned(s string) strSpan {
	if len(s) == 0 {
		return strSpan{}
	}
	if sp, ok := b.intern[s]; ok {
		return sp
	}
	sp := b.addRaw(s)
	b.intern[s] = sp
	return sp
}

func (s *Service) snapshotPath() string {
	return filepath.Join(s.store.DataDir(), "file_index.bin")
}

func (s *Service) walPath() string {
	return filepath.Join(s.store.DataDir(), "file_index.wal")
}

// writeIndexSnapshot atomically writes a compact memIndex (including its pre-built flat CSR trigram table)
// into a single binary file so cold starts restore 20k–100k files in milliseconds with zero trigram recomputation.
func (s *Service) writeIndexSnapshot(idx *memIndex) error {
	// Ensure we persist a clean, tombstone-free index whose slot IDs match 0..count-1.
	if len(idx.deltaTrigrams) > 0 || idx.liveCount != len(idx.slots) {
		idx = buildMemIndex(idx.allLiveEntries())
	}
	entries := idx.slots
	csr := idx.csr

	slab := newStringSlabBuilder(len(entries) * 96)
	altSpans := make([]strSpan, 0, len(entries)/4)
	recBuf := make([]byte, len(entries)*entryRecordSize)

	for i, e := range entries {
		base := i * entryRecordSize
		putSpan := func(pos int, sp strSpan) {
			binary.LittleEndian.PutUint32(recBuf[base+pos:], sp.off)
			binary.LittleEndian.PutUint32(recBuf[base+pos+4:], sp.ln)
		}

		putSpan(0, slab.addRaw(e.path))
		putSpan(8, slab.addRaw(e.name))
		putSpan(16, slab.addRaw(e.nameLower))
		putSpan(24, slab.addInterned(e.dir))
		putSpan(32, slab.addInterned(e.dirLower))
		putSpan(40, slab.addInterned(e.ext))
		putSpan(48, slab.addInterned(e.rootID))
		putSpan(56, slab.addRaw(e.py.PinyinFull))
		putSpan(64, slab.addRaw(e.py.PinyinAbbr))

		afStart := uint32(len(altSpans))
		for _, af := range e.py.AltFulls {
			altSpans = append(altSpans, slab.addRaw(af))
		}
		afLen := uint32(len(e.py.AltFulls))

		aaStart := uint32(len(altSpans))
		for _, aa := range e.py.AltAbbrs {
			altSpans = append(altSpans, slab.addRaw(aa))
		}
		aaLen := uint32(len(e.py.AltAbbrs))

		binary.LittleEndian.PutUint32(recBuf[base+72:], afStart)
		binary.LittleEndian.PutUint32(recBuf[base+76:], afLen)
		binary.LittleEndian.PutUint32(recBuf[base+80:], aaStart)
		binary.LittleEndian.PutUint32(recBuf[base+84:], aaLen)

		binary.LittleEndian.PutUint64(recBuf[base+88:], uint64(e.size))
		binary.LittleEndian.PutUint64(recBuf[base+96:], uint64(e.modTime))

		var flags uint32
		if e.isDir {
			flags |= 1
		}
		if e.hasHan {
			flags |= 2
		}
		binary.LittleEndian.PutUint32(recBuf[base+104:], flags)
		binary.LittleEndian.PutUint32(recBuf[base+108:], e.nameMask)
		binary.LittleEndian.PutUint32(recBuf[base+112:], e.allCharMask)
	}

	// Header (36 bytes):
	// [8 magic][4 version][4 count][4 altCount][8 slabLen][4 triKeyCount][4 triPostCount]
	// Followed by: [slab][altSpans*8][records][triKeys*4][triOffsets*4][triPostings*4]
	const headerSize = 36
	triKeyCount := len(csr.keys)
	triOffsetCount := 0
	if triKeyCount > 0 {
		triOffsetCount = triKeyCount + 1
	}
	triPostCount := len(csr.postings)

	altBytes := len(altSpans) * 8
	csrBytes := (triKeyCount + triOffsetCount + triPostCount) * 4
	total := headerSize + len(slab.buf) + altBytes + len(recBuf) + csrBytes

	out := make([]byte, total)
	copy(out[0:8], snapshotMagic)
	binary.LittleEndian.PutUint32(out[8:12], snapshotVersion)
	binary.LittleEndian.PutUint32(out[12:16], uint32(len(entries)))
	binary.LittleEndian.PutUint32(out[16:20], uint32(len(altSpans)))
	binary.LittleEndian.PutUint64(out[20:28], uint64(len(slab.buf)))
	binary.LittleEndian.PutUint32(out[28:32], uint32(triKeyCount))
	binary.LittleEndian.PutUint32(out[32:36], uint32(triPostCount))

	pos := headerSize
	copy(out[pos:], slab.buf)
	pos += len(slab.buf)
	for _, sp := range altSpans {
		binary.LittleEndian.PutUint32(out[pos:], sp.off)
		binary.LittleEndian.PutUint32(out[pos+4:], sp.ln)
		pos += 8
	}
	copy(out[pos:], recBuf)
	pos += len(recBuf)

	for _, k := range csr.keys {
		binary.LittleEndian.PutUint32(out[pos:], k)
		pos += 4
	}
	if triOffsetCount > 0 {
		for _, off := range csr.offsets[:triOffsetCount] {
			binary.LittleEndian.PutUint32(out[pos:], off)
			pos += 4
		}
	}
	for _, pid := range csr.postings {
		binary.LittleEndian.PutUint32(out[pos:], pid)
		pos += 4
	}

	s.walMu.Lock()
	defer s.walMu.Unlock()

	tmpPath := s.snapshotPath() + ".tmp"
	if err := os.WriteFile(tmpPath, out, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.snapshotPath()); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if s.walFile != nil {
		_ = s.walFile.Close()
		s.walFile = nil
	}
	_ = os.Remove(s.walPath())
	s.walOps = 0
	return nil
}

// loadSnapshotFile restores all entries AND the pre-built CSR trigram index in one pass
// with zero pinyin recomputation and zero trigram extraction.
func (s *Service) loadSnapshotFile() (*memIndex, bool, error) {
	data, err := os.ReadFile(s.snapshotPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}

	const headerSize = 36
	if len(data) < headerSize || string(data[0:8]) != snapshotMagic {
		return nil, false, nil
	}
	if binary.LittleEndian.Uint32(data[8:12]) != snapshotVersion {
		return nil, false, nil
	}
	count := int(binary.LittleEndian.Uint32(data[12:16]))
	altCount := int(binary.LittleEndian.Uint32(data[16:20]))
	slabLen := int(binary.LittleEndian.Uint64(data[20:28]))
	triKeyCount := int(binary.LittleEndian.Uint32(data[28:32]))
	triPostCount := int(binary.LittleEndian.Uint32(data[32:36]))

	triOffsetCount := 0
	if triKeyCount > 0 {
		triOffsetCount = triKeyCount + 1
	}

	altStart := headerSize + slabLen
	recStart := altStart + altCount*8
	csrStart := recStart + count*entryRecordSize
	expectedLen := csrStart + (triKeyCount+triOffsetCount+triPostCount)*4
	if slabLen < 0 || altStart < headerSize || recStart < altStart || csrStart < recStart || expectedLen != len(data) {
		return nil, false, nil
	}

	slab := string(data[headerSize:altStart])
	sliceStr := func(off, ln uint32) string {
		if ln == 0 {
			return ""
		}
		end := uint64(off) + uint64(ln)
		if end > uint64(len(slab)) {
			return ""
		}
		return slab[off:end]
	}

	altBacking := make([]string, altCount)
	for i := 0; i < altCount; i++ {
		p := altStart + i*8
		off := binary.LittleEndian.Uint32(data[p:])
		ln := binary.LittleEndian.Uint32(data[p+4:])
		altBacking[i] = sliceStr(off, ln)
	}

	backing := make([]indexedEntry, count)
	idx := newMemIndex(count)

	for i := 0; i < count; i++ {
		base := recStart + i*entryRecordSize
		readSpan := func(pos int) string {
			off := binary.LittleEndian.Uint32(data[base+pos:])
			ln := binary.LittleEndian.Uint32(data[base+pos+4:])
			return sliceStr(off, ln)
		}

		e := &backing[i]
		e.path = readSpan(0)
		e.name = readSpan(8)
		e.nameLower = readSpan(16)
		e.dir = readSpan(24)
		e.dirLower = readSpan(32)
		e.ext = readSpan(40)
		e.rootID = readSpan(48)

		pyFull := readSpan(56)
		pyAbbr := readSpan(64)
		afStart := binary.LittleEndian.Uint32(data[base+72:])
		afLen := binary.LittleEndian.Uint32(data[base+76:])
		aaStart := binary.LittleEndian.Uint32(data[base+80:])
		aaLen := binary.LittleEndian.Uint32(data[base+84:])

		e.size = int64(binary.LittleEndian.Uint64(data[base+88:]))
		e.modTime = int64(binary.LittleEndian.Uint64(data[base+96:]))
		flags := binary.LittleEndian.Uint32(data[base+104:])
		e.isDir = (flags & 1) != 0
		e.hasHan = (flags & 2) != 0
		e.nameMask = binary.LittleEndian.Uint32(data[base+108:])
		e.allCharMask = binary.LittleEndian.Uint32(data[base+112:])

		if e.hasHan {
			var altFulls, altAbbrs []string
			if afLen > 0 && uint64(afStart)+uint64(afLen) <= uint64(altCount) {
				altFulls = altBacking[afStart : afStart+afLen]
			}
			if aaLen > 0 && uint64(aaStart)+uint64(aaLen) <= uint64(altCount) {
				altAbbrs = altBacking[aaStart : aaStart+aaLen]
			}
			e.py = pinyin.IndexedText{
				Raw:        e.name,
				Lower:      e.nameLower,
				PinyinFull: pyFull,
				PinyinAbbr: pyAbbr,
				AltFulls:   altFulls,
				AltAbbrs:   altAbbrs,
			}
		}

		idx.appendSlotOnly(e)
	}

	// Decode flat CSR trigram arrays directly in one linear scan (3 allocations total).
	pos := csrStart
	if triKeyCount > 0 {
		keys := make([]uint32, triKeyCount)
		for i := 0; i < triKeyCount; i++ {
			keys[i] = binary.LittleEndian.Uint32(data[pos:])
			pos += 4
		}
		offsets := make([]uint32, triOffsetCount)
		for i := 0; i < triOffsetCount; i++ {
			offsets[i] = binary.LittleEndian.Uint32(data[pos:])
			pos += 4
		}
		postings := make([]uint32, triPostCount)
		for i := 0; i < triPostCount; i++ {
			postings[i] = binary.LittleEndian.Uint32(data[pos:])
			pos += 4
		}
		if int(offsets[triKeyCount]) <= triPostCount {
			idx.csr = csrTrigrams{
				keys:     keys,
				offsets:  offsets,
				postings: postings,
			}
		}
	}

	s.replayWAL(idx)
	return idx, true, nil
}

func (s *Service) ensureWALOpenLocked() (*os.File, error) {
	if s.walFile != nil {
		return s.walFile, nil
	}
	f, err := os.OpenFile(s.walPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && info.Size() == 0 {
		_, _ = f.Write([]byte(walMagic))
	}
	s.walFile = f
	return f, nil
}

func appendU32Str(dst []byte, s string) []byte {
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(s)))
	return append(dst, s...)
}

func (s *Service) appendWALUpsert(e *indexedEntry) {
	var buf [512]byte
	b := buf[:0]
	b = append(b, walOpUpsert)
	b = appendU32Str(b, e.path)
	b = appendU32Str(b, e.name)
	b = appendU32Str(b, e.dir)
	b = appendU32Str(b, e.rootID)
	b = binary.LittleEndian.AppendUint64(b, uint64(e.size))
	b = binary.LittleEndian.AppendUint64(b, uint64(e.modTime))
	if e.isDir {
		b = append(b, 1)
	} else {
		b = append(b, 0)
	}

	frame := make([]byte, 4+len(b))
	binary.LittleEndian.PutUint32(frame[0:4], uint32(len(b)))
	copy(frame[4:], b)

	s.walMu.Lock()
	if f, err := s.ensureWALOpenLocked(); err == nil {
		_, _ = f.Write(frame)
		s.walOps++
	}
	s.walMu.Unlock()
}

func (s *Service) appendWALDelete(fullPath string) {
	payloadLen := 1 + 4 + len(fullPath)
	var stackFrame [384]byte
	var frame []byte
	if 4+payloadLen <= len(stackFrame) {
		frame = stackFrame[:4+payloadLen]
	} else {
		frame = make([]byte, 4+payloadLen)
	}
	binary.LittleEndian.PutUint32(frame[0:4], uint32(payloadLen))
	frame[4] = walOpDelete
	binary.LittleEndian.PutUint32(frame[5:9], uint32(len(fullPath)))
	copy(frame[9:], fullPath)

	s.walMu.Lock()
	if f, err := s.ensureWALOpenLocked(); err == nil {
		_, _ = f.Write(frame)
		s.walOps++
	}
	s.walMu.Unlock()
}

func (s *Service) replayWAL(idx *memIndex) {
	data, err := os.ReadFile(s.walPath())
	if err != nil || len(data) < len(walMagic) || string(data[:len(walMagic)]) != walMagic {
		return
	}
	pos := len(walMagic)
	readStr := func(p []byte, off int) (string, int, bool) {
		if off+4 > len(p) {
			return "", off, false
		}
		n := int(binary.LittleEndian.Uint32(p[off:]))
		off += 4
		if off+n > len(p) {
			return "", off, false
		}
		return string(p[off : off+n]), off + n, true
	}

	for pos+4 <= len(data) {
		recLen := int(binary.LittleEndian.Uint32(data[pos:]))
		pos += 4
		if recLen <= 0 || pos+recLen > len(data) {
			break
		}
		rec := data[pos : pos+recLen]
		pos += recLen

		op := rec[0]
		switch op {
		case walOpUpsert:
			path, off, ok := readStr(rec, 1)
			if !ok {
				continue
			}
			name, off, ok := readStr(rec, off)
			if !ok {
				continue
			}
			dir, off, ok := readStr(rec, off)
			if !ok {
				continue
			}
			rootID, off, ok := readStr(rec, off)
			if !ok || off+17 > len(rec) {
				continue
			}
			size := int64(binary.LittleEndian.Uint64(rec[off:]))
			modTime := int64(binary.LittleEndian.Uint64(rec[off+8:]))
			isDir := rec[off+16] == 1
			idx.upsert(buildEntry(path, name, dir, isDir, size, modTime, rootID))

		case walOpDelete:
			path, _, ok := readStr(rec, 1)
			if ok && path != "" {
				idx.deletePath(path)
			}
		}
	}
}
