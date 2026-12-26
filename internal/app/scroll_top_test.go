package app

import (
	"strconv"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFeedTopNavigation(t *testing.T) {
	for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionDynamic} {
		t.Run(string(sec), func(t *testing.T) {
			a, _, _ := playbackWithClient(t, bili.NewClientWithTransport(articleTransport{}))
			a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "88"}})
			a.social.groups.Set(&result[bili.FollowGroup]{})
			a.jump(sec)
			f := a.feeds[sec]
			d := &feedData{}
			for i := range 80 {
				id := strconv.Itoa(i + 1)
				if sec == tabs.SectionDynamic {
					d.posts = append(d.posts, bili.DynamicPost{ID: id, Text: "动态" + id, Author: "作者"})
				} else {
					d.items = append(d.items, bili.VideoItem{BVID: "BV" + id, Title: "视频" + id})
				}
			}
			f.state.Set(d)
			a.dynamicUnread.Set(12)
			v := ui.NewTester(a.View, 960, 620)
			defer v.Close()
			step := func() { v.Advance(500 * time.Millisecond) }
			step()
			scroll := a.scroll[sec]
			move := func(y float32) { t.Helper(); scroll.ScrollTo(0, y); step() }
			button := func(want bool) {
				t.Helper()
				if _, ok := v.Find("回到顶部"); ok != want {
					t.Fatalf("back to top visible=%v at %v/%v", ok, scroll.Y(), scroll.MaxY())
				}
			}
			move(210)
			button(false)
			move(790)
			button(true)
			step()
			old := a.lastDynamic(a.readingScope(0))
			if sec == tabs.SectionDynamic && old == "" {
				t.Fatal("missing reading point")
			}
			if err := v.Click("回到顶部"); err != nil {
				t.Fatal(err)
			}
			step()
			button(false)
			step()
			if scroll.Y() != 0 || a.lastDynamic(a.readingScope(0)) != old {
				t.Fatal(scroll.Y(), old, a.dynamicMarks)
			}
			move(2400)
			if err := v.Click(sections[sec].title); err != nil {
				t.Fatal(err)
			}
			v.Advance(32 * time.Millisecond)
			if scroll.Y() != 0 {
				t.Fatal("long rail jump", scroll.Y())
			}
			move(280)
			v.Key(0, ui.KeyHome)
			step()
			if scroll.Y() != 0 || d != f.state.Peek() || a.dynamicUnread.Peek() != 12 || a.freshIdx != 0 {
				t.Fatal("Home or feed state", scroll.Y(), a.freshIdx, a.dynamicUnread.Peek())
			}
			if len(v.OwnedWrites())+len(v.Untracked()) > 0 {
				t.Fatal(v.OwnedWrites(), v.Untracked())
			}
		})
	}
}

func TestTopButtonMotionAndEditing(t *testing.T) {
	a := &App{}
	defer theme.ReduceMotion.Set(theme.ReduceMotion.Peek())
	theme.ReduceMotion.Set(false)
	scroll := ui.NewScrollState()
	text := ui.NewSignal("abc")
	v := ui.NewTester(func() {
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			ui.Row().Children(func() { ui.TextInput(text).Label("查询"); a.topButton(theme.Light, scroll) })
			ui.ScrollView().TrackScroll(scroll).Style(s.Height(0), s.Grow(1)).Children(func() {
				ui.Box().Style(s.Height(5000), s.NoShrink(true))
			})
		})
	}, 800, 600)
	defer v.Close()
	step := func() { v.Advance(500 * time.Millisecond) }
	step()
	scroll.ScrollTo(0, 680)
	step()
	if err := v.Click("查询"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyEnd)
	v.Key(0, ui.KeyHome)
	v.Type("x")
	step()
	if text.Peek() != "xabc" || scroll.Y() != 680 {
		t.Fatal("Home in editor", text.Peek(), scroll.Y())
	}
	if err := v.Click("回到顶部"); err != nil {
		t.Fatal(err)
	}
	v.Advance(60 * time.Millisecond)
	if scroll.Y() <= 0 || scroll.Y() >= 680 {
		t.Fatal("short jump should animate", scroll.Y())
	}
	step()
	if scroll.Y() != 0 {
		t.Fatal("short jump unfinished", scroll.Y())
	}
	theme.ReduceMotion.Set(true)
	scroll.ScrollTo(0, 680)
	step()
	if err := v.Click("回到顶部"); err != nil {
		t.Fatal(err)
	}
	v.Advance(16 * time.Millisecond)
	if scroll.Y() != 0 {
		t.Fatal("reduced motion", scroll.Y())
	}
}
