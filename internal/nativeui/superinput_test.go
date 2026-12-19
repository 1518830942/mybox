package nativeui

import (
	"errors"
	"strings"
	"testing"

	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/vault"
)

func sampleTestPlugins() []plugins.PluginInfo {
	return []plugins.PluginInfo{
		{
			Enabled:   true,
			IsBuiltin: true,
			Manifest: plugins.Manifest{
				ID:          "bili-music",
				Name:        "B 站音乐",
				Version:     "2.0.0",
				Description: "搜索 Bilibili 音乐、歌单、Live 与翻唱，支持原生迷你悬浮播放器。",
				Features: []plugins.Feature{
					{
						Code:    "bili-music",
						Explain: "搜索 B 站音乐并打开迷你悬浮窗",
						Cmds:    []string{"b站音乐", "b站", "音乐", "听歌", "bz", "bili", "music"},
					},
				},
			},
		},
		{
			Enabled:   true,
			IsBuiltin: true,
			Manifest: plugins.Manifest{
				ID:          "quick-notes",
				Name:        "速记便签",
				Version:     "2.0.0",
				Description: "随手记录灵感与临时草稿，支持独立数据持久化与悬浮置顶。",
				Features: []plugins.Feature{
					{
						Code:    "quick-notes",
						Explain: "打开速记便签",
						Cmds:    []string{"便签", "速记", "bq", "note", "notes"},
					},
				},
			},
		},
		{
			Enabled:   false,
			IsBuiltin: false,
			Manifest: plugins.Manifest{
				ID:          "disabled-tool",
				Name:        "已停用工具",
				Version:     "1.0.0",
				Description: "停用的插件不应出现在 @ 候选列表",
				Features: []plugins.Feature{
					{
						Code:    "disabled-main",
						Explain: "停用插件测试",
						Cmds:    []string{"disabled", "ty"},
					},
				},
			},
		},
	}
}

func sampleTestProjects() []vault.VaultProject {
	return []vault.VaultProject{
		{
			ID:           "prj_1",
			Department:   "产品部",
			Project:      "官网改版",
			DirPath:      "/tmp/vault/产品部/官网改版",
			DocCount:     4,
			VersionCount: 11,
		},
		{
			ID:           "prj_2",
			Department:   "技术部",
			Project:      "后端重构",
			DirPath:      "/tmp/vault/技术部/后端重构",
			DocCount:     2,
			VersionCount: 5,
		},
	}
}

func TestSuperInputSlashCatalogOrderAndFields(t *testing.T) {
	cmds := BuiltinSlashCommands()
	wantOrder := []struct {
		command   string
		title     string
		targetTab string
	}{
		{"/file", "极速文件搜索", "files"},
		{"/vault", "部门项目归档与多版本", "vault"},
		{"/todo", "极简万能待办", "todo"},
		{"/fav", "三端收藏与积灰提醒", "favorites"},
		{"/plugins", "JS 插件中心", "plugins"},
		{"/update", "检查应用内更新", "settings:update"},
		{"/settings", "偏好设置与快捷键", "settings"},
	}

	if len(cmds) != len(wantOrder) {
		t.Fatalf("BuiltinSlashCommands len = %d, want %d", len(cmds), len(wantOrder))
	}
	for i, w := range wantOrder {
		got := cmds[i]
		if got.Command != w.command || got.Title != w.title || got.TargetTab != w.targetTab {
			t.Errorf("cmd[%d] = (%q, %q, %q), want (%q, %q, %q)",
				i, got.Command, got.Title, got.TargetTab, w.command, w.title, w.targetTab)
		}
		if len(got.Aliases) == 0 {
			t.Errorf("cmd[%d] %q has empty aliases", i, got.Command)
		}
	}

	// Mutating returned slice must not pollute subsequent calls.
	cmds[0].Command = "/mutated"
	cmds[0].Aliases[0] = "mutated"
	fresh := BuiltinSlashCommands()
	if fresh[0].Command != "/file" || fresh[0].Aliases[0] != "wj" {
		t.Fatalf("BuiltinSlashCommands returned aliased backing data: %+v", fresh[0])
	}
}

