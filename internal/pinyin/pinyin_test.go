package pinyin

import "testing"

func TestBuildAndMatchPinyin(t *testing.T) {
	wechat := Build("微信")
	if wechat.PinyinFull != "weixin" || wechat.PinyinAbbr != "wx" {
		t.Fatalf("unexpected pinyin for 微信: %+v", wechat)
	}

	netease := Build("网易云音乐")
	if MatchScore(netease, "wyyyy") <= 0 {
		t.Fatalf("expected wyyyy to match 网易云音乐 (polyphone 乐=yue), got %+v", netease)
	}
	if MatchScore(netease, "wangyiyunyinyue") <= 0 {
		t.Fatalf("expected wangyiyunyinyue to match 网易云音乐, got %+v", netease)
	}

	vscode := Build("Visual Studio Code")
	if vscode.PinyinAbbr != "vsc" {
		t.Fatalf("unexpected abbr for Visual Studio Code: %+v", vscode)
	}

	// Exact & abbr & full pinyin & fuzzy matches must all score > 0 and preserve ranking.
	sExact := MatchScore(wechat, "微信")
	sAbbr := MatchScore(wechat, "wx")
	sFull := MatchScore(wechat, "weixin")
	sFuzzy := MatchScore(wechat, "wn")
	sMiss := MatchScore(wechat, "xyz")

	if !(sExact > sAbbr && sAbbr > sFull && sFull > sFuzzy && sFuzzy > 0) {
		t.Fatalf("unexpected ranking order: exact=%d abbr=%d full=%d fuzzy=%d", sExact, sAbbr, sFull, sFuzzy)
	}
	if sMiss != 0 {
		t.Fatalf("expected 0 for miss, got %d", sMiss)
	}
	if MatchScore(vscode, "vsc") <= 0 {
		t.Fatalf("expected vsc to match Visual Studio Code")
	}
}
