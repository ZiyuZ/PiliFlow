package ui

import (
	"fmt"
	"math"
	"net/url"
	"path"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

func normalizeImageURL(raw string, maxSide int) string {
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	} else if suffix, ok := strings.CutPrefix(raw, "http://"); ok {
		raw = "https://" + suffix
	}
	if maxSide <= 0 || strings.ContainsAny(raw, "@?#") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".hdslb.com") {
		return raw
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		if maxSide <= 160 {
			return raw + "@128w_128h_1c.webp"
		}
		return raw + fmt.Sprintf("@%dw.webp", min(maxSide, 800))
	}
	return raw
}

func RemoteImageContain(raw string, maxSide int) ui.Element {
	// ui.Contain is zero, which netimage.Image treats as its default (Cover).
	// Keep the async loader and cache, but apply the fit on the image itself.
	src := netimage.Load(normalizeImageURL(raw, maxSide), netimage.Options{MaxSide: maxSide})
	return ui.Image(src.Get).Fit(ui.Contain).Style(s.Size(s.Fill), s.MinWidth(0), s.MinHeight(0))
}

func RemoteImage(raw string, maxSide int) ui.Element {
	return netimage.Image(normalizeImageURL(raw, maxSide), netimage.Options{MaxSide: maxSide, Fit: ui.Cover}).Style(s.Size(s.Fill))
}

func Cover(c Card) {
	if c.Poster {
		cover(c, s.AspectRatio(3.0/4), theme.RadiusMD, 480, 8)
		return
	}
	cover(c, s.AspectRatio(16.0/9), theme.RadiusMD, 640, 8)
}

func CoverFlush(c Card) {
	cover(c, s.AspectRatio(16.0/9), 0, 640, 8)
}

const compactBadgeInset = 6

func CompactCover(c Card, radius float32) {
	cover(c, s.AspectRatio(16.0/9), radius, 320, compactBadgeInset)
}

func LiveCover(url string, radius float32, preview func(*ui.Signal[float32]), badges func()) {
	cover(Card{CoverURL: url, Preview: preview}, s.AspectRatio(16.0/9), radius, 640, 8, badges)
}

func cover(c Card, height s.Attr, radius float32, width, badgeInset int, overlay ...func()) {
	p := theme.OnDark
	box := ui.Box().Style(s.Width(s.Fill), height, s.Radius(radius), s.Overflow(s.Clip), s.Background(s.Palette.SurfaceHover))
	box.Children(func() {
		var image ui.Element
		if c.CoverURL != "" {
			image = RemoteImage(c.CoverURL, width).Label("视频封面")
		} else {
			box.Style(ui.GradientFill(ui.LinearGradient{From: s.Hex("#14375E"), To: s.Hex("#72C9CD"), Angle: 155}))
			art := c.Art
			if art == nil {
				art = drawPlaceholder
			}
			image = ui.Box().Style(s.Position(s.Absolute), s.Insets(0)).Draw(art)
		}
		if !theme.ReduceMotion.Peek() {
			image.Style(s.GroupHover(s.Scale(1.025)), ui.Animate(ui.Untrack(theme.TransitionCard)))
		}
		if c.OpenFeedback != nil {
			defer ui.DynamicOn(c.OpenFeedback, coverFeedback)
		}
		if c.Caption != "" && c.CoverURL == "" {
			ui.Text(c.Caption).Style(s.Position(s.Absolute), s.Left(16), s.Top(s.Percent(24)), s.TextColor(p.Text), s.FontSize(22), s.FontWeight(700), s.LetterSpacing(1))
		}
		if c.Progress != nil {
			ui.DynamicOn(c.Progress, func(progress float32) {
				if progress <= 0 {
					return
				}
				if progress >= 1 {
					ui.Box().IgnoreInput(true).Label("已看完").Style(s.Position(s.Absolute), s.Insets(0), s.Background(s.RGBA(0, 0, 0, .2)))
				}
				barHeight := float32(4)
				if width == 320 {
					barHeight = 3
				}
				ui.Box().IgnoreInput(true).Label("观看进度").Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(barHeight), s.Background(p.BadgeBg)).Children(func() {
					ui.Box().Style(s.Height(s.Fill), s.Width(s.Percent(100*min(1, progress))), s.Background(s.Palette.Accent))
				})
			})
		}
		if c.Preview != nil {
			over := ui.NewSignal(false)
			pointer := ui.NewSignal(float32(-1))
			box.OnHover(over.Set).OnPointerMove(func(x, _ float32) {
				if w := box.Bounds().W; w > 0 {
					pointer.Set(max(0, min(1, x/w)))
				}
			})
			ui.Show(over.Get, func() { c.Preview(pointer) })
		}
		if len(overlay) > 0 {
			overlay[0]()
			return
		}
		if c.ChargingExclusive {
			ui.Row().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(badgeInset), s.Right(badgeInset),
				s.Padding(3, 6), s.Gap(2), s.Align(s.Center), s.Radius(theme.RadiusXS), s.Background(p.BadgeBg), s.TextColor(p.Text)).Children(func() {
				ui.Icon(Zap).Style(s.Size(12), s.TextColor(s.Hex("#FFD36A")))
				ui.Text("充电专属").Style(theme.Micro, s.FontWeight(600))
			})
		}
		if c.PosterScores != nil {
			ui.DynamicOn(c.PosterScores, func(scores string) {
				if scores != "" {
					ui.Text(scores).IgnoreInput(true).Style(theme.Micro, theme.Tabular, s.FontWeight(600), s.LineHeight(1.4),
						s.Position(s.Absolute), s.Top(badgeInset), s.Left(badgeInset), s.Padding(3, 6),
						s.Radius(theme.RadiusXS), s.Background(p.BadgeBg), s.TextColor(p.Text))
				}
			})
		}
		if c.Duration == "" {
			return
		}
		ui.Text(c.Duration).Style(theme.Micro, theme.Tabular,
			s.Position(s.Absolute), s.Bottom(badgeInset), s.Right(badgeInset),
			s.Padding(3, 6),
			s.Radius(theme.RadiusXS),
			s.Background(p.BadgeBg),
			s.TextColor(p.Text))
		ui.Box().Style(center,
			s.Position(s.Absolute), s.Left(12), s.Bottom(10), s.Size(30),
			s.Background(p.BadgeBg),
			s.Radius(theme.RadiusPill),
			s.Opacity(0), s.GroupHover(s.Opacity(1)),
			ui.Animate(ui.Untrack(theme.TransitionOverlay))).Children(func() {
			ui.Icon(Play).Style(s.Size(15),
				s.TextColor(p.Text))
		})
	})
}