func TestMatchSlashCommands(t *testing.T) {
	if all := MatchSlashCommands(""); len(all) != 7 || all[0].Command != "/file" || all[6].Command != "/settings" {
		t.Fatalf("empty filter should return all 7 commands in canonical order, got %d", len(all))
	}

	cases := []struct {
		filter  string
		wantTop string
	}{
		{"file", "/file"},
		{"/file", "/file"},
		{"wj", "/file"},
		{"wenjian", "/file"},
		{"文件", "/file"},
		{"f", "/file"},
		{"vault", "/vault"},
		{"gd", "/vault"},
		{"guidang", "/vault"},
		{"归档", "/vault"},
		{"xm", "/vault"},
		{"xiangmu", "/vault"},
		{"项目", "/vault"},
		{"v", "/vault"},
		{"todo", "/todo"},
		{"db", "/todo"},
		{"daiban", "/todo"},
		{"待办", "/todo"},
		{"t", "/todo"},
		{"fav", "/fav"},
		{"sc", "/fav"},
		{"shoucang", "/fav"},
		{"收藏", "/fav"},
		{"c", "/fav"},
		{"plugins", "/plugins"},
		{"cj", "/plugins"},
		{"chajian", "/plugins"},
		{"插件", "/plugins"},
		{"p", "/plugins"},
		{"update", "/update"},
		{"gx", "/update"},
		{"gengxin", "/update"},
		{"更新", "/update"},
		{"u", "/update"},
		{"settings", "/settings"},
		{"sz", "/settings"},
		{"shezhi", "/settings"},
		{"设置", "/settings"},
		{"s", "/settings"},
		{"快捷键", "/settings"},
	}

	for _, tc := range cases {
		got := MatchSlashCommands(tc.filter)
		if len(got) == 0 {
			t.Errorf("MatchSlashCommands(%q) returned 0 matches, want top %q", tc.filter, tc.wantTop)
			continue
		}
		if got[0].Command != tc.wantTop {
			t.Errorf("MatchSlashCommands(%q)[0] = %q, want %q", tc.filter, got[0].Command, tc.wantTop)
		}
	}

	// Normal Chinese words & unrelated strings must return 0 matches (crucial for dunhao dismissal).
	noMatchCases := []string{"苹果", "香蕉", "明天开会", "xyz", "ab", "你好"}
	for _, q := range noMatchCases {
		if got := MatchSlashCommands(q); len(got) != 0 {
			t.Errorf("MatchSlashCommands(%q) = %+v, want empty", q, got)
		}
	}
}

func TestMatchAtTargets(t *testing.T) {
	plugs := sampleTestPlugins()
	projs := sampleTestProjects()

	// Empty filter returns all enabled plugins + all projects, excluding disabled plugins.
	all := MatchAtTargets("", plugs, projs)
	if len(all) != 4 {
		t.Fatalf("empty MatchAtTargets len = %d, want 4 (2 enabled plugins + 2 projects)", len(all))
	}
	for _, item := range all {
		if item.PluginID == "disabled-tool" {
			t.Fatalf("disabled plugin must never be returned by MatchAtTargets")
		}
	}

	cases := []struct {
		filter   string
		wantKind string
		wantID   string
	}{
		{"bz", "plugin", "plugin:bili-music"},
		{"bili", "plugin", "plugin:bili-music"},
		{"music", "plugin", "plugin:bili-music"},
		{"b站", "plugin", "plugin:bili-music"},
		{"bq", "plugin", "plugin:quick-notes"},
		{"note", "plugin", "plugin:quick-notes"},
		{"sj", "plugin", "plugin:quick-notes"},
		{"便签", "plugin", "plugin:quick-notes"},
		{"gw", "project", "project:prj_1"},
		{"cp", "project", "project:prj_1"},
		{"guanwang", "project", "project:prj_1"},
		{"产品", "project", "project:prj_1"},
		{"官网改版", "project", "project:prj_1"},
		{"hd", "project", "project:prj_2"},
		{"js", "project", "project:prj_2"},
	}

	for _, tc := range cases {
		got := MatchAtTargets(tc.filter, plugs, projs)
		if len(got) == 0 {
			t.Errorf("MatchAtTargets(%q) returned 0 matches, want %q", tc.filter, tc.wantID)
			continue
		}
		if got[0].Kind != tc.wantKind || got[0].ID != tc.wantID {
			t.Errorf("MatchAtTargets(%q)[0] = (%q, %q), want (%q, %q)",
				tc.filter, got[0].Kind, got[0].ID, tc.wantKind, tc.wantID)
		}
	}

	// Disabled plugin must never match even on exact trigger cmd.
	if got := MatchAtTargets("disabled", plugs, projs); len(got) != 0 {
		t.Errorf("disabled plugin matched on exact cmd: %+v", got)
	}

	// Multi-feature plugin selects the feature code that actually matched.
	multi := []plugins.PluginInfo{
		{
			Enabled: true,
			Manifest: plugins.Manifest{
				ID:   "toolbox",
				Name: "开发工具箱",
				Features: []plugins.Feature{
					{Code: "json-fmt", Explain: "JSON 格式化", Cmds: []string{"json"}},
					{Code: "base64-enc", Explain: "Base64 编解码", Cmds: []string{"b64", "base64"}},
				},
			},
		},
	}
	res := MatchAtTargets("b64", multi, nil)
	if len(res) != 1 || res[0].FeatureCode != "base64-enc" {
		t.Fatalf("multi-feature MatchAtTargets(\"b64\") = %+v, want FeatureCode=base64-enc", res)
	}
}

