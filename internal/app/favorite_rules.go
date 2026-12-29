package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type folderMatcher struct {
	authors, keywords []string
}

func parseFolderRule(r store.FavoriteRule) folderMatcher {
	parse := func(text string) []string {
		terms := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r == ',' || r == '，' })
		for i := range terms {
			terms[i] = strings.TrimSpace(terms[i])
		}
		return slices.DeleteFunc(terms, func(s string) bool { return s == "" })
	}
	return folderMatcher{parse(r.Authors), parse(r.Keywords)}
}

func (m folderMatcher) matches(v bili.VideoItem) bool {
	if len(m.authors) > 0 && !slices.Contains(m.authors, strings.ToLower(v.Author)) &&
		(v.AuthorMID <= 0 || !slices.Contains(m.authors, strconv.FormatInt(v.AuthorMID, 10))) {
		return false
	}
	if len(m.keywords) == 0 {
		return len(m.authors) > 0
	}
	title := strings.ToLower(v.Title)
	return slices.ContainsFunc(m.keywords, func(k string) bool { return strings.Contains(title, k) })
}

func (a *App) matchingFolders(v bili.VideoItem, triple bool) map[int64]bool {
	uid := a.auth.Peek().Account.UID
	matched := make(map[int64]bool)
	for _, r := range a.cfg.Peek().FavoriteRules {
		if r.UID == uid && (!triple || r.Triple) && parseFolderRule(r).matches(v) {
			matched[r.FolderID] = true
		}
	}
	return matched
}

func (a *App) setFolderRule(rule store.FavoriteRule) {
	a.change(func(c *store.Config) { replaceFolderRule(c, rule) })
}

func replaceFolderRule(c *store.Config, rule store.FavoriteRule) {
	c.FavoriteRules = slices.DeleteFunc(c.FavoriteRules, func(r store.FavoriteRule) bool {
		return r.UID == rule.UID && r.FolderID == rule.FolderID
	})
	m := parseFolderRule(rule)
	if len(m.authors)+len(m.keywords) > 0 {
		c.FavoriteRules = append(c.FavoriteRules, rule)
	}
}

func (a *App) clearFolderRule(id int64) {
	a.setFolderRule(store.FavoriteRule{UID: a.auth.Peek().Account.UID, FolderID: id})
}

func (a *App) folderRuleDialog(p theme.Palette) func(bili.FavFolder) {
	open := ui.NewSignal(false)
	var folder bili.FavFolder
	w.DialogFrame(p, open, "自动整理规则", 430, 16, func(_ ui.Element, p theme.Palette) {
		uid := a.auth.Peek().Account.UID
		rule := store.FavoriteRule{UID: uid, FolderID: folder.ID}
		for _, r := range a.cfg.Peek().FavoriteRules {
			if r.UID == uid && r.FolderID == folder.ID {
				rule = r
				break
			}
		}
		authors, keywords, triple := ui.NewSignal(rule.Authors), ui.NewSignal(rule.Keywords), ui.NewSignal(rule.Triple)
		close := func() { open.Set(false) }
		w.DialogTitle("自动整理规则", "关闭规则", close, nil)
		ui.Text("符合规则的视频会默认勾选「"+folder.Title+"」，保存前可取消勾选。").Style(theme.Body, s.Width(s.Fill))
		ui.TextInput(authors).Label("UP 主名称或 UID").Placeholder("UP 主完整名称或 UID").Style(s.Width(s.Fill))
		ui.TextInput(keywords).Label("标题关键词").Placeholder("标题包含的关键词").Style(s.Width(s.Fill))
		ui.Text("同一栏用逗号分隔，符合任意一项即可。两栏都填写时，视频须同时符合两栏条件。").Style(theme.Caption, s.TextColor(p.TextMuted), s.Width(s.Fill))
		ui.Checkbox(triple, "三连时将新收藏的视频自动加入此收藏夹")
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button("清除规则").OnClick(func() { a.clearFolderRule(folder.ID); close() })
			ui.Spacer()
			ui.Button("取消").OnClick(close)
			ui.PrimaryButton("保存").OnClick(func() {
				rule.Authors, rule.Keywords, rule.Triple = strings.TrimSpace(authors.Peek()), strings.TrimSpace(keywords.Peek()), triple.Peek()
				a.setFolderRule(rule)
				close()
			})
		})
	})
	return func(f bili.FavFolder) { folder = f; open.Set(true) }
}

type folderCopy struct {
	folder bili.FavFolder
	aids   []int64
}

// The preview and the write use the same immutable set of source videos.
func (a *App) organizeFolderDialog(p theme.Palette) func(*feedData) {
	open := ui.NewSignal(false)
	var plan []folderCopy
	var source int64
	var uid string
	w.DialogFrame(p, open, "整理已加载的视频", 420, 16, func(_ ui.Element, p theme.Palette) {
		close := func() { open.Set(false) }
		w.DialogTitle("整理已加载的视频", "取消整理", close, nil)
		ui.Text("将符合规则的视频复制到以下收藏夹，原收藏会保留。").Style(theme.Body, s.Width(s.Fill))
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(min(220, len(plan)*32))).Children(func() {
			for _, job := range plan {
				privacy := "公开"
				if job.folder.Attr&1 != 0 {
					privacy = "私密"
				}
				ui.Text(fmt.Sprintf("%s · %s · %d 条", job.folder.Title, privacy, len(job.aids))).Style(theme.Body, s.Height(32), s.MaxLines(1))
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Spacer()
			ui.Button("取消").OnClick(close)
			ui.PrimaryButton("确认复制").Disabled(a.libraryBusy.Get).OnClick(func() {
				if uid != a.auth.Peek().Account.UID {
					close()
					return
				}
				client, src, account, jobs := a.bili, source, uid, plan
				if a.libraryWrite(func(ctx context.Context) error {
					for _, job := range jobs {
						if err := client.CopyFavVideos(ctx, account, src, job.folder.ID, job.aids); err != nil {
							return err
						}
					}
					return nil
				}, func(ok bool) {
					if ok {
						a.toast("已按规则复制收藏")
					}
					if d := a.feeds[tabs.SectionFavorites].state.Peek(); d != nil && d.folderID == src {
						a.reloadFolder(src)
					}
				}) {
					close()
				}
			})
		})
	})
	return func(d *feedData) {
		uid, source, plan = a.auth.Peek().Account.UID, d.folderID, nil
		for _, rule := range a.cfg.Peek().FavoriteRules {
			if rule.UID != uid || rule.FolderID == source {
				continue
			}
			i := slices.IndexFunc(d.folders, func(f bili.FavFolder) bool { return f.ID == rule.FolderID })
			if i < 0 {
				continue
			}
			matcher := parseFolderRule(rule)
			job := folderCopy{folder: d.folders[i]}
			for _, item := range d.items {
				if item.AID > 0 && matcher.matches(item) {
					job.aids = append(job.aids, item.AID)
				}
			}
			if len(job.aids) > 0 {
				plan = append(plan, job)
			}
		}
		if len(plan) == 0 {
			a.toast("没有匹配的视频，可在目标收藏夹的「管理」中设置规则")
			return
		}
		open.Set(true)
	}
}
