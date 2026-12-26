package app

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestDynamicReadingAndFooter(t *testing.T) {
	for _, style := range []string{"flush", "inset"} {
		a := &App{feedController: newFeedController()}
		var opened bili.LinkTarget
		view := dynamicCard{style: style, like: a.dynamicLikeButton, openTarget: func(dst bili.LinkTarget) { opened = dst }}
		d := &bili.DynamicPost{ID: "312", Author: "作者", Type: "article", CommentOID: 312, Likes: 813, QuoteTitle: "日落前的半小时", Reading: bili.LinkTarget{ArticleID: 71}}
		item := post{live: d, quote: d.QuoteTitle, body: "文章摘要", shares: "12", replies: "57"}
		v := ui.NewTester(func() { ui.Column().Children(func() { view.render(item, theme.Light, true) }) }, 430, 520)
		defer v.Close()
		if err := v.Click("阅读原文"); err != nil || opened != d.Reading {
			t.Fatal(err, opened)
		}
		for _, width := range []float32{360, 430, 760} {
			v.Resize(width, 520)
			for _, liked := range []bool{false, true} {
				a.social.likes[d.ID].Set(likeState{on: liked, count: 813})
				// Find reports the painted bounds, including the like animation.
				v.Advance(300 * time.Millisecond)
				var first ui.Rect
				label := "点赞  813"
				if liked {
					label = "取消点赞  813"
				}
				for i, name := range []string{"转发  12", "评论  57", label} {
					r, ok := v.Find(name)
					if i == 0 {
						first = r
					}
					if !ok || r.W < width/4 || r.W != first.W || r.X+r.W > width || r.X != first.X+float32(i)*first.W {
						t.Fatalf("%s width %g: %s %v (first %v)", style, width, name, r, first)
					}
				}
			}
		}
	}
}

func TestWaterfallDistribution(t *testing.T) {
	for width, want := range map[float32]int{0: 1, 839: 1, 840: 2, 1259: 2, 1260: 3, 2400: 3} {
		if got := waterfallColumns(width); got != want {
			t.Errorf("width %g: got %d, want %d", width, got, want)
		}
	}
	for n := 1; n <= 3; n++ {
		first := distributeWaterfall(posts[:6], n)
		all := distributeWaterfall(posts, n)
		if len(all) != n {
			t.Fatal(len(all))
		}
		for i, col := range first {
			if len(col) == 0 || len(all[i]) < len(col) || !reflect.DeepEqual(col, all[i][:len(col)]) {
				t.Fatalf("page two changed column %d of %d", i, n)
			}
		}
	}
	cols := distributeWaterfall([]post{{video: true}, {film: 1}, {film: 2}}, 2)
	if len(cols[1]) != 2 || cols[1][1].film != 2 {
		t.Fatal("third post did not follow the shorter post")
	}
}

func TestDynamicLayout(t *testing.T) {
	for _, style := range []string{"flush", "inset"} {
		for _, width := range []float32{760, 410, 360} {
			for _, n := range []int{1, 2, 3, 4, 6, 11} {
				t.Run(fmt.Sprintf("%s/%g/%d", style, width, n), func(t *testing.T) {
					cfg := store.DefaultConfig()
					cfg.Appearance.DynamicCardStyle = style
					a := New(cfg, "", tabs.NewManager(), nil)
					defer a.ctrl.Close()
					live := &bili.DynamicPost{Author: "作者", Video: &bili.VideoItem{BVID: "BVtest", Title: strings.Repeat("视频标题", 10), CoverURL: "mock:video", DurationSec: 75}, Images: make([]string, n)}
					for i := range live.Images {
						live.Images[i] = fmt.Sprintf("mock:image%d", i)
					}
					item := post{live: live, when: "今天", video: true, body: "https://example.org/" + strings.Repeat("x", 160), quote: strings.Repeat("引用", 40), source: "来源"}
					var card ui.Element
					v := ui.NewTester(func() { ui.Column().Children(func() { card = a.feedCard(item, theme.Resolve(false), width < 760) }) }, width, 2200)
					defer v.Close()
					bounds := card.Bounds()
					if bounds.W != width || bounds.H <= 0 {
						t.Fatalf("card bounds %v", bounds)
					}
					const eps = .01
					near := func(x, y float32) bool { return x-y < eps && y-x < eps }
					var images []ui.Rect
					for _, node := range v.AccessAll() {
						r := node.UnclippedBounds
						if r.W <= 0 || r.H <= 0 || r.X < bounds.X || r.Y < bounds.Y || r.X+r.W > bounds.X+bounds.W+eps || r.Y+r.H > bounds.Y+bounds.H+eps {
							t.Errorf("%q outside %v: %v", node.Name, bounds, r)
						}
						if node.Role == ui.RoleImage {
							if !near(r.W, node.Bounds.W) || !near(r.H, node.Bounds.H) {
								t.Errorf("clipped %q: %v vs %v", node.Name, r, node.Bounds)
							}
							if strings.HasPrefix(node.Name, "动态配图") {
								images = append(images, r)
							}
						}
					}
					for _, name := range []string{"视频封面", "后台新开", item.quote, item.body, live.Video.Title} {
						if _, ok := v.Find(name); !ok {
							t.Errorf("missing %q", name)
						}
					}
					cover, _ := v.Find("视频封面")
					if style == "flush" {
						if !near(cover.W, cover.H*16/9) || !near(cover.W, width-2) {
							t.Errorf("flush video cover %v (card width %g)", cover, width)
						}
					} else if !near(cover.W, cover.H*16/9) || (width == 760 && !near(cover.W, 176)) || (width < 760 && !near(cover.W, width-34)) {
						t.Errorf("inset video cover %v", cover)
					}
					if len(images) != min(9, n) {
						t.Fatalf("got %d images", len(images))
					}
					if n > 9 && !v.HasExactText("+2") {
						t.Error("missing overflow badge")
					}
					if n == 1 {
						r := images[0]
						if !near(r.W, width-34) || !near(r.H, min(r.W*10/16, 280)) {
							t.Errorf("single image %v", r)
						}
						return
					}
					cols := 3
					if n == 2 || n == 4 {
						cols = 2
					}
					side := (width - 34 - float32(cols-1)*8) / float32(cols)
					for i, r := range images {
						if !near(r.W, side) || !near(r.H, side) || !near(r.X, 17+float32(i%cols)*(side+8)) || !near(r.Y, images[0].Y+float32(i/cols)*(side+8)) {
							t.Errorf("tile %d: %v", i, r)
						}
					}
				})
			}
		}
	}
}

func TestDynamicFeedResize(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	v := ui.NewTester(func() { a.dynamicFeed(theme.Resolve(false), ui.NewScrollState()) }, 800, 1100)
	defer v.Close()
	for _, width := range []float32{800, 1000, 1450, 800} {
		v.Resize(width, 1100)
		v.Frame()
		xs := map[int]bool{}
		for _, node := range v.AccessAll() {
			if strings.HasPrefix(node.Name, "转发  ") {
				xs[int(node.UnclippedBounds.X)] = true
			}
		}
		if want := waterfallColumns(width - 2*theme.PagePadX); len(xs) != want {
			t.Errorf("width %g: got %v, want %d columns", width, xs, want)
		}
	}
}