func TestParseInputTrigger(t *testing.T) {
	cases := []struct {
		name         string
		raw          string
		wantKind     TriggerKind
		wantRune     rune
		wantFilter   string
		wantPrefix   string
		wantIsDunhao bool
	}{
		// Empty / whitespace
		{"empty", "", TriggerNone, 0, "", "", false},
		{"spaces_only", "   ", TriggerNone, 0, "", "", false},

		// "@" and full-width "＠"
		{"at_root_empty", "@", TriggerAt, '@', "", "", false},
		{"at_root_filter", "@bz", TriggerAt, '@', "bz", "", false},
		{"fullwidth_at_root", "＠gw", TriggerAt, '＠', "gw", "", false},
		{"at_after_space", "帮我听歌 @bz", TriggerAt, '@', "bz", "帮我听歌 ", false},
		{"fullwidth_at_after_cjk_space", "归档\u3000＠cp", TriggerAt, '＠', "cp", "归档\u3000", false},
		{"email_never_triggers", "foo@bar.com", TriggerNone, 0, "", "", false},
		{"email_after_text_never_triggers", "contact foo@bar.com", TriggerNone, 0, "", "", false},
		{"fullwidth_email_never_triggers", "foo＠bar.com", TriggerNone, 0, "", "", false},
		{"at_with_trailing_space", "@bz ", TriggerNone, 0, "", "", false},
		{"at_with_space_and_arg", "@bz 晴天", TriggerNone, 0, "", "", false},

		// "/" and full-width "／"
		{"slash_root_empty", "/", TriggerSlash, '/', "", "", false},
		{"slash_root_filter", "/file", TriggerSlash, '/', "file", "", false},
		{"fullwidth_slash_root", "／wj", TriggerSlash, '／', "wj", "", false},
		{"slash_after_space", "打开 /todo", TriggerSlash, '/', "todo", "打开 ", false},
		{"slash_leading_spaces", "  /vault", TriggerSlash, '/', "vault", "  ", false},
		{"slash_unknown_still_slash", "/xyz", TriggerSlash, '/', "xyz", "", false},
		{"url_never_triggers", "https://example.com", TriggerNone, 0, "", "", false},
		{"url_with_path_never_triggers", "https://example.com/a/b", TriggerNone, 0, "", "", false},
		{"date_never_triggers", "2026/12/19", TriggerNone, 0, "", "", false},
		{"fraction_never_triggers", "a/b", TriggerNone, 0, "", "", false},
		{"unix_path_never_triggers", "/Users/alice/Desktop/方案.pdf", TriggerNone, 0, "", "", false},
		{"double_slash_never_triggers", "//comment", TriggerNone, 0, "", "", false},
		{"slash_trailing_space", "/file ", TriggerNone, 0, "", "", false},
		{"slash_followed_by_word", "/file 方案", TriggerNone, 0, "", "", false},

		// Chinese dunhao "、" IME-safe behavior
		{"dunhao_root_empty_shows_palette", "、", TriggerSlash, '、', "", "", true},
		{"dunhao_matches_pinyin_alias", "、wj", TriggerSlash, '、', "wj", "", true},
		{"dunhao_matches_chinese_alias", "、文件", TriggerSlash, '、', "文件", "", true},
		{"dunhao_after_space_matches", "切到 、todo", TriggerSlash, '、', "todo", "切到 ", true},
		{"dunhao_non_matching_chinese_dismisses", "、苹果", TriggerNone, 0, "", "", false},
		{"dunhao_non_matching_sentence_dismisses", "、明天开会", TriggerNone, 0, "", "", false},
		{"dunhao_mid_word_punctuation_never_triggers", "苹果、香蕉", TriggerNone, 0, "", "", false},
		{"dunhao_mid_word_matching_suffix_never_triggers", "苹果、文件", TriggerNone, 0, "", "", false},
		{"dunhao_trailing_space", "、 ", TriggerNone, 0, "", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseInputTrigger(tc.raw)
			if got.Kind != tc.wantKind {
				t.Fatalf("ParseInputTrigger(%q).Kind = %v, want %v (full=%+v)", tc.raw, got.Kind, tc.wantKind, got)
			}
			if tc.wantKind == TriggerNone {
				return
			}
			if got.TriggerRune != tc.wantRune {
				t.Errorf("TriggerRune = %q, want %q", got.TriggerRune, tc.wantRune)
			}
			if got.Filter != tc.wantFilter {
				t.Errorf("Filter = %q, want %q", got.Filter, tc.wantFilter)
			}
			if got.PrefixBefore != tc.wantPrefix {
				t.Errorf("PrefixBefore = %q, want %q", got.PrefixBefore, tc.wantPrefix)
			}
			if got.IsDunhao != tc.wantIsDunhao {
				t.Errorf("IsDunhao = %v, want %v", got.IsDunhao, tc.wantIsDunhao)
			}
			if tc.raw[:got.TriggerPos] != got.PrefixBefore {
				t.Errorf("TriggerPos=%d slices prefix %q, want %q", got.TriggerPos, tc.raw[:got.TriggerPos], got.PrefixBefore)
			}
		})
	}
}

