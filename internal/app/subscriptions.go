package app

import (
	"context"
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func subscriptionKey(it bili.Subscription) [2]int64 { return [2]int64{int64(it.Type), it.ID} }

func (d *feedData) appendSubscriptions(items []bili.Subscription, more bool) {
	seen := make(map[[2]int64]bool, len(d.subscriptions))
	for _, it := range d.subscriptions {
		seen[subscriptionKey(it)] = true
	}
	n := len(d.subscriptions)
	d.subscriptions = d.subscriptions[:n:n]
	for _, it := range items {
		key := subscriptionKey(it)
		if it.ID > 0 && (it.Type == 11 || it.Type == 21) && !seen[key] {
			seen[key] = true
			d.subscriptions = append(d.subscriptions, it)
		}
	}
	d.more = more && len(d.subscriptions) > n
	d.page++
}

func (a *App) subscriptionGrid(p theme.Palette, f *feed, layout w.GridLayout, cols func() int) {
	open := ui.NewSignal(false)
	var selected bili.Subscription
	w.VirtualGrid(layout, cols, func() []bili.Subscription {
		if d := f.state.Get(); d != nil {
			return d.subscriptions
		}
		return nil
	}, subscriptionKey, func(it bili.Subscription) {
		label := "收藏夹"
		if it.Type == 21 {
			label = "合集"
		}
		w.VideoCard(p, w.Card{Title: it.Title, CoverURL: it.Cover, Author: it.Upper.Name, Duration: fmt.Sprintf("%s · %d", label, it.Count)}, func(bool) { selected = it; open.Set(true) })
	})
	w.DialogFrame(p, open, "订阅内容", 680, 16, func(panel ui.Element, p theme.Palette) {
		folder := selected
		panel.Style(s.Height(s.Percent(80)), s.MaxHeight(760))
		w.DialogTitle(folder.Title, "关闭订阅内容", func() { open.Set(false) }, nil)
		a.subscriptionVideos(p, folder)
	})
}

// Use a separate feed so paging or closing a subscription can never change
// the user's own active folder, edit actions or personal favorites badge.
func (a *App) subscriptionVideos(p theme.Palette, folder bili.Subscription) {
	f, scroll := newFeed(), ui.NewScrollState()
	client := a.bili
	load := func(more bool) {
		data := feedData{}
		if more {
			old := f.state.Peek()
			if !canAppend(old) {
				return
			}
			data = *old
			data.loadingMore = true
		}
		a.request(f, data, func(ctx context.Context, d *feedData) error {
			rows, next, err := client.SubscriptionVideos(ctx, folder, d.page+1)
			if err != nil {
				return err
			}
			n := len(d.items)
			d.appendPage(rows)
			d.more = next && len(d.items) > n
			return nil
		}, nil)
	}
	ui.OnCleanup(f.reset)
	ui.OnCleanup(ui.Current().After(0, func() { load(false) }))
	more := func() { load(true) }
	watchScrollBottom(scroll, f, more)
	ui.DynamicOn(func() bool { return f.state.Get().hasItems() }, func(has bool) {
		if !has {
			ui.DynamicOn(f.state.Get, func(d *feedData) {
				switch {
				case d == nil || d.loading:
					for range 3 {
						w.CompactRowSkeleton(p)
					}
				case d.errText != "":
					w.StateCard(p, w.Bookmark, "内容加载失败", d.errText, "重试", func() { load(false) })
				default:
					w.StateCard(p, w.Bookmark, "暂无可播放的视频", "", "刷新", func() { load(false) })
				}
			})
			return
		}
		layout := feedLayout(p, scroll, f, more)
		layout.Estimate = 106
		w.VirtualGrid(layout, func() int { return 1 }, func() []bili.VideoItem {
			if d := f.state.Get(); d != nil {
				return d.items
			}
			return nil
		}, func(v bili.VideoItem) string { return v.BVID }, func(v bili.VideoItem) { a.videoRow(p, "", 0, snapshot(v), liveCard(v)) })
	})
}
