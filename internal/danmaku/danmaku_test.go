package danmaku

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
)

func TestChronologicalAppendMatchesFullMerge(t *testing.T) {
	items := []bili.DanmakuItem{{TimeSec: 2, Text: "第一段"}, {TimeSec: 359, Text: "前方高能"}, {TimeSec: 361, Text: "前方高能!"}, {TimeSec: 365, Text: "前方高能"}, {TimeSec: 399, Text: "前方高能"}}
	for _, o := range []Options{{}, {MergeEnabled: true, FuzzyMerge: true, EnlargeMerged: true}, {MergeEnabled: true, DensityLimit: 1}} {
		first := Append(Batch{}, items[:2], o)
		second := Append(first, items[2:4], o)
		third := Append(second, items[4:], o)
		if !slices.Equal(first.Bullets, Process(items[:2], o)) || !slices.Equal(second.Bullets, Process(items[:4], o)) || !slices.Equal(third.Bullets, Process(items, o)) {
			t.Fatal("inconsistent boundary", o, third.Bullets)
		}
	}
}

func TestFullWidthAirdrop(t *testing.T) {
	if got := extractTimestamps("空降 1：02 和 1：02：03"); !slices.Equal(got, []float64{62, 3723}) {
		t.Fatal(got)
	}
}

func TestCanonical(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"哈哈哈哈哈", "哈哈"},
		{"哈哈！", "哈哈"},
		{"哈哈哈哈", "哈哈"},
		{"2333333", "233"},
		{"２３３", "233"},
		{"前方高能！！！", "前方高能"},
		{"  Ｈｅｌｌｏ　Ｗｏｒｌｄ！ ", "helloworld"},
		{"wwwwww", "ww"},
		{"草草草草", "草草"},
		{"（前方高能）", "前方高能"},
		{"", ""},
		{"！！！", ""},
	}
	for _, tc := range cases {
		if got := Canonical(tc.raw); got != tc.want {
			t.Errorf("Canonical(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if Canonical("哈哈哈哈哈") != Canonical("哈哈！") {
		t.Error("repeated run and punctuation should canonicalize equally")
	}
	if Canonical("2333333") != Canonical("２３３") {
		t.Error("full-width digits should canonicalize equally")
	}
	if !Similar("前方高能", "前方高能啊") {
		t.Error("expected fuzzy similarity for one insertion")
	}
	if Similar("前方高能", "前方低空") {
		t.Error("unexpected similarity")
	}
	if Similar("哈哈", "哈哈呀") {
		t.Error("short strings should not fuzzy match")
	}
}

func TestProcessClusteringAndWindow(t *testing.T) {
	items := []bili.DanmakuItem{
		{ID: 4, TimeSec: 60, Mode: 1, Text: "哈哈哈哈"},
		{ID: 1, TimeSec: 10, Mode: 1, Text: "哈哈哈哈哈"},
		{ID: 2, TimeSec: 12, Mode: 1, Text: "哈哈！"},
		{ID: 3, TimeSec: 20, Mode: 1, Text: "哈哈"},
	}
	opts := Options{MergeEnabled: true, MergeWindowSec: 30, EnlargeMerged: true, FuzzyMerge: true}
	got := Process(items, opts)
	if len(got) != 2 {
		t.Fatalf("got %d bullets: %+v", len(got), got)
	}
	if got[0].TimeSec != 10 || got[0].ID != 1 || got[0].Count != 3 || got[0].RawText != "哈哈哈哈哈" {
		t.Fatalf("first cluster wrong: %+v", got[0])
	}
	if got[0].DisplayText != "哈哈哈哈哈 ×3" {
		t.Fatalf("display = %q", got[0].DisplayText)
	}
	wantScale := float32(1 + 0.08*math.Log2(3))
	if math.Abs(float64(got[0].Scale-wantScale)) > 1e-5 {
		t.Fatalf("scale = %v want %v", got[0].Scale, wantScale)
	}
	if got[1].TimeSec != 60 || got[1].Count != 1 || got[1].DisplayText != "哈哈哈哈" || got[1].Scale != 1 {
		t.Fatalf("outside-window bullet wrong: %+v", got[1])
	}
}

func TestProcessFuzzyMergingAndScaleCap(t *testing.T) {
	items := []bili.DanmakuItem{
		{ID: 1, TimeSec: 10, Mode: 1, Text: "前方高能"},
		{ID: 2, TimeSec: 12, Mode: 1, Text: "前方高能啊"},
		{ID: 3, TimeSec: 14, Mode: 1, Text: "前方高能！"},
	}
	exact := Process(items, Options{MergeEnabled: true, MergeWindowSec: 30})
	if len(exact) != 2 || exact[0].Count != 2 {
		t.Fatalf("exact only: %+v", exact)
	}
	got := Process(items, Options{MergeEnabled: true, FuzzyMerge: true, MergeWindowSec: 30, EnlargeMerged: true})
	if len(got) != 1 || got[0].Count != 3 || got[0].RawText != "前方高能" {
		t.Fatalf("fuzzy merge failed: %+v", got)
	}
	if got[0].DisplayText != "前方高能 ×3" {
		t.Fatalf("display = %q", got[0].DisplayText)
	}

	var many []bili.DanmakuItem
	for i := 0; i < 100; i++ {
		many = append(many, bili.DanmakuItem{ID: int64(i + 1), TimeSec: 5 + float64(i)*0.05, Mode: 1, Text: "草"})
	}
	got = Process(many, Options{MergeEnabled: true, MergeWindowSec: 30, EnlargeMerged: true})
	if len(got) != 1 || got[0].Count != 100 {
		t.Fatalf("expected one merged cluster, got %+v", got)
	}
	if math.Abs(float64(got[0].Scale-1.38)) > 1e-6 {
		t.Fatalf("scale cap = %v", got[0].Scale)
	}
	got = Process(many, Options{MergeEnabled: true, MergeWindowSec: 30, EnlargeMerged: false})
	if got[0].Scale != 1 {
		t.Fatalf("scale without enlarge = %v", got[0].Scale)
	}
}

func TestProcessFiltersAndScorer(t *testing.T) {
	items := []bili.DanmakuItem{
		{ID: 1, TimeSec: 1, Mode: 5, Text: "顶部"},
		{ID: 2, TimeSec: 2, Mode: 4, Text: "底部"},
		{ID: 3, TimeSec: 3, Mode: 1, Text: "滚动"},
		{ID: 4, TimeSec: 4, Mode: 1, Text: "这是 SPAM 消息"},
		{ID: 5, TimeSec: 5, Mode: 1, Text: "12345"},
		{ID: 6, TimeSec: 6, Mode: 1, Text: "保留内容", MidHash: "DEADBEEF"},
		{ID: 7, TimeSec: 7, Mode: 1, Text: "刷屏广告", MidHash: "cafebabe"},
		{ID: 8, TimeSec: 8, Mode: 1, Text: "正常弹幕"},
	}
	s := &testScorer{}
	got := Process(items, Options{
		BlockTop:      true,
		BlockRegex:    []string{`^\d+$`, "["},
		BlockKeywords: []string{"spam"},
		BlockUsers:    []string{"deadbeef"},
		Scorer:        s,
		MinScore:      0.5,
	})
	if len(got) != 3 || got[0].ID != 2 || got[1].ID != 3 || got[2].ID != 8 {
		t.Fatalf("filters wrong: %+v", got)
	}

	got = Process(items, Options{BlockBottom: true, BlockScroll: true})
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("mode filters wrong: %+v", got)
	}
}

