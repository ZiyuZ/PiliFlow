package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo/ui"
)

func (a *App) blocked(v tabs.VideoSnapshot) bool {
	a.filterVersion.Get()
	f := a.cfg.Get().Filter
	if a.dismissedBVIDs[videoKey(v)] || slices.Contains(f.BlockedAuthorMIDs, v.AuthorMID) {
		return true
	}
	value := strings.ToLower(v.Title + "\n" + v.Author)
	for _, k := range f.BlockedKeywords {
		if k != "" && strings.Contains(value, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

func videoKey(v tabs.VideoSnapshot) string {
	if v.BVID != "" {
		return v.BVID
	}
	return v.ID
}

func (a *App) dismissVideo(v tabs.VideoSnapshot) {
	key := videoKey(v)
	if len(a.dismissedBVIDs) >= 500 && !a.dismissedBVIDs[key] {
		for old := range a.dismissedBVIDs {
			delete(a.dismissedBVIDs, old)
			break
		}
	}
	a.dismissedBVIDs[key] = true
	a.filterVersion.Set(a.filterVersion.Peek() + 1)
}

func (a *App) blockAuthor(mid int64) {
	a.change(func(c *store.Config) {
		if !slices.Contains(c.Filter.BlockedAuthorMIDs, mid) {
			c.Filter.BlockedAuthorMIDs = append(slices.Clone(c.Filter.BlockedAuthorMIDs), mid)
		}
	})
	a.toast("已在本机屏蔽该 UP 主")
}

func (a *App) filterSettings() {
	input := ui.NewSignal("")
	add := func() {
		k := strings.TrimSpace(input.Peek())
		if k == "" {
			return
		}
		a.change(func(c *store.Config) {
			if !slices.ContainsFunc(c.Filter.BlockedKeywords, func(s string) bool { return strings.EqualFold(k, s) }) {
				c.Filter.BlockedKeywords = append(slices.Clone(c.Filter.BlockedKeywords), k)
			}
		})
		input.Set("")
	}
	w.SettingsRow("屏蔽关键词", "匹配标题或 UP 主名称", func() {
		ui.TextInput(input).Placeholder("输入关键词").OnSubmit(add)
		ui.Button("添加").OnClick(add)
	})
	ui.Dynamic(func() {
		f := a.cfg.Get().Filter
		for i, k := range f.BlockedKeywords {
			w.SettingsRow(k, "", func() {
				ui.Button("移除").OnClick(func() {
					a.change(func(c *store.Config) {
						c.Filter.BlockedKeywords = slices.Delete(slices.Clone(f.BlockedKeywords), i, i+1)
					})
				})
			})
		}
		w.SettingsRow(fmt.Sprintf("已屏蔽 %d 位 UP 主", len(f.BlockedAuthorMIDs)), "仅在本机生效", func() {
			ui.Button("清空").OnClick(func() { a.change(func(c *store.Config) { c.Filter.BlockedAuthorMIDs = nil }) })
		})
	})
}
