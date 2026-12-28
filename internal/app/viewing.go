package app

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Measure elapsed listening time, independent of seek distance and playback speed.
func (a *App) watchViewingTime() {
	ctx := ui.Current()
	type source struct {
		id          tabs.TabID
		uid, author string
	}
	current := ui.NewMemo(func() source {
		id := a.tabs.PlayingID.Get()
		auth := a.auth.Get()
		if id == "" || a.ctrl.Status.Get() != player.Playing || a.cfg.Get().Player.Incognito || auth.IsBooting() || a.paused.Get() {
			return source{}
		}
		return source{id, auth.Account.UID, a.video(id).Author}
	})
	ui.Effect(func() {
		active := current.Get()
		if active.id == "" {
			return
		}
		start := time.Now()
		flush := func() {
			now := time.Now()
			sec := min(10, int(now.Sub(start)/time.Second))
			if sec <= 0 {
				return
			}
			start = start.Add(time.Duration(sec) * time.Second)
			all := maps.Clone(a.viewing.Peek())
			days := maps.Clone(all[active.uid])
			if days == nil {
				days = make(map[string]store.ViewingDay)
			}
			day := now.Format(time.DateOnly)
			entry := days[day]
			entry.Hours[now.Hour()] += sec
			if active.author != "" {
				entry.Authors = maps.Clone(entry.Authors)
				if entry.Authors == nil {
					entry.Authors = make(map[string]int)
				}
				entry.Authors[active.author] += sec
			}
			days[day] = entry
			cutoff := now.AddDate(0, 0, -29).Format(time.DateOnly)
			for date := range days {
				if date < cutoff {
					delete(days, date)
				}
			}
			all[active.uid] = days
			a.viewing.Set(all)
		}
		var tick func()
		var stop func()
		tick = func() { flush(); stop = ctx.After(10*time.Second, tick) }
		stop = ctx.After(10*time.Second, tick)
		ui.OnCleanup(func() { stop(); flush() })
	})
}

func (a *App) viewingPage(p theme.Palette, scroll *ui.ScrollState) {
	ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18)).Children(func() {
		ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(14), s.Wrap(true)).Children(func() {
			ui.Text("历史").Style(theme.PageTitle, s.AlignSelf(s.Baseline), s.TextColor(p.Text))
			a.historyTabs(p, scroll)
		})
		w.TrackFeed(ui.ScrollView(), scroll).Style(s.Size(s.Fill)).Children(func() {
			ui.Column().Style(a.feedContent(), s.Gap(12)).Children(func() {
				ui.Dynamic(func() {
					if a.cfg.Get().Player.Incognito {
						ui.Text("无痕模式下不显示观看统计")
						return
					}
					uid := a.auth.Get().Account.UID
					days := a.viewing.Get()[uid]
					now := time.Now()
					authors := map[string]int{}
					var total, today, week int
					var hours [24]int
					for i := range 30 {
						entry := days[now.AddDate(0, 0, -i).Format(time.DateOnly)]
						for h, n := range entry.Hours {
							hours[h] += n
							total += n
							if i < 7 {
								week += n
							}
							if i == 0 {
								today += n
							}
						}
						for name, n := range entry.Authors {
							authors[name] += n
						}
					}
					duration := func(sec int) string {
						switch {
						case sec >= 3600:
							if sec/60%60 == 0 {
								return fmt.Sprintf("%d 小时", sec/3600)
							}
							return fmt.Sprintf("%d 小时 %d 分", sec/3600, sec/60%60)
						case sec >= 60:
							return fmt.Sprintf("%d 分钟", sec/60)
						default:
							return fmt.Sprintf("%d 秒", sec)
						}
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						for i, title := range []string{"今天", "近 7 天", "近 30 天"} {
							ui.Column().Style(s.Grow(1), s.Gap(6), s.Padding(18), s.Radius(theme.RadiusMD), s.Background(p.Surface)).Children(func() {
								ui.Text(title).Style(theme.Caption, s.TextColor(p.TextMuted))
								ui.Text(duration([]int{today, week, total}[i])).Style(theme.SectionTitle, theme.Tabular, s.TextColor(p.Text))
							})
						}
					})
					ui.Text("只统计本机实际播放时长，包含仅音频和后台播放。暂停记录历史后停止统计。").Style(theme.Caption, s.TextColor(p.TextMuted))
					if total == 0 {
						return
					}
					peak := slices.Index(hours[:], slices.Max(hours[:]))
					ui.Text(fmt.Sprintf("近 30 天 · 最常观看时段 %02d:00 – %02d:00", peak, (peak+1)%24)).Style(theme.SectionTitle, s.TextColor(p.Text))
					names := slices.Sorted(maps.Keys(authors))
					slices.SortStableFunc(names, func(x, y string) int { return cmp.Compare(authors[y], authors[x]) })
					for _, name := range names[:min(8, len(names))] {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
							ui.Text(name).Style(theme.Body, s.Width(180), s.MaxLines(1), s.TextColor(p.Text))
							ui.Box().Style(s.Width(0), s.Grow(1), s.Height(7), s.Radius(4), s.Background(p.Hairline)).Children(func() {
								ui.Box().Style(s.Width(s.Percent(100*float32(authors[name])/float32(authors[names[0]]))), s.Height(7), s.Radius(4), s.Background(p.Accent))
							})
							ui.Text(duration(authors[name])).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextSecondary))
						})
					}
					ui.Button("清空本机统计").Style(s.AlignSelf(s.Start)).OnClick(w.ConfirmDialog(p, "清空本机统计", "仅清除此账号的本机观看统计，保留观看历史。", func() {
						all := maps.Clone(a.viewing.Peek())
						delete(all, uid)
						a.viewing.Set(all)
						if a.scheduleSessionSave != nil {
							a.scheduleSessionSave()
						}
					}))
				})
			})
		})
	})
}
