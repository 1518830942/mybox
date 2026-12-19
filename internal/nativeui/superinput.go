package nativeui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/local/mybox/internal/pinyin"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/vault"
)

// SlashCommand defines one built-in "/" command in the Super Input palette.
type SlashCommand struct {
	Command   string
	Aliases   []string
	Title     string
	Subtitle  string
	TargetTab string
	KeyHint   string
}

type indexedSlashCommand struct {
	cmd       SlashCommand
	order     int
	cmdBare   string
	cmdIdx    pinyin.IndexedText
	bareIdx   pinyin.IndexedText
	aliasIdxs []pinyin.IndexedText
	titleIdx  pinyin.IndexedText
}

var (
	builtinSlashOnce  sync.Once
	builtinSlashItems []indexedSlashCommand
)

var defaultSlashCommands = []SlashCommand{
	{
		Command:   "/file",
		Aliases:   []string{"wj", "wenjian", "文件", "f"},
		Title:     "极速文件搜索",
		Subtitle:  "秒级检索本地目录文件，支持拼音首字母与多音字",
		TargetTab: "files",
		KeyHint:   "/f",
	},
	{
		Command:   "/vault",
		Aliases:   []string{"gd", "guidang", "归档", "xm", "xiangmu", "项目", "v"},
		Title:     "部门项目归档与多版本",
		Subtitle:  "按部门/项目扁平多版本归档真实文件，绝不覆盖旧版",
		TargetTab: "vault",
		KeyHint:   "/v",
	},
	{
		Command:   "/todo",
		Aliases:   []string{"db", "daiban", "待办", "t"},
		Title:     "极简万能待办",
		Subtitle:  "随手记录待办，支持拖拽文件与剪贴板截图附件",
		TargetTab: "todo",
		KeyHint:   "/t",
	},
	{
		Command:   "/fav",
		Aliases:   []string{"sc", "shoucang", "收藏", "c"},
		Title:     "三端收藏与积灰提醒",
		Subtitle:  "抖音 / 知乎 / 小红书分享收录、去重与 7 天积灰唤醒",
		TargetTab: "favorites",
		KeyHint:   "/c",
	},
	{
		Command:   "/plugins",
		Aliases:   []string{"cj", "chajian", "插件", "p"},
		Title:     "JS 插件中心",
		Subtitle:  "管理内置与本地扩展插件，随时敲 @ 即可唤起",
		TargetTab: "plugins",
		KeyHint:   "/p",
	},
	{
		Command:   "/update",
		Aliases:   []string{"gx", "gengxin", "更新", "u"},
		Title:     "检查应用内更新",
		Subtitle:  "检查 MyBox 最新版本并一键静默更新",
		TargetTab: "settings:update",
		KeyHint:   "/u",
	},
	{
		Command:   "/settings",
		Aliases:   []string{"sz", "shezhi", "设置", "s"},
		Title:     "偏好设置与快捷键",
		Subtitle:  "配置全局呼出快捷键、外观主题与窗口行为",
		TargetTab: "settings",
		KeyHint:   "/s",
	},
}

func getIndexedSlashCommands() []indexedSlashCommand {
	builtinSlashOnce.Do(func() {
		builtinSlashItems = make([]indexedSlashCommand, len(defaultSlashCommands))
		for i, c := range defaultSlashCommands {
			bare := strings.TrimPrefix(c.Command, "/")
			aliases := make([]pinyin.IndexedText, len(c.Aliases))
			for j, a := range c.Aliases {
				aliases[j] = pinyin.Build(a)
			}
			builtinSlashItems[i] = indexedSlashCommand{
				cmd:       c,
				order:     i,
				cmdBare:   strings.ToLower(bare),
				cmdIdx:    pinyin.Build(c.Command),
				bareIdx:   pinyin.Build(bare),
				aliasIdxs: aliases,
				titleIdx:  pinyin.Build(c.Title),
			}
		}
	})
	return builtinSlashItems
}

// BuiltinSlashCommands returns all built-in "/" commands in canonical display order.
func BuiltinSlashCommands() []SlashCommand {
	out := make([]SlashCommand, len(defaultSlashCommands))
	for i, c := range defaultSlashCommands {
		cp := c
		cp.Aliases = slices.Clone(c.Aliases)
		out[i] = cp
	}
	return out
}

// MatchSlashCommands filters built-in slash commands by English command, aliases,
// Chinese title, full pinyin, and pinyin initials.
func MatchSlashCommands(filter string) []SlashCommand {
	qLower, qCompact := pinyin.NormalizeQuery(filter)
	if qLower == "" || qCompact == "" {
		return BuiltinSlashCommands()
	}

	items := getIndexedSlashCommands()
	type scored struct {
		cmd   SlashCommand
		score int
		order int
	}
	matched := make([]scored, 0, len(items))

	for i := range items {
		it := &items[i]
		best := 0

		// Match full "/cmd" (e.g. caller passed "/file").
		if sc := scoreSlashToken(&it.cmdIdx, qLower, qCompact, true); sc > best {
			best = sc
		}
		// Match bare command name (e.g. "file", "vault", "settings").
		if sc := scoreSlashToken(&it.bareIdx, qLower, qCompact, true); sc > best {
			best = sc
		}
		// Match aliases (e.g. "wj", "wenjian", "文件", "f").
		for j := range it.aliasIdxs {
			if sc := scoreSlashToken(&it.aliasIdxs[j], qLower, qCompact, false); sc > best {
				best = sc
			}
		}
		// Match Chinese title on exact/prefix/substring/pinyin-prefix/pinyin-substring
		// (no scattered subsequence matches so normal text after "、" dismisses cleanly).
		if sc := matchStrictPinyin(&it.titleIdx, qLower, qCompact); sc > best {
			best = sc
		}

		if best > 0 {
			cp := it.cmd
			cp.Aliases = slices.Clone(it.cmd.Aliases)
			matched = append(matched, scored{
				cmd:   cp,
				score: best,
				order: it.order,
			})
		}
	}

	slices.SortStableFunc(matched, func(a, b scored) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return a.order - b.order
	})

	out := make([]SlashCommand, len(matched))
	for i, m := range matched {
		out[i] = m.cmd
	}
	return out
}

