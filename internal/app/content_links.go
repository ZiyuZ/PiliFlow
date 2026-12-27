package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"net/url"
	"regexp"
	"strings"
)

var contentLink = regexp.MustCompile(`(?i)(?:(?:https?://|(?:www\.|m\.|live\.|space\.)?bilibili\.com/|b23\.tv/|bili2233\.cn/)[^\s<>"\x{4e00}-\x{9fff}，。；、！？【】（）《》]+|\b(?:BV1[0-9a-z]{9}|av\d+|cv\d+|ep\d+|ss\d+)\b)`)

func linkedText(text string, p theme.Palette, open func(string)) ui.Element {
	matches := contentLink.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return ui.Text(text)
	}
	return ui.RichText(func() {
		prev := 0
		for _, m := range matches {
			link := strings.TrimRight(text[m[0]:m[1]], ".,;:!?)］]」』’”")
			if prev < m[0] {
				ui.Text(text[prev:m[0]])
			}
			ui.Text(link).OnClick(func() { open(link) }).Style(s.TextColor(p.AccentText), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.AccentSoft)))
			prev = m[0] + len(link)
		}
		if prev < len(text) {
			ui.Text(text[prev:])
		}
	})
}

func (a *App) openContentLink(raw string) {
	if !strings.Contains(raw, "://") && strings.Contains(raw, "/") {
		raw = "https://" + raw
	}
	if t, ok := bili.ParseLink(raw); ok {
		a.openTarget(t)
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return
	}
	if strings.EqualFold(u.Hostname(), "b23.tv") || strings.EqualFold(u.Hostname(), "bili2233.cn") {
		a.resolveInput(raw, true)
		return
	}
	if err := mygo.Shell.OpenExternal(u.String()); err != nil {
		a.toast("无法打开链接")
	}
}
