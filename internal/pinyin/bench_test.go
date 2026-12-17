package pinyin

import "testing"

func BenchmarkMatchScoreHitASCII(b *testing.B) {
	target := Build("Visual Studio Code")
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if MatchScore(target, "vsc") == 0 {
			b.Fatal("expected hit")
		}
	}
}

func BenchmarkMatchScoreMissASCII(b *testing.B) {
	target := Build("project_architecture_specification_2026_v2.docx")
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if MatchScore(target, "zxq") != 0 {
			b.Fatal("expected miss")
		}
	}
}

func BenchmarkMatchScorePinyinPolyphone(b *testing.B) {
	target := Build("网易云音乐年度财务报告.pdf")
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if MatchScore(target, "wyyyy") == 0 {
			b.Fatal("expected hit")
		}
	}
}

func BenchmarkBuildHan(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		_ = Build("2026年度集团财务预算复盘报告_v2.0.docx")
	}
}
