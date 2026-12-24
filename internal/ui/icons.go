package ui

import "github.com/egoist/mygo/ui"

func glyph(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="` + path + `" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
}

var (
	User          = glyph("M16 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM4 21v-2a4 4 0 0 1 4-4h8a4 4 0 0 1 4 4v2")
	QrCode        = glyph("M3 3h6v6H3ZM15 3h6v6h-6ZM3 15h6v6H3ZM14 14h3v3h4M14 20h2M21 21h.01M21 13h.01")
	Smartphone    = glyph("M7 2h10a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2ZM12 18h.01")
	Zap           = glyph("M13 2 3 14h8l-1 8 11-12h-9Z")
	LogOut        = glyph("M10 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h5M16 7l5 5-5 5M21 12H9")
	Home          = glyph("M3 10 12 3l9 7v10a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1Z")
	Dynamic       = glyph("M4 4a16 16 0 0 1 16 16M4 11a9 9 0 0 1 9 9M6 17a1.5 1.5 0 1 0 0 3 1.5 1.5 0 0 0 0-3Z")
	WatchLater    = glyph("M3 5h18M3 11h7M3 17h5M21 16a5 5 0 1 1-10 0 5 5 0 0 1 10 0ZM16 13v3l2 1")
	Flame         = glyph("M12 2c1 5-5 7-3 11 2 0 4-2 5-5 4 3 6 5 5 9a7.5 7.5 0 0 1-14-1C4 11 8 7 12 2Z")
	Bookmark      = glyph("M5 5q0-2 2-2h10q2 0 2 2v16l-7-5-7 5Z")
	Clock         = glyph("M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 7v5l3 2")
	Settings      = glyph("M9 4l1-2h4l1 2 2 1 2 0 2 4-2 2v2l2 2-2 4h-2l-2 1-1 2h-4l-1-2-2-1H5l-2-4 2-2v-2L3 9l2-4h2ZM15.5 12a3.5 3.5 0 1 1-7 0 3.5 3.5 0 1 1 7 0")
	Monitor       = glyph("M4 4h16q2 0 2 2v9q0 2-2 2H4q-2 0-2-2V6q0-2 2-2ZM12 17v4M8 21h8")
	Sun           = glyph("M17 12a5 5 0 1 1-10 0 5 5 0 1 1 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5")
	Moon          = glyph("M21 13A9 9 0 0 1 11 3a9 9 0 1 0 10 10Z")
	Play          = glyph("M6 4q0-1 1-1l14 9-14 9q-1 0-1-1Z")
	Pause         = glyph("M7 4h3v16H7ZM15 4h3v16h-3Z")
	SkipForward   = glyph("M4 5l11 7-11 7ZM19 5v14")
	Volume2       = glyph("M11 4 6 9H3v6h3l5 5ZM15 9q3 3 0 6M18 5q7 7 0 14")
	VolumeX       = glyph("M11 4 6 9H3v6h3l5 5ZM16 10l5 5m0-5-5 5")
	PanelRight    = glyph("M5 4h14q2 0 2 2v12q0 2-2 2H5q-2 0-2-2V6q0-2 2-2ZM15 4v16")
	Maximize2     = glyph("M4 10V4h6m4 0h6v6m0 4v6h-6m-4 0H4v-6")
	Minimize2     = glyph("M10 4v6H4m10-6v6h6m0 4h-6v6m-4 0v-6H4")
	Minus         = glyph("M4 12h16")
	Square        = glyph("M5 5h14v14H5Z")
	X             = glyph("M5 5l14 14M19 5 5 19")
	Plus          = glyph("M4 12h16M12 4v16")
	FolderOpen    = glyph("M3 18V5h7l2 3h8v3M3 19l4-8h15l-4 8Z")
	Sparkles      = glyph("M10 3q1 8 8 9-7 1-8 9-1-8-8-9 7-1 8-9ZM19 2v6m-3-3h6")
	Info          = glyph("M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 11v5m0-9v.5")
	MessageSquare = glyph("M3 4h18v14H8l-5 4Z")
	ListVideo     = glyph("M3 5h18M3 11h8M3 17h6m5-7 7 5-7 5Z")
	Compass       = glyph("M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M16 8l-2 6-6 2 2-6Z")
	Search        = glyph("M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6")
)