func TestChipConstructorsAndBackspaceStateMachine(t *testing.T) {
	// Constructors
	fc := MakeFileChip("/Users/alice/Desktop/需求方案_v1.0.docx")
	if fc.Kind != "file" || fc.Label != "需求方案_v1.0.docx" || fc.Target != "/Users/alice/Desktop/需求方案_v1.0.docx" {
		t.Fatalf("MakeFileChip unexpected: %+v", fc)
	}

	rawPNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A}
	ic := MakeImageChip("", rawPNG)
	rawPNG[0] = 0x00 // mutate original to ensure defensive copy
	if ic.Kind != "image" || ic.Label != "剪贴板截图" || len(ic.ImagePNG) != 6 || ic.ImagePNG[0] != 0x89 {
		t.Fatalf("MakeImageChip unexpected or aliased: %+v", ic)
	}

	uc := MakeURLChip("https://www.zhihu.com/question/12345")
	if uc.Kind != "url" || uc.Target != "https://www.zhihu.com/question/12345" || !strings.Contains(uc.Label, "zhihu.com") {
		t.Fatalf("MakeURLChip unexpected: %+v", uc)
	}

	sc := MakeShareChip("8.92 复制打开抖音，看看【Go教程】 https://v.douyin.com/iRN123/")
	if sc.Kind != "share" || sc.Target != "https://v.douyin.com/iRN123/" || !strings.Contains(sc.Label, "抖音") {
		t.Fatalf("MakeShareChip unexpected: %+v", sc)
	}

	proj := sampleTestProjects()[0]
	pc := MakeProjectChip(proj)
	if pc.Kind != "project" || pc.ProjectID != proj.ID || pc.Label != "产品部 / 官网改版" {
		t.Fatalf("MakeProjectChip unexpected: %+v", pc)
	}

	plug := sampleTestPlugins()[0]
	plc := MakePluginChip(plug, "")
	if plc.Kind != "plugin" || plc.PluginID != "bili-music" || plc.FeatureCode != "bili-music" || plc.Label != "B 站音乐" {
		t.Fatalf("MakePluginChip unexpected: %+v", plc)
	}

	// Pure StepBackspaceOnChips tests
	next, armed, removed := StepBackspaceOnChips(nil, "")
	if len(next) != 0 || armed != "" || removed != nil {
		t.Fatalf("empty StepBackspaceOnChips should no-op, got len=%d armed=%q removed=%v", len(next), armed, removed)
	}

	orig := []ContextChip{pc, fc}
	// 1st Backspace arms last chip without deleting
	next1, armed1, rem1 := StepBackspaceOnChips(orig, "")
	if len(next1) != 2 || armed1 != fc.ID || rem1 != nil {
		t.Fatalf("1st Backspace: got len=%d armed=%q rem=%v, want len=2 armed=%q rem=nil",
			len(next1), armed1, rem1, fc.ID)
	}

	// Typing a character while armed unarms and prevents deletion
	armedAfterTyping := UnarmOnTyping(armed1)
	if armedAfterTyping != "" {
		t.Fatalf("UnarmOnTyping = %q, want empty", armedAfterTyping)
	}
	nextAfterType, armedAgain, remAfterType := StepBackspaceOnChips(next1, armedAfterTyping)
	if len(nextAfterType) != 2 || armedAgain != fc.ID || remAfterType != nil {
		t.Fatalf("Backspace after typing must only re-arm, not delete: len=%d armed=%q rem=%v",
			len(nextAfterType), armedAgain, remAfterType)
	}

	// Stale armedID (not last chip) arms last chip without deleting
	nextStale, armedStale, remStale := StepBackspaceOnChips(orig, pc.ID)
	if len(nextStale) != 2 || armedStale != fc.ID || remStale != nil {
		t.Fatalf("stale armedID should arm last chip, got len=%d armed=%q rem=%v", len(nextStale), armedStale, remStale)
	}

	// 2nd Backspace while armed deletes last chip
	next2, armed2, rem2 := StepBackspaceOnChips(next1, armed1)
	if len(next2) != 1 || next2[0].ID != pc.ID || armed2 != "" || rem2 == nil || rem2.ID != fc.ID {
		t.Fatalf("2nd Backspace: got len=%d armed=%q rem=%+v", len(next2), armed2, rem2)
	}
	// Ensure original slice still intact
	if len(orig) != 2 {
		t.Fatalf("StepBackspaceOnChips mutated caller slice")
	}

	// ChipList stateful wrapper
	var cl ChipList
	cl.Add(pc)
	cl.Add(MakeProjectChip(sampleTestProjects()[1])) // singleton kind replaces prior project chip
	if len(cl.Items) != 1 || cl.Items[0].ProjectID != "prj_2" {
		t.Fatalf("ChipList singleton project replacement failed: %+v", cl.Items)
	}
	cl.Add(fc)
	cl.Add(fc) // duplicate file ID dedups
	if len(cl.Items) != 2 {
		t.Fatalf("ChipList dedup failed: len=%d", len(cl.Items))
	}
	if rem, aid := cl.Backspace(); rem != nil || aid != fc.ID || !cl.IsArmed(fc.ID) {
		t.Fatalf("ChipList 1st Backspace failed: rem=%v aid=%q", rem, aid)
	}
	cl.OnTyping()
	if cl.IsArmed(fc.ID) {
		t.Fatalf("ChipList OnTyping should disarm")
	}
	cl.Backspace() // re-arm
	rem, aid := cl.Backspace()
	if rem == nil || rem.ID != fc.ID || aid != "" || len(cl.Items) != 1 {
		t.Fatalf("ChipList 2nd Backspace failed: rem=%+v aid=%q len=%d", rem, aid, len(cl.Items))
	}
}