func scoreSlashToken(idx *pinyin.IndexedText, qLower, qCompact string, allowFuzzyLower bool) int {
	if sc := matchStrictPinyin(idx, qLower, qCompact); sc > 0 {
		return sc
	}
	// Allow direct 3+ char ASCII subsequence on command names like "plg" -> "plugins", "stg" -> "settings".
	if allowFuzzyLower && len(qCompact) >= 3 {
		if fz := pinyin.FuzzySubsequenceScore(idx.Lower, qCompact); fz > 0 {
			return 300 + fz
		}
	}
	return 0
}

// matchStrictPinyin scores exact, prefix, and contiguous substring matches across
// raw lowercase, pinyin initials, and full pinyin (excluding scattered fuzzy subsequences).
func matchStrictPinyin(idx *pinyin.IndexedText, qLower, qCompact string) int {
	if qLower == "" || qCompact == "" {
		return 1
	}
	if idx.Lower == qLower || idx.Lower == qCompact {
		return 1000
	}
	if strings.HasPrefix(idx.Lower, qLower) {
		return 900 - min(len(idx.Lower)-len(qLower), 80)
	}

	best := 0
	if idx.PinyinAbbr != "" && strings.HasPrefix(idx.PinyinAbbr, qCompact) {
		best = 820 - min(len(idx.PinyinAbbr)-len(qCompact), 80)
	}
	for _, abbr := range idx.AltAbbrs {
		if strings.HasPrefix(abbr, qCompact) {
			best = max(best, 820-min(len(abbr)-len(qCompact), 80))
		}
	}
	if best > 0 {
		return best
	}

	if idx.PinyinFull != "" && strings.HasPrefix(idx.PinyinFull, qCompact) {
		best = 760 - min(len(idx.PinyinFull)-len(qCompact), 80)
	}
	for _, full := range idx.AltFulls {
		if strings.HasPrefix(full, qCompact) {
			best = max(best, 760-min(len(full)-len(qCompact), 80))
		}
	}
	if best > 0 {
		return best
	}

	if pos := strings.Index(idx.Lower, qLower); pos >= 0 {
		return 680 - min(pos*4, 120)
	}

	if idx.PinyinAbbr != "" {
		if pos := strings.Index(idx.PinyinAbbr, qCompact); pos >= 0 {
			best = 600 - min(pos*4, 120)
		}
	}
	for _, abbr := range idx.AltAbbrs {
		if pos := strings.Index(abbr, qCompact); pos >= 0 {
			best = max(best, 600-min(pos*4, 120))
		}
	}
	if best > 0 {
		return best
	}

	if idx.PinyinFull != "" {
		if pos := strings.Index(idx.PinyinFull, qCompact); pos >= 0 {
			best = 540 - min(pos*3, 120)
		}
	}
	for _, full := range idx.AltFulls {
		if pos := strings.Index(full, qCompact); pos >= 0 {
			best = max(best, 540-min(pos*3, 120))
		}
	}
	return best
}

// AtTarget describes a selectable "@plugin" or "@project" target in the Super Input "@" palette.
type AtTarget struct {
	Kind        string // "plugin" | "project"
	ID          string
	Label       string
	Subtitle    string
	PluginID    string
	FeatureCode string
	ProjectID   string
	KeyHint     string
}

// MatchAtTargets matches enabled JS plugins and bound Vault projects by English name,
// Chinese name, plugin trigger commands, full pinyin, and pinyin initials.
func MatchAtTargets(filter string, pluginList []plugins.PluginInfo, projects []vault.VaultProject) []AtTarget {
	qLower, qCompact := pinyin.NormalizeQuery(filter)

	type scored struct {
		target AtTarget
		score  int
		order  int
	}
	results := make([]scored, 0, len(pluginList)+len(projects))
	order := 0

	for _, p := range pluginList {
		if !p.Enabled {
			continue
		}
		target, sc := matchPluginAtTarget(p, qLower, qCompact)
		if qLower == "" || sc > 0 {
			results = append(results, scored{target: target, score: sc, order: order})
		}
		order++
	}

	for _, proj := range projects {
		target, sc := matchProjectAtTarget(proj, qLower, qCompact)
		if qLower == "" || sc > 0 {
			results = append(results, scored{target: target, score: sc, order: order})
		}
		order++
	}

	if qLower != "" {
		slices.SortStableFunc(results, func(a, b scored) int {
			if a.score != b.score {
				if a.score > b.score {
					return -1
				}
				return 1
			}
			return a.order - b.order
		})
	}

	out := make([]AtTarget, len(results))
	for i, r := range results {
		out[i] = r.target
	}
	return out
}

