package pinyin

import (
	"slices"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	gp "github.com/mozillazg/go-pinyin"
)

const (
	maxVariants = 8
	cjkStart    = 0x4E00
	cjkEnd      = 0x9FFF
	cjkCount    = cjkEnd - cjkStart + 1
)

// IndexedText holds precomputed normalized search keys (including polyphone variants).
type IndexedText struct {
	Raw        string
	Lower      string
	PinyinFull string
	PinyinAbbr string
	AltFulls   []string
	AltAbbrs   []string
}

type hanReading struct {
	syls     []string
	initials []byte
}

var (
	heteronymArgs = func() gp.Args {
		a := gp.NewArgs()
		a.Heteronym = true
		return a
	}()
	// Lock-free per-rune cache for CJK Unified Ideographs (0x4E00..0x9FFF).
	// Populated lazily on first encounter of each character; zero contention under -race.
	hanCache [cjkCount]atomic.Pointer[hanReading]
)

func lookupHan(r rune) *hanReading {
	if r >= cjkStart && r <= cjkEnd {
		idx := r - cjkStart
		if cached := hanCache[idx].Load(); cached != nil {
			return cached
		}
		hr := computeHanReading(r)
		hanCache[idx].Store(hr)
		return hr
	}
	return computeHanReading(r)
}

func computeHanReading(r rune) *hanReading {
	raw := gp.SinglePinyin(r, heteronymArgs)
	if len(raw) == 0 {
		return &hanReading{}
	}
	syls := dedupStrings(raw)
	initials := make([]byte, 0, len(syls))
	for _, s := range syls {
		if len(s) == 0 {
			continue
		}
		b := s[0]
		if !slices.Contains(initials, b) {
			initials = append(initials, b)
		}
	}
	return &hanReading{syls: syls, initials: initials}
}

// Build computes lowercase, full pinyin, initials, and bounded polyphone variants.
// Non-Han ASCII/digit tokens are preserved so mixed names like "微信WeChat" or
// "Visual Studio Code" match cleanly.
func Build(text string) IndexedText {
	lower := strings.ToLower(strings.TrimSpace(text))

	// Use [][]byte scratch buffers so even polyphone filenames avoid O(L^2) string re-allocations.
	var fullInit [64]byte
	var abbrInit [32]byte
	fullVars := [maxVariants][]byte{fullInit[:0]}
	abbrVars := [maxVariants][]byte{abbrInit[:0]}
	nFull := 1
	nAbbr := 1

	prevWordSep := true
	for _, r := range text {
		if (r >= cjkStart && r <= cjkEnd) || (r >= 0x3400 && unicode.Is(unicode.Han, r)) {
			hr := lookupHan(r)
			if len(hr.syls) == 1 {
				syl := hr.syls[0]
				for i := 0; i < nFull; i++ {
					fullVars[i] = append(fullVars[i], syl...)
				}
			} else if len(hr.syls) > 1 {
				nFull = expandBufVariants(&fullVars, nFull, hr.syls)
			}

			if len(hr.initials) == 1 {
				b := hr.initials[0]
				for i := 0; i < nAbbr; i++ {
					abbrVars[i] = append(abbrVars[i], b)
				}
			} else if len(hr.initials) > 1 {
				nAbbr = expandByteBufVariants(&abbrVars, nAbbr, hr.initials)
			}
			prevWordSep = true
			continue
		}

		if r < 128 {
			b := byte(r)
			isUpper := b >= 'A' && b <= 'Z'
			isLower := b >= 'a' && b <= 'z'
			isDigit := b >= '0' && b <= '9'
			if isUpper || isLower || isDigit {
				lb := b
				if isUpper {
					lb = b + ('a' - 'A')
				}
				for i := 0; i < nFull; i++ {
					fullVars[i] = append(fullVars[i], lb)
				}
				if prevWordSep || isUpper {
					for i := 0; i < nAbbr; i++ {
						abbrVars[i] = append(abbrVars[i], lb)
					}
				}
				prevWordSep = false
				continue
			}
			prevWordSep = true
			continue
		}

		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			lr := unicode.ToLower(r)
			var rbuf [utf8.UTFMax]byte
			n := utf8.EncodeRune(rbuf[:], lr)
			for i := 0; i < nFull; i++ {
				fullVars[i] = append(fullVars[i], rbuf[:n]...)
			}
			if prevWordSep || unicode.IsUpper(r) {
				for i := 0; i < nAbbr; i++ {
					abbrVars[i] = append(abbrVars[i], rbuf[:n]...)
				}
			}
			prevWordSep = false
			continue
		}
		prevWordSep = true
	}

	primaryFull, altFulls := finalizeVariants(fullVars[:nFull])
	primaryAbbr, altAbbrs := finalizeVariants(abbrVars[:nAbbr])

	return IndexedText{
		Raw:        text,
		Lower:      lower,
		PinyinFull: primaryFull,
		PinyinAbbr: primaryAbbr,
		AltFulls:   altFulls,
		AltAbbrs:   altAbbrs,
	}
}

