package ui

import (
	"fmt"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type CompactRowOptions struct {
	Rank, QueueNumber int
	Current, Drawer   bool
	Meta, Danmaku     string
	CoverAction       func() (*ui.SVG, string, func())
	Trailing          func()
}

func CompactVideoRow(p theme.Palette, c Card, o CompactRowOptions) {
	gap, coverWidth := 16, 136
	if o.Drawer || o.QueueNumber > 0 {
		gap, coverWidth = 8, 104
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center)).Children(func() {
		if o.QueueNumber > 0 {
			if o.Current {
				ui.Icon(Play).Style(s.Size(16), s.TextColor(p.Accent))
			} else {
				ui.Text(fmt.Sprint(o.QueueNumber)).Style(theme.Caption, theme.Tabular, s.Width(16), s.TextAlign(s.Center), s.TextColor(p.TextMuted))
			}
		} else {
			if o.Rank > 0 {
				color, bg := p.TextMuted, p.TabHoverBg
				if o.Rank <= 3 {
					color, bg = p.AccentText, p.AccentSoft
				}
				ui.Text(fmt.Sprintf("#%d", o.Rank)).Style(theme.Body, theme.Tabular, s.FontWeight(700), s.Background(bg), s.Radius(theme.RadiusSM), s.Padding(6, 0), s.TextAlign(s.Center), s.TextColor(color), s.Width(36), s.AlignSelf(s.Center))
			}
			ui.Box().Style(s.Width(coverWidth), s.Shrink(0), s.Overflow(s.Clip), s.Radius(theme.RadiusSM)).Children(func() {
				CompactCover(c, 0)
				if o.CoverAction != nil {
					ui.Dynamic(func() {
						icon, label, click := o.CoverAction()
						if click == nil {
							return
						}
						IconButton(icon, label, click,
							theme.HintMotion(), s.Position(s.Absolute), s.Left(compactBadgeInset), s.Top(compactBadgeInset),
							s.Size(24), s.Radius(theme.RadiusXS),
							s.Background(theme.OnDark.BadgeBg), s.TextColor(theme.OnDark.Text),
							s.Hover(s.Background(p.Accent), s.TextColor(p.OnAccent)),
						)
					})
				}
			})
		}
		ui.Column().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			if o.QueueNumber > 0 {
				ui.Text(c.Title).TooltipTruncated().Style(theme.Body, s.MaxLines(1), s.TextColor(p.Text), s.When(o.Current, s.TextColor(p.AccentText)))
			} else {
				ui.Text(c.Title).TooltipTruncated().Style(theme.CardTitle, s.MaxLines(2), s.TextColor(p.Text), s.When(o.Current, s.TextColor(p.AccentText)))
			}
			if !o.Drawer {
				ui.Text(o.Meta).TooltipTruncated().Style(theme.Caption, s.MaxLines(1), s.TextColor(p.TextMuted))
				return
			}
			muted := s.Of(theme.Micro, theme.Tabular, s.TextColor(p.TextMuted), s.MaxLines(1))
			if o.Current || c.Author != "" || c.Date != "" {
				ui.Row().Style(s.Gap(6)).Children(func() {
					if o.Current {
						ui.Text("当前视频").Style(muted, s.TextColor(p.AccentText))
					} else if c.Author != "" {
						ui.Text(c.Author).TooltipTruncated().Style(muted, s.MinWidth(0), s.Shrink(1))
					}
					if c.Date != "" {
						ui.Text(c.Date).Style(muted, s.Shrink(0))
					}
				})
			}
			var stats []string
			if c.Views != "" {
				stats = append(stats, c.Views+" 播放")
			}
			if o.Danmaku != "" {
				stats = append(stats, o.Danmaku+" 弹幕")
			}
			if len(stats) > 0 {
				ui.Text(strings.Join(stats, " · ")).Style(muted)
			}
		})
		if o.Trailing != nil {
			o.Trailing()
		}
	})
}