func matchPluginAtTarget(p plugins.PluginInfo, qLower, qCompact string) (AtTarget, int) {
	defaultFeatCode := ""
	defaultSub := strings.TrimSpace(p.Manifest.Description)
	if len(p.Manifest.Features) > 0 {
		defaultFeatCode = p.Manifest.Features[0].Code
		if exp := strings.TrimSpace(p.Manifest.Features[0].Explain); exp != "" {
			defaultSub = exp
		}
	}

	target := AtTarget{
		Kind:        "plugin",
		ID:          "plugin:" + p.Manifest.ID,
		Label:       p.Manifest.Name,
		Subtitle:    defaultSub,
		PluginID:    p.Manifest.ID,
		FeatureCode: defaultFeatCode,
		KeyHint:     "插件",
	}
	if qLower == "" {
		return target, 1
	}

	nameIdx := pinyin.Build(p.Manifest.Name)
	best := pinyin.MatchScoreNormalized(&nameIdx, qLower, qCompact)

	idIdx := pinyin.Build(p.Manifest.ID)
	if sc := pinyin.MatchScoreNormalized(&idIdx, qLower, qCompact); sc > best {
		best = sc
	}

	bestFeatCode := defaultFeatCode
	bestFeatSub := defaultSub
	bestFeatScore := -1

	for _, feat := range p.Manifest.Features {
		featBest := 0
		for _, cmd := range feat.Cmds {
			cmdIdx := pinyin.Build(cmd)
			if sc := pinyin.MatchScoreNormalized(&cmdIdx, qLower, qCompact); sc > featBest {
				featBest = sc
			}
		}
		if feat.Explain != "" {
			expIdx := pinyin.Build(feat.Explain)
			if raw := matchStrictPinyin(&expIdx, qLower, qCompact); raw > 0 {
				if sc := raw * 8 / 10; sc > featBest {
					featBest = sc
				}
			}
		}
		if featBest > bestFeatScore {
			bestFeatScore = featBest
			if featBest > 0 {
				bestFeatCode = feat.Code
				if exp := strings.TrimSpace(feat.Explain); exp != "" {
					bestFeatSub = exp
				}
			}
		}
		if featBest > best {
			best = featBest
		}
	}

	if p.Manifest.Description != "" {
		descIdx := pinyin.Build(p.Manifest.Description)
		if raw := matchStrictPinyin(&descIdx, qLower, qCompact); raw > 0 {
			if sc := raw * 7 / 10; sc > best {
				best = sc
			}
		}
	}

	target.FeatureCode = bestFeatCode
	target.Subtitle = bestFeatSub
	return target, best
}

func matchProjectAtTarget(proj vault.VaultProject, qLower, qCompact string) (AtTarget, int) {
	label := formatProjectLabel(proj.Department, proj.Project)
	subtitle := formatProjectSubtitle(proj)
	target := AtTarget{
		Kind:      "project",
		ID:        "project:" + proj.ID,
		Label:     label,
		Subtitle:  subtitle,
		ProjectID: proj.ID,
		KeyHint:   "项目",
	}
	if qLower == "" {
		return target, 1
	}

	candidates := []string{
		proj.Project,
		proj.Department,
		label,
		proj.Department + proj.Project,
	}
	best := 0
	for _, c := range candidates {
		if strings.TrimSpace(c) == "" {
			continue
		}
		idx := pinyin.Build(c)
		if sc := pinyin.MatchScoreNormalized(&idx, qLower, qCompact); sc > best {
			best = sc
		}
	}
	return target, best
}

func formatProjectLabel(dept, proj string) string {
	d := strings.TrimSpace(dept)
	p := strings.TrimSpace(proj)
	switch {
	case d != "" && p != "":
		return d + " / " + p
	case p != "":
		return p
	default:
		return d
	}
}

func formatProjectCompact(dept, proj string) string {
	d := strings.TrimSpace(dept)
	p := strings.TrimSpace(proj)
	switch {
	case d != "" && p != "":
		return d + "/" + p
	case p != "":
		return p
	default:
		return d
	}
}

func formatProjectSubtitle(proj vault.VaultProject) string {
	if proj.DocCount > 0 || proj.VersionCount > 0 {
		return fmt.Sprintf("%d 份文档 · %d 个版本", proj.DocCount, proj.VersionCount)
	}
	if strings.TrimSpace(proj.DirPath) != "" {
		return proj.DirPath
	}
	return "部门项目归档目录"
}

// TriggerKind identifies which Super Input inline trigger palette is currently active.
type TriggerKind int

const (
	TriggerNone TriggerKind = iota
	TriggerSlash
	TriggerAt
)

// String returns a human-readable identifier for TriggerKind.
func (k TriggerKind) String() string {
	switch k {
	case TriggerSlash:
		return "slash"
	case TriggerAt:
		return "at"
	default:
		return "none"
	}
}

// InputTrigger describes an active "/" or "@" trigger parsed from the tail of raw input.
type InputTrigger struct {
	Kind         TriggerKind
	TriggerPos   int
	TriggerRune  rune
	Filter       string
	PrefixBefore string
	IsDunhao     bool
}