func expandBufVariants(vars *[maxVariants][]byte, count int, additions []string) int {
	origCount := count
	// Snapshot existing prefixes lengths before mutating.
	var origLens [maxVariants]int
	for i := 0; i < origCount; i++ {
		origLens[i] = len(vars[i])
	}
	// First reading extends existing slots in-place; alternates clone prefix up to maxVariants.
	for _, add := range additions[1:] {
		for i := 0; i < origCount && count < maxVariants; i++ {
			baseLen := origLens[i]
			buf := make([]byte, baseLen+len(add), baseLen+len(add)+32)
			copy(buf, vars[i][:baseLen])
			copy(buf[baseLen:], add)
			vars[count] = buf
			count++
		}
	}
	first := additions[0]
	for i := 0; i < origCount; i++ {
		vars[i] = append(vars[i], first...)
	}
	return count
}

func expandByteBufVariants(vars *[maxVariants][]byte, count int, additions []byte) int {
	origCount := count
	var origLens [maxVariants]int
	for i := 0; i < origCount; i++ {
		origLens[i] = len(vars[i])
	}
	for _, add := range additions[1:] {
		for i := 0; i < origCount && count < maxVariants; i++ {
			baseLen := origLens[i]
			buf := make([]byte, baseLen+1, baseLen+17)
			copy(buf, vars[i][:baseLen])
			buf[baseLen] = add
			vars[count] = buf
			count++
		}
	}
	first := additions[0]
	for i := 0; i < origCount; i++ {
		vars[i] = append(vars[i], first)
	}
	return count
}

func finalizeVariants(vars [][]byte) (string, []string) {
	if len(vars) == 0 {
		return "", nil
	}
	primary := string(vars[0])
	if len(vars) == 1 {
		return primary, nil
	}
	var alts []string
	for _, v := range vars[1:] {
		if len(v) == 0 {
			continue
		}
		s := string(v)
		if s == primary || slices.Contains(alts, s) {
			continue
		}
		alts = append(alts, s)
	}
	return primary, alts
}

// NormalizeQuery pre-normalizes a query once so callers scanning many items avoid redundant work.
func NormalizeQuery(query string) (lower string, compact string) {
	lower = strings.ToLower(strings.TrimSpace(query))
	if lower == "" {
		return "", ""
	}
	if !hasSpace(lower) {
		return lower, lower
	}
	return lower, stripSpaces(lower)
}

// CharMask builds a 32-bit presence bitmask for lowercase ASCII letters (bits 0..25) and digits (bits 26..31).
func CharMask(s string) uint32 {
	var mask uint32
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			mask |= 1 << (c - 'a')
		} else if c >= 'A' && c <= 'Z' {
			mask |= 1 << (c - 'A')
		} else if c >= '0' && c <= '9' {
			mask |= 1 << (26 + (c-'0')%6)
		}
	}
	return mask
}

// MatchScore scores how well query matches target (including polyphone variants).
// Returns 0 when unmatched.
func MatchScore(target IndexedText, query string) int {
	q, qCompact := NormalizeQuery(query)
	if q == "" || qCompact == "" {
		return 1
	}
	return MatchScoreNormalized(&target, q, qCompact)
}