func TestSmartIntents(t *testing.T) {
	plugs := sampleTestPlugins()
	projs := sampleTestProjects()

	t.Run("plugin_chip_runs_plugin_with_payload", func(t *testing.T) {
		chips := []ContextChip{MakePluginChip(plugs[0], "bili-music")}
		intents := BuildSmartIntents(chips, "周杰伦 晴天", projs, nil)
		if len(intents) == 0 {
			t.Fatalf("expected plugin_run intent")
		}
		top := intents[0]
		if top.Kind != "plugin_run" || top.PluginID != "bili-music" || top.FeatureCode != "bili-music" || top.Payload != "周杰伦 晴天" || top.Shortcut != "↵" {
			t.Fatalf("unexpected plugin intent: %+v", top)
		}
	})

	t.Run("single_file_with_project_chip_auto_versions_and_offers_todo", func(t *testing.T) {
		chips := []ContextChip{
			MakeProjectChip(projs[1]),
			MakeFileChip("/Users/alice/Downloads/架构方案_v1.0.docx"),
		}
		calledProj := ""
		suggestFn := func(projectID, sourcePath string) (vault.VersionSuggestion, error) {
			calledProj = projectID
			return vault.VersionSuggestion{
				DocName:        "架构方案",
				Ext:            ".docx",
				SuggestedMajor: "2.0",
				SuggestedMinor: "1.1",
			}, nil
		}

		intents := BuildSmartIntents(chips, "补充接口评审结论", projs, suggestFn)
		if calledProj != "prj_2" {
			t.Fatalf("suggestFn called with projectID=%q, want prj_2", calledProj)
		}
		if len(intents) < 2 {
			t.Fatalf("expected vault_archive + todo_add, got %d", len(intents))
		}
		top := intents[0]
		wantTitle := "归档为 架构方案_v1.1.docx（→ 技术部/后端重构）"
		if top.Kind != "vault_archive" || top.Title != wantTitle || top.VersionLabel != "v1.1" || top.Note != "补充接口评审结论" || top.Shortcut != "↵" {
			t.Fatalf("unexpected top vault_archive intent: %+v", top)
		}
		if !strings.Contains(top.Subtitle, "补充接口评审结论") || !strings.Contains(top.Subtitle, "扁平多版本") {
			t.Errorf("vault_archive subtitle should include note and flat multi-version reassurance: %q", top.Subtitle)
		}
		second := intents[1]
		if second.Kind != "todo_add" || !strings.Contains(second.Title, "架构方案_v1.0.docx") || second.Note != "补充接口评审结论" {
			t.Fatalf("unexpected 2nd todo_add intent: %+v", second)
		}
	})

	t.Run("single_file_defaults_to_first_project_and_fallback_version_on_error", func(t *testing.T) {
		chips := []ContextChip{MakeFileChip("/tmp/预算表.xlsx")}
		suggestFn := func(projectID, sourcePath string) (vault.VersionSuggestion, error) {
			if projectID != "prj_1" {
				t.Errorf("expected default first project prj_1, got %q", projectID)
			}
			return vault.VersionSuggestion{}, errors.New("db busy")
		}
		intents := BuildSmartIntents(chips, "", projs, suggestFn)
		if len(intents) != 2 {
			t.Fatalf("got %d intents, want 2", len(intents))
		}
		if intents[0].Kind != "vault_archive" || intents[0].Title != "归档为 预算表_v1.0.xlsx（→ 产品部/官网改版）" {
			t.Fatalf("unexpected fallback version intent: %+v", intents[0])
		}
	})

	t.Run("single_file_without_any_projects_offers_todo_top", func(t *testing.T) {
		chips := []ContextChip{MakeFileChip("/tmp/合同.pdf")}
		intents := BuildSmartIntents(chips, "周五前盖章", nil, nil)
		if len(intents) != 1 || intents[0].Kind != "todo_add" || intents[0].Shortcut != "↵" {
			t.Fatalf("expected single todo_add top intent, got %+v", intents)
		}
	})

	t.Run("image_chip_creates_screenshot_todo_intent", func(t *testing.T) {
		png := []byte{0x89, 0x50, 0x4E, 0x47}
		chips := []ContextChip{MakeImageChip("屏幕截图.png", png)}

		// Empty query uses default title "剪贴板截图待办".
		intentsEmpty := BuildSmartIntents(chips, "", projs, nil)
		if len(intentsEmpty) != 1 || intentsEmpty[0].Kind != "todo_add" ||
			!strings.Contains(intentsEmpty[0].Title, "加入待办并附带截图") ||
			intentsEmpty[0].Note != "剪贴板截图待办" || len(intentsEmpty[0].ImagePNG) != 4 {
			t.Fatalf("unexpected image intent (empty query): %+v", intentsEmpty)
		}

		// Non-empty query uses query as title.
		intentsWithQuery := BuildSmartIntents(chips, "修复登录弹窗对齐", projs, nil)
		if len(intentsWithQuery) != 1 || intentsWithQuery[0].Note != "修复登录弹窗对齐" ||
			!strings.Contains(intentsWithQuery[0].Title, "修复登录弹窗对齐") {
			t.Fatalf("unexpected image intent (with query): %+v", intentsWithQuery)
		}
	})

	t.Run("share_and_url_chips_emit_fav_todo_open_in_order", func(t *testing.T) {
		shareText := "极简桌面改造！ http://xhslink.com/a/BcDeF 复制本条信息，打开小红书App查看"
		intents := BuildSmartIntents([]ContextChip{MakeShareChip(shareText)}, "周末整理书桌", projs, nil)
		if len(intents) != 3 {
			t.Fatalf("share chip intents len = %d, want 3", len(intents))
		}
		if intents[0].Kind != "fav_import" || intents[0].Title != "识别并收录到三端收藏（自动去重）" || intents[0].URL != "http://xhslink.com/a/BcDeF" || intents[0].Shortcut != "↵" {
			t.Fatalf("unexpected 1st intent: %+v", intents[0])
		}
		if intents[1].Kind != "todo_add" || intents[1].URL != "http://xhslink.com/a/BcDeF" || intents[1].Note != "周末整理书桌" {
			t.Fatalf("unexpected 2nd intent: %+v", intents[1])
		}
		if intents[2].Kind != "open_url" || intents[2].URL != "http://xhslink.com/a/BcDeF" {
			t.Fatalf("unexpected 3rd intent: %+v", intents[2])
		}

		urlIntents := BuildSmartIntents([]ContextChip{MakeURLChip("https://github.com/egoist/mygo")}, "", projs, nil)
		if len(urlIntents) != 3 || urlIntents[0].Kind != "fav_import" || urlIntents[1].Kind != "todo_add" || urlIntents[2].Kind != "open_url" {
			t.Fatalf("unexpected url chip intents: %+v", urlIntents)
		}
	})

	t.Run("fallback_intents_zero_dead_end", func(t *testing.T) {
		if fb := BuildFallbackIntents("   "); len(fb) != 0 {
			t.Fatalf("blank query should yield 0 fallback intents, got %+v", fb)
		}
		fb := BuildFallbackIntents("买咖啡豆")
		if len(fb) != 2 {
			t.Fatalf("fallback intents len = %d, want 2", len(fb))
		}
		if fb[0].Kind != "fallback_todo" || fb[0].Title != "记为新待办「买咖啡豆」" || fb[0].Shortcut != "↵" {
			t.Fatalf("unexpected fallback[0]: %+v", fb[0])
		}
		if fb[1].Kind != "fallback_files" || fb[1].Title != "在全部本地文件中深度检索「买咖啡豆」" {
			t.Fatalf("unexpected fallback[1]: %+v", fb[1])
		}
	})
}

