package ui

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type MarkdownBlock struct {
	Level, Indent       int
	Bullet, SpaceBefore bool
	Spans               []MarkdownSpan
}

type MarkdownSpan struct {
	Text, URL  string
	Bold, Code bool
}

// ParseMarkdown handles the line and inline syntax used in release notes.
// Unrecognized markup stays visible as plain text.
func ParseMarkdown(src string) []MarkdownBlock {
	var blocks []MarkdownBlock
	blank := false
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			blank = true
			continue
		}
		b := MarkdownBlock{SpaceBefore: blank && len(blocks) > 0}
		blank = false
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			b.Bullet = true
			b.Indent = min(8, len(strings.ReplaceAll(raw[:strings.Index(raw, line)], "\t", "    ")))
			line = line[2:]
		} else {
			for n := 1; n <= 3; n++ {
				if strings.HasPrefix(line, strings.Repeat("#", n)+" ") {
					b.Level = n
					line = line[n+1:]
					break
				}
			}
		}
		b.Spans = markdownSpans(line)
		blocks = append(blocks, b)
	}
	return blocks
}

var inlineMarkdown = regexp.MustCompile(`\*\*([^*]+)\*\*|\x60([^\x60]+)\x60|\[([^\]]+)\]\((https?://[^\s)]+)\)|https?://[^\s<>\x60]+`)
var githubLink = regexp.MustCompile(`^/[^/]+/[^/]+/(?:pull/([0-9]+)|compare/([^/]+))/?$`)

func markdownSpans(line string) []MarkdownSpan {
	var spans []MarkdownSpan
	plain := func(text string) {
		if text != "" {
			spans = append(spans, MarkdownSpan{Text: text})
		}
	}
	last := 0
	for _, m := range inlineMarkdown.FindAllStringSubmatchIndex(line, -1) {
		plain(line[last:m[0]])
		last = m[1]
		switch {
		case m[2] >= 0:
			spans = append(spans, MarkdownSpan{Text: line[m[2]:m[3]], Bold: true})
		case m[4] >= 0:
			spans = append(spans, MarkdownSpan{Text: line[m[4]:m[5]], Code: true})
		default:
			raw, label := line[m[0]:m[1]], ""
			if m[6] >= 0 {
				label, raw = line[m[6]:m[7]], line[m[8]:m[9]]
			} else {
				raw = strings.TrimRight(raw, ".,;:!?)]}，。；：！？）")
				last = m[0] + len(raw)
			}
			u, err := url.Parse(raw)
			if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
				plain(line[m[0]:last])
				continue
			}
			if label == "" {
				label = raw
				if strings.EqualFold(u.Host, "github.com") {
					if parts := githubLink.FindStringSubmatch(u.Path); parts != nil {
						label = parts[2]
						if parts[1] != "" {
							label = "#" + parts[1]
						}
					}
				}
			}
			spans = append(spans, MarkdownSpan{Text: label, URL: raw})
		}
	}
	plain(line[last:])
	return spans
}

func Markdown(p theme.Palette, src string, openURL func(string)) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
		for _, b := range ParseMarkdown(src) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.PaddingLeft(float32(b.Indent*6)), s.When(b.SpaceBefore, s.MarginTop(6))).Children(func() {
				if b.Bullet {
					ui.Text("•").Style(theme.Body, s.TextColor(p.TextMuted))
				}
				ui.Row().Style(s.Grow(1), s.Width(0), s.Wrap(true), s.Align(s.Center)).Children(func() {
					for _, span := range b.Spans {
						el := ui.Text(span.Text).Style(theme.Body, s.MaxWidth(s.Percent(100)), s.TextColor(p.TextSecondary))
						if b.Level > 0 {
							el.Style(s.FontSize(float32(16-b.Level)), s.FontWeight(600), s.TextColor(p.Text))
						}
						if span.Bold {
							el.Style(s.FontWeight(600), s.TextColor(p.Text))
						}
						if span.Code {
							el.Style(theme.Mono, s.Padding(1, 4), s.Radius(4), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline), s.TextColor(p.Text))
						}
						if span.URL != "" {
							el.Style(s.TextColor(p.AccentText), s.Cursor(s.CursorPointer)).OnClick(func() {
								if openURL != nil {
									openURL(span.URL)
								}
							})
						}
					}
				})
			})
		}
	})
}