func coverFeedback(label string) {
	if label == "" {
		return
	}
	layer := ui.Box().IgnoreInput(true).Label(label)
	size := layer.Size()
	layer.Style(s.Position(s.Absolute), s.Insets(0), s.ZIndex(2),
		s.Align(s.Center), s.Justify(s.Center), s.Background(s.RGBA(9, 13, 21, .63)),
		s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
		ui.Animate(ui.Untrack(theme.TransitionCoverFeedback))).Children(func() {
		ui.DynamicOn(func() bool { return size.Get().Width < 172 }, func(compact bool) {
			icon, font, gap := 30, 15, 8
			if compact {
				icon, font, gap = 19, 12, 3
			}
			ui.Column().Style(s.Align(s.Center), s.Gap(gap), s.TextColor(theme.OnDark.Text),
				s.Enter(s.Scale(.92), s.Y(3)), ui.Animate(ui.Untrack(theme.TransitionTabCue))).Children(func() {
				ui.Box().Style(center, s.Size(icon), s.Radius(theme.RadiusPill), s.Background(theme.OnDark.Text)).Children(func() {
					ui.Icon(Check).Style(s.Size(icon-6), s.TextColor(s.Hex("#172030")))
				})
				ui.Text(label).Style(s.FontSize(font), s.FontWeight(600), s.MaxLines(1), s.TextAlign(s.Center))
			})
		})
	})
}

func drawPlaceholder(b *ui.Painter, r ui.Rect) {
	u := r.W / 320
	x := func(v float32) float32 { return r.X + v*u }
	y := func(v float32) float32 { return r.Y + v*u }
	b.Fill(ui.Rect{X: x(196), Y: y(28), W: 80 * u, H: 80 * u}, s.Hex("#FFF0AE"), 40*u)
	for layer := 0; layer < 4; layer++ {
		var path ui.Path
		path.MoveTo(x(-5), y(184))
		for i := -1; i <= 22; i++ {
			t := float64(i)*.53 + float64(layer)*2
			path.LineTo(x(float32(i*16)), y(float32(95+layer*21)+float32(16*math.Sin(t)+8*math.Cos(t*2.3))))
		}
		path.LineTo(x(327), y(185)).Close()
		b.FillPath(&path, s.Hex("#102D49").Alpha(.26+float32(layer)*.24))
	}
}