// MatchScoreNormalized is the zero-allocation hot-path scorer for pre-normalized queries.
func MatchScoreNormalized(target *IndexedText, q, qCompact string) int {
	if q == "" || qCompact == "" {
		return 1
	}

	if target.Lower == q {
		return 1000
	}
	if strings.HasPrefix(target.Lower, q) {
		return 900 - min(len(target.Lower)-len(q), 80)
	}

	best := 0
	if target.PinyinAbbr != "" && strings.HasPrefix(target.PinyinAbbr, qCompact) {
		best = 820 - min(len(target.PinyinAbbr)-len(qCompact), 80)
	}
	for _, abbr := range target.AltAbbrs {
		if strings.HasPrefix(abbr, qCompact) {
			best = max(best, 820-min(len(abbr)-len(qCompact), 80))
		}
	}
	if best > 0 {
		return best
	}

	if target.PinyinFull != "" && strings.HasPrefix(target.PinyinFull, qCompact) {
		best = 760 - min(len(target.PinyinFull)-len(qCompact), 80)
	}
	for _, full := range target.AltFulls {
		if strings.HasPrefix(full, qCompact) {
			best = max(best, 760-min(len(full)-len(qCompact), 80))
		}
	}
	if best > 0 {
		return best
	}

	if idx := strings.Index(target.Lower, q); idx >= 0 {
		return 680 - min(idx*4, 120)
	}

	if target.PinyinAbbr != "" {
		if idx := strings.Index(target.PinyinAbbr, qCompact); idx >= 0 {
			best = 600 - min(idx*4, 120)
		}
	}
	for _, abbr := range target.AltAbbrs {
		if idx := strings.Index(abbr, qCompact); idx >= 0 {
			best = max(best, 600-min(idx*4, 120))
		}
	}
	if best > 0 {
		return best
	}

	if target.PinyinFull != "" {
		if idx := strings.Index(target.PinyinFull, qCompact); idx >= 0 {
			best = 540 - min(idx*3, 120)
		}
	}
	for _, full := range target.AltFulls {
		if idx := strings.Index(full, qCompact); idx >= 0 {
			best = max(best, 540-min(idx*3, 120))
		}
	}
	if best > 0 {
		return best
	}

	if score := FuzzySubsequenceScore(target.Lower, qCompact); score > 0 {
		return 300 + score
	}
	if target.PinyinFull != "" {
		if score := FuzzySubsequenceScore(target.PinyinFull, qCompact); score > 0 {
			best = 240 + score
		}
	}
	for _, full := range target.AltFulls {
		if score := FuzzySubsequenceScore(full, qCompact); score > 0 {
			best = max(best, 240+score)
		}
	}
	return best
}

// FuzzySubsequenceScore computes a zero-allocation fuzzy subsequence match score.
func FuzzySubsequenceScore(haystack, needle string) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return 0
	}
	if isASCII(haystack) && isASCII(needle) {
		return fuzzySubsequenceASCII(haystack, needle)
	}
	return fuzzySubsequenceUTF8(haystack, needle)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func fuzzySubsequenceASCII(haystack, needle string) int {
	hi := 0
	nLen := len(needle)
	hLen := len(haystack)
	consecutive := 0
	bonus := 0
	firstPos := -1
	for ni := 0; ni < nLen; ni++ {
		nb := needle[ni]
		// Remaining haystack bytes must be at least remaining needle bytes.
		limit := hLen - (nLen - ni) + 1
		found := false
		for hi < limit {
			if haystack[hi] == nb {
				if firstPos < 0 {
					firstPos = hi
				}
				consecutive++
				bonus += consecutive * 6
				hi++
				found = true
				break
			}
			consecutive = 0
			hi++
		}
		if !found {
			return 0
		}
	}
	spanPenalty := min((hi-firstPos)-nLen, 80)
	return max(10, 120+bonus-spanPenalty*2-firstPos)
}

func fuzzySubsequenceUTF8(haystack, needle string) int {
	hIdx := 0
	hRuneIdx := 0
	nRuneCount := 0
	consecutive := 0
	bonus := 0
	firstPos := -1
	for _, nr := range needle {
		nRuneCount++
		found := false
		for hIdx < len(haystack) {
			hr, size := utf8.DecodeRuneInString(haystack[hIdx:])
			hIdx += size
			if hr == nr {
				if firstPos < 0 {
					firstPos = hRuneIdx
				}
				consecutive++
				bonus += consecutive * 6
				hRuneIdx++
				found = true
				break
			}
			consecutive = 0
			hRuneIdx++
		}
		if !found {
			return 0
		}
	}
	if nRuneCount == 0 {
		return 0
	}
	spanPenalty := min((hRuneIdx-firstPos)-nRuneCount, 80)
	return max(10, 120+bonus-spanPenalty*2-firstPos)
}

func dedupStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		ls := strings.ToLower(s)
		if ls == "" || slices.Contains(out, ls) {
			continue
		}
		out = append(out, ls)
	}
	return out
}

func hasSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] >= 0x80 {
			for _, r := range s[i:] {
				if unicode.IsSpace(r) {
					return true
				}
			}
			return false
		}
	}
	return false
}

func stripSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