// ParseInputTrigger inspects raw Super Input text using Chinese IME-safe token boundaries.
//
// Rules:
//   - "@" / "＠" triggers ONLY at index 0 or immediately after whitespace, with no spaces after it
//     (so emails like "foo@bar.com" never trigger).
//   - "/" / "／" triggers ONLY at index 0 or immediately after whitespace, with no spaces after it
//     (so URLs like "https://example.com", dates like "2026/12/19", and "a/b" never trigger).
//   - Chinese dunhao "、" triggers ONLY at index 0 or immediately after whitespace; when Filter is
//     non-empty and matches zero slash commands, it silently dismisses (TriggerNone) so normal
//     Chinese punctuation is never disrupted. Empty filter right after "、" returns TriggerSlash
//     with IsDunhao=true.
func ParseInputTrigger(raw string) InputTrigger {
	if raw == "" {
		return InputTrigger{Kind: TriggerNone}
	}

	// Trailing whitespace terminates any active inline trigger token.
	lastRune, _ := utf8.DecodeLastRuneInString(raw)
	if unicode.IsSpace(lastRune) {
		return InputTrigger{Kind: TriggerNone}
	}

	// Locate the start of the final whitespace-delimited token.
	tokStart := 0
	for i := len(raw); i > 0; {
		r, size := utf8.DecodeLastRuneInString(raw[:i])
		if unicode.IsSpace(r) {
			tokStart = i
			break
		}
		i -= size
	}

	token := raw[tokStart:]
	firstRune, firstSize := utf8.DecodeRuneInString(token)
	filter := token[firstSize:]
	prefix := raw[:tokStart]

	switch firstRune {
	case '@', '＠':
		return InputTrigger{
			Kind:         TriggerAt,
			TriggerPos:   tokStart,
			TriggerRune:  firstRune,
			Filter:       filter,
			PrefixBefore: prefix,
			IsDunhao:     false,
		}
	case '/', '／':
		// Paths like "/Users/alice/report.pdf" or "//" contain additional slashes inside filter.
		if strings.ContainsAny(filter, "/／") {
			return InputTrigger{Kind: TriggerNone}
		}
		return InputTrigger{
			Kind:         TriggerSlash,
			TriggerPos:   tokStart,
			TriggerRune:  firstRune,
			Filter:       filter,
			PrefixBefore: prefix,
			IsDunhao:     false,
		}
	case '、':
		if filter != "" && len(MatchSlashCommands(filter)) == 0 {
			return InputTrigger{Kind: TriggerNone}
		}
		return InputTrigger{
			Kind:         TriggerSlash,
			TriggerPos:   tokStart,
			TriggerRune:  firstRune,
			Filter:       filter,
			PrefixBefore: prefix,
			IsDunhao:     true,
		}
	default:
		return InputTrigger{Kind: TriggerNone}
	}
}

// ContextChip represents one pinned context pill inside the Super Input bar
// (mode, @plugin, @project, dropped file, clipboard image, URL, share copy, or text).
type ContextChip struct {
	ID          string
	Kind        string // "mode"|"plugin"|"project"|"file"|"image"|"url"|"share"|"text"
	Label       string
	Target      string
	PluginID    string
	FeatureCode string
	ProjectID   string
	RawText     string
	ImagePNG    []byte
}

// MakeFileChip constructs a ContextChip for a local disk file path.
func MakeFileChip(path string) ContextChip {
	cleaned := strings.TrimSpace(path)
	label := filepath.Base(cleaned)
	if cleaned == "" || label == "." || label == string(filepath.Separator) {
		label = "文件"
	}
	return ContextChip{
		ID:     "file:" + cleaned,
		Kind:   "file",
		Label:  label,
		Target: cleaned,
	}
}

// MakeImageChip constructs a ContextChip for a clipboard/dropped PNG image.
func MakeImageChip(label string, png []byte) ContextChip {
	lbl := strings.TrimSpace(label)
	if lbl == "" {
		lbl = "剪贴板截图"
	}
	id := "image:" + lbl
	if len(png) > 0 {
		sum := sha256.Sum256(png)
		id = fmt.Sprintf("image:%s:%s", lbl, hex.EncodeToString(sum[:4]))
	}
	return ContextChip{
		ID:       id,
		Kind:     "image",
		Label:    lbl,
		ImagePNG: bytes.Clone(png),
	}
}

// MakeURLChip constructs a ContextChip for an HTTP(S) URL.
func MakeURLChip(rawURL string) ContextChip {
	trimmed := strings.TrimSpace(rawURL)
	label := compactURLLabel(trimmed)
	return ContextChip{
		ID:      "url:" + trimmed,
		Kind:    "url",
		Label:   label,
		Target:  trimmed,
		RawText: trimmed,
	}
}

// MakeShareChip constructs a ContextChip for Douyin / Zhihu / Xiaohongshu share copy text.
func MakeShareChip(rawText string) ContextChip {
	trimmed := strings.TrimSpace(rawText)
	extracted := ExtractFirstURL(trimmed)
	platform := detectSharePlatformLabel(trimmed, extracted)
	label := platform + "分享"
	if extracted != "" {
		if host := compactHost(extracted); host != "" {
			label = platform + " · " + host
		}
	}
	sum := sha256.Sum256([]byte(trimmed))
	return ContextChip{
		ID:      "share:" + hex.EncodeToString(sum[:6]),
		Kind:    "share",
		Label:   label,
		Target:  extracted,
		RawText: trimmed,
	}
}

