package ui

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Skeleton placeholders are calm, static blocks: they hold the layout of
// content that is still loading without flashing or repainting on a timer.

func skeletonBlock(width s.Length, height float32, radius float32, color s.Color) ui.Element {
	return ui.Box().Style(s.Width(width), s.Height(height), s.Radius(radius), s.Background(color))
}

func skeletonCircle(size float32, color s.Color) ui.Element {
	return ui.Box().Style(s.Size(size), s.Shrink(0), s.Radius(theme.RadiusPill), s.Background(color))
}

// VideoCardSkeleton stands in for a grid video card: a 16:9 cover, two
// title bars and a short meta bar.
func VideoCardSkeleton(p theme.Palette) ui.Element {
	return cardSkeleton(p, 16.0/9)
}

func PosterCardSkeleton(p theme.Palette) ui.Element {
	return cardSkeleton(p, 3.0/4)
}

func cardSkeleton(p theme.Palette, aspect float32) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Radius(theme.RadiusMD), s.Gap(7)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.AspectRatio(aspect), s.Radius(theme.RadiusMD), s.Background(p.SurfaceHover))
		ui.Column().Style(s.Gap(5), s.Padding(0, 3, 6)).Children(func() {
			skeletonBlock(s.Percent(92), 12, theme.RadiusXS, p.SurfaceHover)
			skeletonBlock(s.Percent(64), 12, theme.RadiusXS, p.SurfaceHover)
			skeletonBlock(s.Percent(48), 9, theme.RadiusXS, p.Hairline)
		})
	})
}

// CompactRowSkeleton stands in for a horizontal video row in Hot,
// Watch Later and the drawer's related list.
func CompactRowSkeleton(p theme.Palette) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Padding(12), s.Background(p.Surface), s.Radius(theme.RadiusMD), s.Gap(16), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(136), s.AspectRatio(16.0/9), s.Shrink(0), s.Radius(theme.RadiusMD), s.Background(p.SurfaceHover))
		ui.Column().Style(s.Width(s.Fill), s.Gap(9), s.AlignSelf(s.Center)).Children(func() {
			skeletonBlock(s.Percent(88), 12, theme.RadiusXS, p.SurfaceHover)
			skeletonBlock(s.Percent(52), 10, theme.RadiusXS, p.Hairline)
		})
	})
}

// FeedCardSkeleton stands in for a dynamic feed card: author row, body
// lines and an embedded horizontal video card.
func FeedCardSkeleton(p theme.Palette) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.AlignSelf(s.Center), s.Padding(20, 22), s.Gap(14), s.Background(p.Surface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.Hairline), theme.CardShadow).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			skeletonCircle(38, p.SurfaceHover)
			ui.Column().Style(s.Gap(6)).Children(func() {
				skeletonBlock(120, 11, theme.RadiusXS, p.SurfaceHover)
				skeletonBlock(72, 9, theme.RadiusXS, p.Hairline)
			})
		})
		ui.Column().Style(s.Gap(8)).Children(func() {
			skeletonBlock(s.Percent(100), 11, theme.RadiusXS, p.SurfaceHover)
			skeletonBlock(s.Percent(82), 11, theme.RadiusXS, p.SurfaceHover)
		})
		ui.Row().Style(s.Background(p.Bg), s.Radius(theme.RadiusMD), s.Padding(12), s.Gap(14), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(192), s.AspectRatio(16.0/9), s.Shrink(0), s.Radius(theme.RadiusMD), s.Background(p.SurfaceHover))
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				skeletonBlock(s.Percent(86), 12, theme.RadiusXS, p.SurfaceHover)
				skeletonBlock(s.Percent(44), 10, theme.RadiusXS, p.Hairline)
			})
		})
	})
}

// CommentSkeleton stands in for a comment row: avatar, name and two
// comment lines.
func CommentSkeleton(p theme.Palette) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
		skeletonCircle(38, p.SurfaceHover)
		ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
			skeletonBlock(96, 10, theme.RadiusXS, p.SurfaceHover)
			skeletonBlock(s.Percent(100), 10, theme.RadiusXS, p.Hairline)
			skeletonBlock(s.Percent(72), 10, theme.RadiusXS, p.Hairline)
		})
	})
}

// Scroll views measure children with unbounded height. Give their content
// at least one viewport so a short list can center its empty state.
func ViewportMinHeight(viewport ui.Element) s.Attr {
	size := viewport.Size()
	return s.MinHeight(func() float32 { return size.Get().Height })
}

// EmptyState fills the space left by a panel's toolbar and composer.
// Unlike a page-level StateCard it needs no second surface inside a drawer.
func EmptyState(p theme.Palette, icon *ui.SVG, label string) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(12),
		s.TextColor(p.TextMuted), theme.FadeMotion()).Children(func() {
		ui.Icon(icon).Style(s.Size(34), s.Opacity(.8))
		ui.Text(label).Style(theme.Body, s.TextAlign(s.Center), s.MaxWidth(s.Percent(100)))
	})
}

// StateCard is a centered empty, auth-gate or error-retry card with a soft
// icon badge, title, muted subtitle and an optional primary action.
func StateCard(p theme.Palette, icon *ui.SVG, title, subtitle, actionLabel string, onAction func(), actionIcon ...*ui.SVG) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill), s.MaxWidth(400), s.AlignSelf(s.Center),
		s.Align(s.Center), s.Justify(s.Center),
		s.Padding(32, 28), s.Gap(10),
		s.Background(p.Surface), s.Radius(theme.RadiusLG),
		s.BorderWidth(1), s.BorderColor(p.Hairline),
		theme.CardShadow,
	).Children(func() {
		if icon != nil {
			ui.Box().Style(s.Size(52), s.Radius(theme.RadiusMD), s.Background(p.AccentSoft), s.Align(s.Center), s.Justify(s.Center), s.Margin(0, 0, 4)).Children(func() {
				ui.Icon(icon).Style(s.Size(24), s.TextColor(p.AccentText))
			})
		}
		ui.Text(title).Style(theme.SectionTitle, s.TextColor(p.Text), s.TextAlign(s.Center))
		if subtitle != "" {
			ui.Text(subtitle).Style(theme.Body, s.TextColor(p.TextMuted), s.TextAlign(s.Center), s.LineHeight(1.55), s.MaxWidth(320))
		}
		if actionLabel != "" && onAction != nil {
			if len(actionIcon) == 0 && (actionLabel == "重试" || actionLabel == "刷新" || actionLabel == "重新连接直播") {
				actionIcon = []*ui.SVG{RefreshCw}
			}
			if len(actionIcon) > 0 && actionIcon[0] != nil {
				ActionButton(ui.PrimaryButton(""), actionIcon[0], actionLabel).OnClick(onAction).Style(s.Margin(8, 0, 0))
			} else {
				ui.PrimaryButton(actionLabel).OnClick(onAction).Style(s.Margin(8, 0, 0))
			}
		}
	})
}
