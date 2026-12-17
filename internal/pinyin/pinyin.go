package pinyin

import (
	"slices"
	"strings"
	"unicode"

	gp "github.com/mozillazg/go-pinyin"
)

const maxVariants = 8

// IndexedText holds precomputed normalized search keys (including polyphone variants).
type IndexedText struct {
	Raw        string
	Lower      string
	PinyinFull string
	PinyinAbbr string
	AltFulls   []string
	AltAbbrs   []string
}

var heteronymArgs = func() gp.Args {
	a := gp.NewArgs()
	a.Heteronym = true
	return a
}()

// Build computes lowercase, full pinyin, initials, and bounded polyphone variants.
// Non-Han ASCII/digit tokens are preserved so mixed names like "微信WeChat" or
// "Visual Studio Code" match cleanly.
func Build(text string) IndexedText {
	lower := strings.ToLower(strings.TrimSpace(text))
	fullVariants := []string{""}
	abbrVariants := []string{""}

	prevWordSep := true
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			syls := dedupStrings(gp.SinglePinyin(r, heteronymArgs))
			if len(syls) > 0 {
				fullVariants = expandVariants(fullVariants, syls, maxVariants)
				initials := dedupInitials(syls)
				abbrVariants = expandVariants(abbrVariants, initials, maxVariants)
			}
			prevWordSep = true
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			lr := string(unicode.ToLower(r))
			fullVariants = appendSuffixAll(fullVariants, lr)
			if prevWordSep || unicode.IsUpper(r) {
				abbrVariants = appendSuffixAll(abbrVariants, lr)
			}
			prevWordSep = false
			continue
		}
		prevWordSep = true
	}

	fullVariants = dedupStrings(fullVariants)
	abbrVariants = dedupStrings(abbrVariants)

	primaryFull := ""
	var altFulls []string
	if len(fullVariants) > 0 {
		primaryFull = fullVariants[0]
		if len(fullVariants) > 1 {
			altFulls = fullVariants[1:]
		}
	}

	primaryAbbr := ""
	var altAbbrs []string
	if len(abbrVariants) > 0 {
		primaryAbbr = abbrVariants[0]
		if len(abbrVariants) > 1 {
			altAbbrs = abbrVariants[1:]
		}
	}

	return IndexedText{
		Raw:        text,
		Lower:      lower,
		PinyinFull: primaryFull,
		PinyinAbbr: primaryAbbr,
		AltFulls:   altFulls,
		AltAbbrs:   altAbbrs,
	}
}

// MatchScore scores how well query matches target (including polyphone variants).
// Returns 0 when unmatched.
func MatchScore(target IndexedText, query string) int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 1
	}
	qCompact := stripSpaces(q)
	if qCompact == "" {
		return 1
	}

	if target.Lower == q {
		return 1000
	}
	if strings.HasPrefix(target.Lower, q) {
		return 900 - min(len(target.Lower)-len(q), 80)
	}

	best := 0
	for _, abbr := range allKeys(target.PinyinAbbr, target.AltAbbrs) {
		if strings.HasPrefix(abbr, qCompact) {
			best = max(best, 820-min(len(abbr)-len(qCompact), 80))
		}
	}
	if best > 0 {
		return best
	}

	for _, full := range allKeys(target.PinyinFull, target.AltFulls) {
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

	for _, abbr := range allKeys(target.PinyinAbbr, target.AltAbbrs) {
		if idx := strings.Index(abbr, qCompact); idx >= 0 {
			best = max(best, 600-min(idx*4, 120))
		}
	}
	if best > 0 {
		return best
	}

	for _, full := range allKeys(target.PinyinFull, target.AltFulls) {
		if idx := strings.Index(full, qCompact); idx >= 0 {
			best = max(best, 540-min(idx*3, 120))
		}
	}
	if best > 0 {
		return best
	}

	if score := fuzzySubsequenceScore(target.Lower, qCompact); score > 0 {
		return 300 + score
	}
	for _, full := range allKeys(target.PinyinFull, target.AltFulls) {
		if score := fuzzySubsequenceScore(full, qCompact); score > 0 {
			best = max(best, 240+score)
		}
	}
	return best
}

func allKeys(primary string, alts []string) []string {
	if primary == "" {
		return alts
	}
	out := make([]string, 0, 1+len(alts))
	out = append(out, primary)
	out = append(out, alts...)
	return out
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

func dedupInitials(syls []string) []string {
	out := make([]string, 0, len(syls))
	for _, s := range syls {
		if len(s) == 0 {
			continue
		}
		ch := strings.ToLower(s[:1])
		if !slices.Contains(out, ch) {
			out = append(out, ch)
		}
	}
	return out
}

func appendSuffixAll(base []string, suffix string) []string {
	out := make([]string, len(base))
	for i, s := range base {
		out[i] = s + suffix
	}
	return out
}

func expandVariants(base []string, additions []string, limit int) []string {
	if len(additions) == 0 {
		return base
	}
	out := make([]string, 0, min(len(base)*len(additions), limit))
	// Keep first reading for every existing prefix first, then add alternates up to limit.
	for _, b := range base {
		out = append(out, b+additions[0])
		if len(out) >= limit {
			return out
		}
	}
	for _, add := range additions[1:] {
		for _, b := range base {
			if len(out) >= limit {
				return out
			}
			out = append(out, b+add)
		}
	}
	return out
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

func fuzzySubsequenceScore(haystack, needle string) int {
	hRunes := []rune(haystack)
	nRunes := []rune(needle)
	if len(nRunes) == 0 || len(nRunes) > len(hRunes) {
		return 0
	}
	hi := 0
	consecutive := 0
	bonus := 0
	firstPos := -1
	for _, nr := range nRunes {
		found := false
		for hi < len(hRunes) {
			if hRunes[hi] == nr {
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
	spanPenalty := min((hi-firstPos)-len(nRunes), 80)
	return max(10, 120+bonus-spanPenalty*2-firstPos)
}