// MakeProjectChip constructs a ContextChip targeting a Vault department/project.
func MakeProjectChip(p vault.VaultProject) ContextChip {
	return ContextChip{
		ID:        "project:" + p.ID,
		Kind:      "project",
		Label:     formatProjectLabel(p.Department, p.Project),
		Target:    p.DirPath,
		ProjectID: p.ID,
	}
}

// MakePluginChip constructs a ContextChip targeting an enabled JS plugin feature.
func MakePluginChip(p plugins.PluginInfo, featCode string) ContextChip {
	code := strings.TrimSpace(featCode)
	if code == "" && len(p.Manifest.Features) > 0 {
		code = p.Manifest.Features[0].Code
	}
	return ContextChip{
		ID:          "plugin:" + p.Manifest.ID,
		Kind:        "plugin",
		Label:       p.Manifest.Name,
		PluginID:    p.Manifest.ID,
		FeatureCode: code,
	}
}

// StepBackspaceOnChips implements the two-step Backspace state machine for ContextChips:
//   - Empty list → no-op.
//   - 1st Backspace (last chip not armed) → arms the last chip without removing it.
//   - 2nd Backspace (last chip already armed) → removes the last chip and disarms.
func StepBackspaceOnChips(chips []ContextChip, armedID string) (nextChips []ContextChip, nextArmedID string, removed *ContextChip) {
	if len(chips) == 0 {
		return chips, "", nil
	}
	last := chips[len(chips)-1]
	if armedID != "" && armedID == last.ID {
		next := make([]ContextChip, len(chips)-1)
		copy(next, chips[:len(chips)-1])
		removedCopy := last
		return next, "", &removedCopy
	}
	return chips, last.ID, nil
}

// UnarmOnTyping always clears the armed chip state so typing a character while a chip
// is armed never deletes the chip.
func UnarmOnTyping(armedID string) string {
	return ""
}

// ChipList manages a list of ContextChips with two-step Backspace protection.
type ChipList struct {
	Items   []ContextChip
	ArmedID string
}

// Add appends or replaces a chip in ChipList and clears any armed deletion state.
// Singleton kinds ("mode", "plugin", "project") replace any prior chip of the same kind;
// other kinds deduplicate by ID.
func (c *ChipList) Add(chip ContextChip) {
	c.ArmedID = ""
	if chip.Kind == "mode" || chip.Kind == "plugin" || chip.Kind == "project" {
		for i := range c.Items {
			if c.Items[i].Kind == chip.Kind {
				c.Items[i] = chip
				return
			}
		}
	}
	for i := range c.Items {
		if chip.ID != "" && c.Items[i].ID == chip.ID {
			c.Items[i] = chip
			return
		}
	}
	c.Items = append(c.Items, chip)
}

// Remove deletes the chip with the given ID and clears ArmedID if it matched.
func (c *ChipList) Remove(id string) bool {
	for i := range c.Items {
		if c.Items[i].ID == id {
			c.Items = append(c.Items[:i], c.Items[i+1:]...)
			if c.ArmedID == id {
				c.ArmedID = ""
			}
			return true
		}
	}
	return false
}

// Backspace executes one step of the two-step Backspace state machine.
func (c *ChipList) Backspace() (removed *ContextChip, armedID string) {
	c.Items, c.ArmedID, removed = StepBackspaceOnChips(c.Items, c.ArmedID)
	return removed, c.ArmedID
}

// OnTyping disarms any armed chip when the user types text.
func (c *ChipList) OnTyping() {
	c.ArmedID = UnarmOnTyping(c.ArmedID)
}

// Clear removes all chips and resets armed state.
func (c *ChipList) Clear() {
	c.Items = nil
	c.ArmedID = ""
}

// IsArmed reports whether the given chip ID is currently armed for Backspace removal.
func (c *ChipList) IsArmed(id string) bool {
	return id != "" && c.ArmedID == id
}

// SmartIntent represents one zero-modal actionable intent proposed by the Super Input engine.
type SmartIntent struct {
	ID           string
	Kind         string // "vault_archive"|"vault_open"|"todo_add"|"fav_import"|"plugin_run"|"open_url"|"fallback_todo"|"fallback_files"
	Title        string
	Subtitle     string
	Badge        string
	Shortcut     string
	ProjectID    string
	SourcePath   string
	DocName      string
	VersionLabel string
	Note         string
	PluginID     string
	FeatureCode  string
	Payload      string
	URL          string
	Files        []string
	ImagePNG     []byte
}

