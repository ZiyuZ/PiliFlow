package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// CopyableText returns the text itself so callers can style it and track
// truncation. A custom renderer can supply a single RichText paragraph.
func CopyableText(text string, render func() ui.Element) ui.Element {
	var body ui.Element
	SelectionMenu(nil, func(m *Menu) {
		m.CopyText("复制全部", text)
	}).Children(func() {
		if render == nil {
			body = ui.Text(text)
		} else {
			body = render()
		}
	})
	return body
}

func (m *Menu) CopyText(label, text string, hint ...string) {
	ctx := ui.Current()
	m.Item(label, hint...).OnClick(func() { ctx.WriteClipboard(text) })
}

// SelectionMenu owns one paragraph. Install the context menu before
// Selectable so MyGo keeps it and handles right-click selection and focus.
// Each inline object occupies one rune in the rendered paragraph.
func SelectionMenu(inline map[int]string, build func(*Menu)) ui.Element {
	box := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0))
	selected := func(parts []ui.SelectedText) string {
		if len(parts) == 0 {
			return ""
		}
		part := parts[0]
		runes := []rune(part.Text)[part.Start:part.End]
		if len(inline) == 0 {
			return string(runes)
		}
		var out strings.Builder
		for i, r := range runes {
			if alt, ok := inline[part.Start+i]; ok {
				out.WriteString(alt)
			} else {
				out.WriteRune(r)
			}
		}
		return out.String()
	}
	ContextMenu(box, func(m *Menu) {
		if text := selected(box.SelectedTexts()); text != "" {
			m.CopyText("复制选中内容", text, ui.ShortcutText(ui.Ctrl, ui.KeyC))
		}
		build(m)
	}).Selectable()
	if inline != nil {
		box.CopyData(func(parts []ui.SelectedText) transfer.Data {
			return transfer.TextData(selected(parts))
		})
	}
	return box
}