type testScorer struct{}

func (testScorer) Score(item bili.DanmakuItem) float64 {
	if strings.Contains(item.Text, "广告") {
		return 0.1
	}
	return 0.9
}

func TestDensityLimit(t *testing.T) {
	var items []bili.DanmakuItem
	for i := 0; i < 50; i++ {
		items = append(items, bili.DanmakuItem{ID: int64(i + 1), TimeSec: 1, Mode: 1, Text: strings.Repeat("a", i+1) + string(rune('0'+i%10))})
	}
	got := Process(items, Options{DensityLimit: 10})
	if len(got) != 10 {
		t.Fatalf("density limit produced %d bullets", len(got))
	}
}

func TestDetectAirdropsDanmakuConsensus(t *testing.T) {
	items := []bili.DanmakuItem{
		{ID: 1, TimeSec: 8, Mode: 1, Text: "空降 02:35"},
		{ID: 2, TimeSec: 10, Mode: 1, Text: "感谢课代表 2:36"},
		{ID: 3, TimeSec: 12, Mode: 1, Text: "恰饭结束 2分35秒"},
		{ID: 4, TimeSec: 5, Mode: 1, Text: "00:10 笑死"},
		{ID: 5, TimeSec: 6, Mode: 1, Text: "空降 00:10"}, // backward / too close
	}
	pts := DetectAirdrops(items, nil, 300)
	if len(pts) != 1 {
		t.Fatalf("expected 1 airdrop point, got %+v", pts)
	}
	p := pts[0]
	if math.Abs(p.TargetSec-155.5) > 1 {
		t.Fatalf("target = %v", p.TargetSec)
	}
	if p.Votes < 3 {
		t.Fatalf("votes = %d", p.Votes)
	}
	if p.Label != "跳过广告" && p.Label != "弹幕空降" {
		t.Fatalf("label = %q", p.Label)
	}
	if p.TriggerSec < 8 || p.TriggerSec > 12 {
		t.Fatalf("trigger = %v", p.TriggerSec)
	}

	// Backward timestamps alone are rejected.
	back := DetectAirdrops([]bili.DanmakuItem{{TimeSec: 200, Text: "空降 02:35"}}, nil, 300)
	if len(back) != 0 {
		t.Fatalf("backward airdrop accepted: %+v", back)
	}
	// Timestamp beyond video duration is rejected.
	out := DetectAirdrops([]bili.DanmakuItem{{TimeSec: 10, Text: "空降 05:00"}}, nil, 300)
	if len(out) != 0 {
		t.Fatalf("out-of-duration airdrop accepted: %+v", out)
	}
}