// BuildSmartIntents generates ranked zero-modal intents from active ContextChips and query text.
func BuildSmartIntents(
	chips []ContextChip,
	query string,
	projects []vault.VaultProject,
	suggestFn func(projectID, sourcePath string) (vault.VersionSuggestion, error),
) []SmartIntent {
	if len(chips) == 0 {
		return nil
	}

	q := strings.TrimSpace(query)
	var (
		pluginChip  *ContextChip
		projectChip *ContextChip
		fileChips   []ContextChip
		imageChips  []ContextChip
		urlChips    []ContextChip
		shareChips  []ContextChip
	)
	for i := range chips {
		ch := &chips[i]
		switch ch.Kind {
		case "plugin":
			if pluginChip == nil {
				pluginChip = ch
			}
		case "project":
			if projectChip == nil {
				projectChip = ch
			}
		case "file":
			fileChips = append(fileChips, *ch)
		case "image":
			imageChips = append(imageChips, *ch)
		case "url":
			urlChips = append(urlChips, *ch)
		case "share":
			shareChips = append(shareChips, *ch)
		}
	}

	filePaths := make([]string, 0, len(fileChips))
	for _, fc := range fileChips {
		if fc.Target != "" {
			filePaths = append(filePaths, fc.Target)
		}
	}

	intents := make([]SmartIntent, 0, 4)

	// 1. @plugin chip → top intent runs that plugin with query as payload.
	if pluginChip != nil {
		title := fmt.Sprintf("打开插件「%s」", pluginChip.Label)
		subtitle := fmt.Sprintf("立即启动 %s 插件界面", pluginChip.Label)
		if q != "" {
			title = fmt.Sprintf("在「%s」中运行：%s", pluginChip.Label, q)
			subtitle = fmt.Sprintf("直接将「%s」作为指令参数传入 %s", q, pluginChip.Label)
		}
		intents = append(intents, SmartIntent{
			ID:          "intent:plugin:" + pluginChip.PluginID,
			Kind:        "plugin_run",
			Title:       title,
			Subtitle:    subtitle,
			Badge:       "插件",
			PluginID:    pluginChip.PluginID,
			FeatureCode: pluginChip.FeatureCode,
			Payload:     q,
			Note:        q,
			Files:       slices.Clone(filePaths),
		})
	}

	// 2. File chip(s) → Vault auto-version archive (single or batch + project) & Todo attachment.
	if len(fileChips) > 0 {
		targetProj, hasProj := resolveTargetProject(projectChip, projects)
		if hasProj && len(fileChips) == 1 {
			srcPath := fileChips[0].Target
			docName, ext, verLabel := resolveArchiveSuggestion(targetProj.ID, srcPath, suggestFn)
			projDisp := formatProjectCompact(targetProj.Department, targetProj.Project)
			subtitle := "扁平多版本归档到真实项目目录，保留所有历史版本、绝不覆盖旧文件"
			if q != "" {
				subtitle = fmt.Sprintf("备注：%s · 扁平多版本归档，保留所有历史版本、绝不覆盖旧文件", q)
			}
			intents = append(intents, SmartIntent{
				ID:           "intent:vault:" + targetProj.ID,
				Kind:         "vault_archive",
				Title:        fmt.Sprintf("归档为 %s_%s%s（→ %s）", docName, verLabel, ext, projDisp),
				Subtitle:     subtitle,
				Badge:        "归档",
				ProjectID:    targetProj.ID,
				SourcePath:   srcPath,
				DocName:      docName,
				VersionLabel: verLabel,
				Note:         q,
				Files:        []string{srcPath},
			})
		} else if hasProj && len(fileChips) > 1 {
			projDisp := formatProjectCompact(targetProj.Department, targetProj.Project)
			subtitle := "逐一自动递增版本号并归档到真实项目目录，绝不覆盖历史版本"
			if q != "" {
				subtitle = fmt.Sprintf("备注：%s · 逐一自动递增版本号并归档到真实项目目录", q)
			}
			intents = append(intents, SmartIntent{
				ID:        "intent:vault:batch:" + targetProj.ID,
				Kind:      "vault_archive",
				Title:     fmt.Sprintf("批量归档 %d 个文件到 %s", len(fileChips), projDisp),
				Subtitle:  subtitle,
				Badge:     "批量归档",
				ProjectID: targetProj.ID,
				Note:      q,
				Files:     slices.Clone(filePaths),
			})
		}

		todoTitle := fmt.Sprintf("一键加入待办并挂载 %s", fileChips[0].Label)
		if len(fileChips) > 1 {
			todoTitle = fmt.Sprintf("一键加入待办并挂载 %s 等 %d 个文件", fileChips[0].Label, len(fileChips))
		}
		todoSub := "创建新待办并挂载真实文件附件，随时一键打开"
		if q != "" {
			todoSub = fmt.Sprintf("待办说明：%s · 自动挂载文件附件", q)
		}
		projID := ""
		if hasProj {
			projID = targetProj.ID
		}
		intents = append(intents, SmartIntent{
			ID:         "intent:todo:files",
			Kind:       "todo_add",
			Title:      todoTitle,
			Subtitle:   todoSub,
			Badge:      "待办",
			ProjectID:  projID,
			SourcePath: fileChips[0].Target,
			Note:       q,
			Payload:    q,
			Files:      slices.Clone(filePaths),
		})
	}

	// 3. Image chip → Todo with screenshot attachment.
	if len(imageChips) > 0 {
		img := imageChips[0]
		todoName := q
		if todoName == "" {
			todoName = "剪贴板截图待办"
		}
		title := fmt.Sprintf("加入待办并附带截图：%s", todoName)
		subtitle := fmt.Sprintf("待办标题「%s」· 附带截图 %s", todoName, img.Label)
		intents = append(intents, SmartIntent{
			ID:       "intent:todo:image",
			Kind:     "todo_add",
			Title:    title,
			Subtitle: subtitle,
			Badge:    "截图待办",
			Note:     todoName,
			Payload:  todoName,
			ImagePNG: bytes.Clone(img.ImagePNG),
		})
	}

	// 4. Share or URL chip → Favorites import (deduped), Todo add, Open URL.
	var linkChip *ContextChip
	if len(shareChips) > 0 {
		linkChip = &shareChips[0]
	} else if len(urlChips) > 0 {
		linkChip = &urlChips[0]
	}
	if linkChip != nil {
		rawText := strings.TrimSpace(linkChip.RawText)
		if rawText == "" {
			rawText = strings.TrimSpace(linkChip.Target)
		}
		targetURL := strings.TrimSpace(linkChip.Target)
		if targetURL == "" {
			targetURL = ExtractFirstURL(rawText)
		}

		favSub := fmt.Sprintf("来源：%s · 自动提取标题并规范化链接去重", linkChip.Label)
		if q != "" {
			favSub = fmt.Sprintf("附带备注「%s」· 自动提取标题并规范化链接去重", q)
		}
		intents = append(intents, SmartIntent{
			ID:       "intent:fav:" + linkChip.ID,
			Kind:     "fav_import",
			Title:    "识别并收录到三端收藏（自动去重）",
			Subtitle: favSub,
			Badge:    "收藏",
			Payload:  rawText,
			URL:      targetURL,
			Note:     q,
		})

		todoLabel := q
		if todoLabel == "" {
			todoLabel = linkChip.Label
		}
		todoTitle := fmt.Sprintf("将「%s」加入待办稍后处理", linkChip.Label)
		if q != "" {
			todoTitle = fmt.Sprintf("加入待办：%s", q)
		}
		todoSub := "创建待办并保留原始链接，随时一键跳转"
		if targetURL != "" {
			todoSub = fmt.Sprintf("附带链接 %s，可随时一键打开", targetURL)
		}
		intents = append(intents, SmartIntent{
			ID:       "intent:todo:" + linkChip.ID,
			Kind:     "todo_add",
			Title:    todoTitle,
			Subtitle: todoSub,
			Badge:    "待办",
			Payload:  rawText,
			URL:      targetURL,
			Note:     todoLabel,
		})

		intents = append(intents, SmartIntent{
			ID:       "intent:open_url:" + linkChip.ID,
			Kind:     "open_url",
			Title:    fmt.Sprintf("在默认浏览器中打开 %s", linkChip.Label),
			Subtitle: targetURL,
			Badge:    "打开",
			Payload:  targetURL,
			URL:      targetURL,
		})
	}

	// 5. Standalone @project chip (without files/images/links) → enter & filter that Vault project directly.
	if projectChip != nil && len(fileChips) == 0 && len(imageChips) == 0 && linkChip == nil {
		title := fmt.Sprintf("进入「%s」查看归档文档", projectChip.Label)
		subtitle := "切换到部门项目归档并定位到此项目目录"
		if q != "" {
			title = fmt.Sprintf("在「%s」中筛选：%s", projectChip.Label, q)
			subtitle = fmt.Sprintf("进入项目归档并按「%s」过滤文档与版本", q)
		}
		intents = append(intents, SmartIntent{
			ID:        "intent:vault_open:" + projectChip.ProjectID,
			Kind:      "vault_open",
			Title:     title,
			Subtitle:  subtitle,
			Badge:     "项目",
			ProjectID: projectChip.ProjectID,
			Payload:   q,
			Note:      q,
		})
	}

	assignIntentShortcuts(intents)
	return intents
}