func TestSuperInputURLAndCNShareDetection(t *testing.T) {
	urlCases := []struct {
		input string
		want  bool
	}{
		{"https://github.com/egoist/mygo", true},
		{"http://localhost:8080/health", true},
		{"http://127.0.0.1:3000", true},
		{"  HTTPS://www.zhihu.com/question/12345  ", true},
		{"https://", false},
		{"http://no-dot-host", false},
		{"ftp://example.com/file.zip", false},
		{"看看这个 https://example.com", false},
		{"/Users/alice/test.txt", false},
		{"", false},
	}
	for _, tc := range urlCases {
		if got := IsLikelyURL(tc.input); got != tc.want {
			t.Errorf("IsLikelyURL(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}

	shareCases := []struct {
		input string
		want  bool
	}{
		{"8.92 复制打开抖音，看看【某某作品】 https://v.douyin.com/iRN123/ 09/12", true},
		{"复制此链接，打开Dou音搜索，直接观看视频！ https://www.iesdouyin.com/share/video/123/", true},
		{"有哪些相见恨晚的效率工具？ - 张三的回答 - 知乎 https://www.zhihu.com/question/12345/answer/67890", true},
		{"极简桌面改造指南 http://xhslink.com/a/AbCdEf 复制本条信息，打开小红书App查看", true},
		{"周末露营攻略 https://www.xiaohongshu.com/explore/65abc123", true},
		// Bare URL is URL, not share copy
		{"https://www.zhihu.com/question/12345", false},
		{"https://v.douyin.com/iRN123/", false},
		// Generic prose + non-CN link
		{"看看这个项目 https://github.com/egoist/mygo", false},
		// Normal chat text mentioning platform names without any link
		{"我今天刷了一会抖音和小红书还有知乎", false},
		{"", false},
	}
	for _, tc := range shareCases {
		if got := IsLikelyCNShareCopy(tc.input); got != tc.want {
			t.Errorf("IsLikelyCNShareCopy(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}

	if got := ExtractFirstURL("推荐阅读：https://zhuanlan.zhihu.com/p/12345，很实用！"); got != "https://zhuanlan.zhihu.com/p/12345" {
		t.Errorf("ExtractFirstURL trimmed punctuation wrong: %q", got)
	}
}

func TestSuperInputSlashPluginsNoUToolsJargon(t *testing.T) {
	cmds := BuiltinSlashCommands()
	foundPlugins := false
	for _, cmd := range cmds {
		if strings.Contains(strings.ToLower(cmd.Title), "utools") ||
			strings.Contains(strings.ToLower(cmd.Subtitle), "utools") {
			t.Errorf("slash command %q still contains uTools jargon: title=%q subtitle=%q",
				cmd.Command, cmd.Title, cmd.Subtitle)
		}
		if cmd.Command == "/plugins" {
			foundPlugins = true
			if cmd.TargetTab != "plugins" {
				t.Errorf("/plugins TargetTab = %q, want %q", cmd.TargetTab, "plugins")
			}
			if strings.TrimSpace(cmd.Subtitle) == "" {
				t.Errorf("/plugins Subtitle must not be empty")
			}
		}
	}
	if !foundPlugins {
		t.Fatalf("BuiltinSlashCommands missing /plugins entry")
	}
}

func TestSuperInputStandaloneProjectChipAndMultiFileBatch(t *testing.T) {
	projs := sampleTestProjects()

	t.Run("standalone_project_chip_empty_query_emits_vault_open", func(t *testing.T) {
		pc := MakeProjectChip(projs[0])
		intents := BuildSmartIntents([]ContextChip{pc}, "", projs, nil)
		if len(intents) != 1 {
			t.Fatalf("expected exactly 1 vault_open intent, got %d: %+v", len(intents), intents)
		}
		got := intents[0]
		if got.Kind != "vault_open" {
			t.Errorf("Kind = %q, want %q", got.Kind, "vault_open")
		}
		if got.ProjectID != projs[0].ID {
			t.Errorf("ProjectID = %q, want %q", got.ProjectID, projs[0].ID)
		}
		if !strings.Contains(got.Title, pc.Label) {
			t.Errorf("Title %q should mention project label %q", got.Title, pc.Label)
		}
		if got.Payload != "" {
			t.Errorf("Payload = %q, want empty", got.Payload)
		}
		if got.Shortcut != "↵" {
			t.Errorf("Shortcut = %q, want ↵", got.Shortcut)
		}
	})

	t.Run("standalone_project_chip_with_query_emits_vault_open_payload", func(t *testing.T) {
		pc := MakeProjectChip(projs[1])
		intents := BuildSmartIntents([]ContextChip{pc}, "  接口评审  ", projs, nil)
		if len(intents) != 1 {
			t.Fatalf("expected exactly 1 vault_open intent, got %d: %+v", len(intents), intents)
		}
		got := intents[0]
		if got.Kind != "vault_open" || got.ProjectID != projs[1].ID {
			t.Fatalf("unexpected intent identity: %+v", got)
		}
		if !strings.Contains(got.Title, pc.Label) || !strings.Contains(got.Title, "接口评审") {
			t.Errorf("Title %q should mention project label %q and query", got.Title, pc.Label)
		}
		if got.Payload != "接口评审" {
			t.Errorf("Payload = %q, want %q", got.Payload, "接口评审")
		}
		if got.Shortcut != "↵" {
			t.Errorf("Shortcut = %q, want ↵", got.Shortcut)
		}
	})

	t.Run("multi_dropped_files_with_project_emits_batch_vault_archive_and_todo_add", func(t *testing.T) {
		f1 := "/Users/alice/Downloads/需求说明.pdf"
		f2 := "/Users/alice/Downloads/视觉规范.docx"
		chips := []ContextChip{
			MakeProjectChip(projs[1]),
			MakeFileChip(f1),
			MakeFileChip(f2),
		}
		intents := BuildSmartIntents(chips, "评审定稿材料", projs, nil)
		if len(intents) != 2 {
			t.Fatalf("expected 2 intents (batch vault_archive + todo_add), got %d: %+v", len(intents), intents)
		}

		batch := intents[0]
		if batch.Kind != "vault_archive" {
			t.Fatalf("intents[0].Kind = %q, want %q", batch.Kind, "vault_archive")
		}
		if batch.ProjectID != projs[1].ID {
			t.Errorf("batch ProjectID = %q, want %q", batch.ProjectID, projs[1].ID)
		}
		if batch.Badge != "批量归档" {
			t.Errorf("batch Badge = %q, want %q", batch.Badge, "批量归档")
		}
		if len(batch.Files) != 2 || batch.Files[0] != f1 || batch.Files[1] != f2 {
			t.Errorf("batch Files = %v, want [%q %q]", batch.Files, f1, f2)
		}
		if batch.Note != "评审定稿材料" || batch.Shortcut != "↵" {
			t.Errorf("batch Note=%q Shortcut=%q, want Note=%q Shortcut=↵", batch.Note, batch.Shortcut, "评审定稿材料")
		}

		todoIntent := intents[1]
		if todoIntent.Kind != "todo_add" {
			t.Fatalf("intents[1].Kind = %q, want %q", todoIntent.Kind, "todo_add")
		}
		if len(todoIntent.Files) != 2 || todoIntent.Files[0] != f1 || todoIntent.Files[1] != f2 {
			t.Errorf("todoIntent Files = %v, want [%q %q]", todoIntent.Files, f1, f2)
		}
		if todoIntent.Note != "评审定稿材料" || todoIntent.Shortcut != "⌘2" {
			t.Errorf("todoIntent Note=%q Shortcut=%q, want Note=%q Shortcut=⌘2", todoIntent.Note, todoIntent.Shortcut, "评审定稿材料")
		}
	})
}