func TestDetectAirdropsPinnedComment(t *testing.T) {
	comments := []bili.Comment{
		{Pinned: true, Content: "课代表来了：空降 02:35"},
		{Likes: 3, Content: "空降 02:35"}, // not pinned and not popular, ignored
	}
	pts := DetectAirdrops(nil, comments, 300)
	if len(pts) != 1 {
		t.Fatalf("expected 1 pinned airdrop point, got %+v", pts)
	}
	p := pts[0]
	if math.Abs(p.TargetSec-155) > 0.01 || p.Votes != 2 || math.Abs(p.TriggerSec-65) > 0.01 {
		t.Fatalf("pinned point wrong: %+v", p)
	}
	if p.Label != "弹幕空降" && p.Label != "跳过广告" {
		t.Fatalf("label = %q", p.Label)
	}
}

func TestDetectAirdropsCommentCorroboration(t *testing.T) {
	items := []bili.DanmakuItem{
		{TimeSec: 5, Mode: 1, Text: "空降 02:35"},
	}
	comments := []bili.Comment{
		{Likes: 50, Content: "广告结束 2分35秒"},
	}
	pts := DetectAirdrops(items, comments, 300)
	if len(pts) != 1 {
		t.Fatalf("expected corroborated point, got %+v", pts)
	}
	if pts[0].Votes != 2 || math.Abs(pts[0].TargetSec-155) > 0.01 || math.Abs(pts[0].TriggerSec-5) > 0.01 {
		t.Fatalf("corroborated point wrong: %+v", pts[0])
	}
}

func TestProcessLargeStream(t *testing.T) {
	items := make([]bili.DanmakuItem, 10000)
	for i := range items {
		items[i] = bili.DanmakuItem{
			ID:      int64(i),
			TimeSec: float64(i) * 0.1,
			Mode:    1,
			Text:    "前方高能",
		}
	}
	start := time.Now()
	got := Process(items, Options{MergeEnabled: true, MergeWindowSec: 30, EnlargeMerged: true})
	if len(got) == 0 {
		t.Fatal("no output")
	}
	t.Logf("processed 10000 items in %v into %d bullets", time.Since(start), len(got))
}

func TestDetectAirdropsScale(t *testing.T) {
	const total = 5000
	comments := make([]bili.Comment, 0, total)
	for i := 0; i < 3000; i++ {
		comments = append(comments, bili.Comment{Likes: 50, Content: "空降 02:35"})
	}
	for i := 0; i < 2000; i++ {
		comments = append(comments, bili.Comment{Likes: 50, Content: "空降 04:10"})
	}
	start := time.Now()
	pts := DetectAirdrops(nil, comments, 300)
	elapsed := time.Since(start)
	t.Logf("DetectAirdrops with %d votes took %v", total, elapsed)
	if elapsed >= 20*time.Millisecond {
		t.Fatalf("DetectAirdrops with %d votes took %v, want < 20ms", total, elapsed)
	}
	if len(pts) != 2 {
		t.Fatalf("expected 2 airdrop points, got %+v", pts)
	}
	if math.Abs(pts[0].TargetSec-155) > 0.01 || pts[0].Votes != 3000 || math.Abs(pts[0].TriggerSec-65) > 0.01 {
		t.Fatalf("first point wrong: %+v", pts[0])
	}
	if math.Abs(pts[1].TargetSec-250) > 0.01 || pts[1].Votes != 2000 || math.Abs(pts[1].TriggerSec-160) > 0.01 {
		t.Fatalf("second point wrong: %+v", pts[1])
	}
}