// BuildFallbackIntents returns zero-dead-end fallback actions when search yields 0 matches.
func BuildFallbackIntents(query string) []SmartIntent {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	return []SmartIntent{
		{
			ID:       "fallback:todo",
			Kind:     "fallback_todo",
			Title:    fmt.Sprintf("记为新待办「%s」", q),
			Subtitle: "回车直接写入极简万能待办，不打断当前思路",
			Badge:    "新建待办",
			Shortcut: "↵",
			Payload:  q,
			Note:     q,
		},
		{
			ID:       "fallback:files",
			Kind:     "fallback_files",
			Title:    fmt.Sprintf("在全部本地文件中深度检索「%s」", q),
			Subtitle: "切换到极速文件搜索并在已索引目录中查找",
			Badge:    "搜文件",
			Shortcut: "⌘2",
			Payload:  q,
		},
	}
}

func resolveTargetProject(projectChip *ContextChip, projects []vault.VaultProject) (vault.VaultProject, bool) {
	if projectChip != nil {
		for _, p := range projects {
			if p.ID == projectChip.ProjectID {
				return p, true
			}
		}
		if projectChip.ProjectID != "" || projectChip.Label != "" {
			dept, proj := splitProjectLabel(projectChip.Label)
			return vault.VaultProject{
				ID:         projectChip.ProjectID,
				Department: dept,
				Project:    proj,
				DirPath:    projectChip.Target,
			}, true
		}
	}
	if len(projects) > 0 {
		return projects[0], true
	}
	return vault.VaultProject{}, false
}

func splitProjectLabel(label string) (string, string) {
	if parts := strings.SplitN(label, "/", 2); len(parts) == 2 {
		return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	}
	return "", strings.TrimSpace(label)
}

