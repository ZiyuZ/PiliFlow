package ui

import (
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestParseMarkdown(t *testing.T) {
	blocks := ParseMarkdown("# One\r\n## Two\n### Three\n\n- **bold** and `code`\n  * [docs](https://example.org)\nhttps://github.com/a/b/pull/12, https://github.com/a/b/compare/v1...v2")
	if len(blocks) != 6 {
		t.Fatal(blocks)
	}
	for i := range 3 {
		if blocks[i].Level != i+1 {
			t.Fatal(blocks[i])
		}
	}
	b := blocks[3]
	if !b.Bullet || !b.SpaceBefore || len(b.Spans) != 3 || !b.Spans[0].Bold || b.Spans[0].Text != "bold" || !b.Spans[2].Code || b.Spans[2].Text != "code" {
		t.Fatal(b)
	}
	sub := blocks[4]
	if !sub.Bullet || sub.Indent != 2 || sub.Spans[0].URL != "https://example.org" || sub.Spans[0].Text != "docs" {
		t.Fatal(sub)
	}
	links := blocks[5].Spans
	if len(links) != 3 || links[0].Text != "#12" || links[0].URL != "https://github.com/a/b/pull/12" || links[2].Text != "v1...v2" || links[2].URL != "https://github.com/a/b/compare/v1...v2" {
		t.Fatal(links)
	}
	for _, src := range []string{"**broken", "`unfinished", "[no close", "[unsafe](javascript:alert(1))", "[file](file:///secret)", "https://%zz"} {
		spans := ParseMarkdown(src)[0].Spans
		if len(spans) != 1 || spans[0] != (MarkdownSpan{Text: src}) {
			t.Fatal(spans)
		}
	}
}

func TestMarkdownRender(t *testing.T) {
	var opened string
	v := ui.NewTester(func() {
		Markdown(theme.Resolve(false), "## Notes\n- **fixed** `code` [docs](http://example.org)\nhttps://github.com/a/b/pull/12", func(url string) { opened = url })
	}, 360, 240)
	defer v.Close()
	for label, want := range map[string]string{"docs": "http://example.org", "#12": "https://github.com/a/b/pull/12"} {
		if err := v.Click(label); err != nil || opened != want {
			t.Fatal(label, err, opened, v.Texts())
		}
	}
}