var flatVersionTailRe = regexp.MustCompile(`^(.+?)[_\-\s][vV](\d+(?:\.\d+)*)$`)

func resolveArchiveSuggestion(
	projectID, sourcePath string,
	suggestFn func(projectID, sourcePath string) (vault.VersionSuggestion, error),
) (docName, ext, verLabel string) {
	if suggestFn != nil {
		if sug, err := suggestFn(projectID, sourcePath); err == nil {
			docName = strings.TrimSpace(sug.DocName)
			ext = strings.TrimSpace(sug.Ext)
			rawVer := strings.TrimSpace(sug.SuggestedMinor)
			if rawVer == "" {
				rawVer = strings.TrimSpace(sug.SuggestedMajor)
			}
			verLabel = normalizeDisplayVersion(rawVer)
		}
	}
	if docName == "" || ext == "" {
		base := filepath.Base(strings.TrimSpace(sourcePath))
		parsedExt := strings.ToLower(filepath.Ext(base))
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		if m := flatVersionTailRe.FindStringSubmatch(stem); len(m) == 3 {
			stem = strings.TrimSpace(m[1])
		}
		if docName == "" {
			docName = strings.TrimSpace(stem)
		}
		if ext == "" {
			ext = parsedExt
		}
	}
	if docName == "" {
		docName = "未命名文档"
	}
	if verLabel == "" {
		verLabel = "v1.0"
	}
	return docName, ext, verLabel
}

func normalizeDisplayVersion(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "v1.0"
	}
	clean := strings.TrimPrefix(strings.TrimPrefix(trimmed, "v"), "V")
	if clean == "" {
		return "v1.0"
	}
	return "v" + clean
}

func assignIntentShortcuts(intents []SmartIntent) {
	for i := range intents {
		if i == 0 {
			intents[i].Shortcut = "↵"
		} else {
			intents[i].Shortcut = fmt.Sprintf("⌘%d", i+1)
		}
	}
}

var (
	inlineURLRe = regexp.MustCompile(`https?://[^\s<>"'\]\)，。；：！？（）【】《》\p{Han}]+`)

	cnShareKeywords = []string{
		"复制打开抖音",
		"打开Dou音",
		"打开dou音",
		"抖音搜索",
		"复制此链接",
		"复制本条信息",
		"打开小红书",
		"小红书App",
		"小红书app",
		"的回答 - 知乎",
		" - 知乎",
		"分享自知乎",
	}
)

// ExtractFirstURL extracts the first HTTP(S) URL from freeform text and strips trailing punctuation.
func ExtractFirstURL(s string) string {
	m := inlineURLRe.FindString(s)
	if m == "" {
		return ""
	}
	return strings.TrimRight(m, ".,;:!?，。；：！？)）]】》")
}

// IsLikelyURL reports whether s is a standalone valid http(s) URL without surrounding prose.
func IsLikelyURL(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return false
	}
	for _, r := range trimmed {
		if unicode.IsSpace(r) {
			return false
		}
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if host == "localhost" || net.ParseIP(host) != nil {
		return true
	}
	if !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	return true
}

// IsLikelyCNShareCopy reports whether s looks like Chinese platform share copy text
// from Douyin, Zhihu, or Xiaohongshu (surrounding share prose + link).
func IsLikelyCNShareCopy(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || IsLikelyURL(trimmed) {
		return false
	}

	urls := inlineURLRe.FindAllString(trimmed, -1)
	if len(urls) == 0 {
		return false
	}

	for _, raw := range urls {
		cleaned := strings.TrimRight(raw, ".,;:!?，。；：！？)）]】》")
		if isCNShareHost(cleaned) {
			return true
		}
	}

	for _, kw := range cnShareKeywords {
		if strings.Contains(trimmed, kw) {
			return true
		}
	}
	return false
}

func isCNShareHost(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.Contains(h, "douyin.com") ||
		strings.Contains(h, "iesdouyin.com") ||
		strings.Contains(h, "zhihu.com") ||
		strings.Contains(h, "xiaohongshu.com") ||
		strings.Contains(h, "xhslink.com")
}

func detectSharePlatformLabel(rawText, rawURL string) string {
	if rawURL != "" {
		if u, err := url.Parse(rawURL); err == nil {
			h := strings.ToLower(u.Hostname())
			switch {
			case strings.Contains(h, "douyin.com") || strings.Contains(h, "iesdouyin.com"):
				return "抖音"
			case strings.Contains(h, "zhihu.com"):
				return "知乎"
			case strings.Contains(h, "xiaohongshu.com") || strings.Contains(h, "xhslink.com"):
				return "小红书"
			}
		}
	}
	switch {
	case strings.Contains(rawText, "抖音") || strings.Contains(rawText, "Dou音") || strings.Contains(rawText, "dou音"):
		return "抖音"
	case strings.Contains(rawText, "知乎"):
		return "知乎"
	case strings.Contains(rawText, "小红书"):
		return "小红书"
	default:
		return "三端"
	}
}

func compactHost(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func compactURLLabel(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" {
		return truncateChipRunes(rawURL, 32)
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	p := strings.TrimRight(u.Path, "/")
	if p == "" {
		return host
	}
	return truncateChipRunes(host+p, 36)
}

func truncateChipRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count >= maxRunes-1 {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}
