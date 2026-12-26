package bili

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type Article struct {
	Title, Author, Date string
	Blocks              []ArticleBlock
	Images              []string
	Partial             bool
}
type ArticleBlock struct {
	Kind, Text    string
	Image         int
	Width, Height int
}

func (a *Article) text(kind, text string) {
	if text = strings.TrimSpace(text); text != "" {
		if kind == "list" {
			text = "•　" + text
		}
		a.Blocks = append(a.Blocks, ArticleBlock{Kind: kind, Text: text})
	}
}
func (a *Article) image(pic articlePic) {
	raw := AllowedMediaURL(pic.URL)
	if raw == "" {
		a.Partial = true
		return
	}
	a.Blocks = append(a.Blocks, ArticleBlock{Kind: "image", Image: len(a.Images), Width: int(pic.Width), Height: int(pic.Height), Text: pic.Comment})
	a.Images = append(a.Images, raw)
}

type articlePic struct {
	URL, Comment  string
	Width, Height flexInt64
}
type articleText struct {
	Nodes []struct {
		Word struct{ Words string }
		Link struct {
			Show string `json:"show_text"`
			Link string
		}
		Rich struct {
			Text string
			Orig string `json:"orig_text"`
		}
		Formula struct {
			Latex string `json:"latex_content"`
		}
	}
}

func (t articleText) plain() string {
	var out strings.Builder
	for _, n := range t.Nodes {
		out.WriteString(first(n.Word.Words, n.Link.Show, n.Link.Link, n.Rich.Text, n.Rich.Orig, n.Formula.Latex))
	}
	return out.String()
}

type articleParagraph struct {
	Text, Heading *articleText
	Pic           *struct{ Pics []articlePic }
	Line          *struct{}
	Blockquote    *struct{ Children []articleParagraph }
	Code          *struct{ Content string }
	List          *struct {
		Items    []articleText
		Children []struct{ Children []articleParagraph }
	}
}

func (a *Article) paragraphs(rows []articleParagraph, kind string) {
	for _, r := range rows {
		switch {
		case r.Text != nil:
			a.text(kind, r.Text.plain())
		case r.Heading != nil:
			a.text("heading", r.Heading.plain())
		case r.Pic != nil:
			for _, pic := range r.Pic.Pics {
				a.image(pic)
			}
		case r.Line != nil:
			a.Blocks = append(a.Blocks, ArticleBlock{Kind: "line"})
		case r.Blockquote != nil:
			a.paragraphs(r.Blockquote.Children, "quote")
		case r.Code != nil:
			a.text("code", r.Code.Content)
		case r.List != nil:
			for _, i := range r.List.Items {
				a.text("list", i.plain())
			}
			for _, i := range r.List.Children {
				a.paragraphs(i.Children, "list")
			}
		default:
			a.Partial = true
		}
	}
}

type articleContent struct{ Paragraphs []articleParagraph }

func (c *Client) FetchArticle(ctx context.Context, t LinkTarget) (Article, error) {
	var a Article
	if t.ReadingURL() == "" {
		return a, errors.New("无效的专栏地址")
	}
	if t.ArticleID > 0 {
		var d struct {
			Title, Content string
			Author         owner
			Published      int64     `json:"publish_time"`
			Dynamic        flexInt64 `json:"dyn_id_str"`
			Opus           struct{ Content articleContent }
		}
		err := c.signedGuest(ctx, "/x/article/view", url.Values{"id": {num(t.ArticleID)}, "gaia_source": {"main_web"}, "web_location": {"333.976"}}, &d)
		if err != nil {
			return a, err
		}
		a.Title, a.Author = d.Title, d.Author.Name
		if d.Published > 0 {
			a.Date = time.Unix(d.Published, 0).Format("2006-01-02")
		}
		a.paragraphs(d.Opus.Content.Paragraphs, "text")
		if len(a.Blocks) == 0 && d.Content != "" {
			a.legacyContent(d.Content)
		}
		if len(a.Blocks) == 0 && d.Dynamic > 0 {
			t.OpusID = int64(d.Dynamic)
		}
	}
	if t.OpusID > 0 && len(a.Blocks) == 0 {
		var d struct {
			Item struct {
				Modules []struct {
					Type   string                       `json:"module_type"`
					Title  struct{ Text, Title string } `json:"module_title"`
					Author struct {
						Name      string
						Date      string    `json:"pub_time"`
						Published flexInt64 `json:"pub_ts"`
					} `json:"module_author"`
					Content articleContent `json:"module_content"`
				}
			}
		}
		err := c.signedGuest(ctx, "/x/polymer/web-dynamic/v1/opus/detail", url.Values{"id": {num(t.OpusID)}, "timezone_offset": {"-480"}, "features": {"articleEnhance,htmlNewStyle,onlyfansOpusCard,onlyfansAssetsV2,opusPrivateVisible"}}, &d)
		if err != nil {
			return Article{}, err
		}
		for _, m := range d.Item.Modules {
			if m.Type == "MODULE_TYPE_BLOCKED" {
				return Article{}, PlaybackRestriction("当前账号无法阅读这篇文章")
			}
			a.Title = first(a.Title, m.Title.Text, m.Title.Title)
			a.Author = first(a.Author, m.Author.Name)
			a.Date = first(a.Date, m.Author.Date)
			if a.Date == "" && m.Author.Published > 0 {
				a.Date = time.Unix(int64(m.Author.Published), 0).Format("2006-01-02")
			}
			a.paragraphs(m.Content.Paragraphs, "text")
		}
	}
	if len(a.Blocks) == 0 {
		return Article{}, PlaybackRestriction("暂时无法获取正文，可在浏览器中查看原文")
	}
	if a.Title == "" {
		a.Title = first(a.Author, "哔哩哔哩") + " 的图文"
	}
	return a, nil
}

// Decode the older editor's text and image inserts, or tokenize legacy HTML.
// Only plain text and validated image URLs reach the native view.
func (a *Article) legacyContent(raw string) {
	var text strings.Builder
	kind := "text"
	flush := func() { a.text(kind, text.String()); text.Reset() }
	var doc struct {
		Ops []struct{ Insert json.RawMessage }
	}
	if strings.HasPrefix(strings.TrimSpace(raw), "{") && json.Unmarshal([]byte(raw), &doc) == nil {
		for _, op := range doc.Ops {
			var word string
			if json.Unmarshal(op.Insert, &word) == nil {
				for {
					part, rest, more := strings.Cut(word, "\n")
					text.WriteString(part)
					if !more {
						break
					}
					flush()
					word = rest
				}
				continue
			}
			flush()
			var obj struct{ Image json.RawMessage }
			var pic articlePic
			if json.Unmarshal(op.Insert, &obj) == nil && len(obj.Image) > 0 {
				if json.Unmarshal(obj.Image, &pic.URL) != nil {
					_ = json.Unmarshal(obj.Image, &pic)
				}
				a.image(pic)
			} else {
				a.Partial = true
			}
		}
		flush()
		return
	}
	z := html.NewTokenizer(strings.NewReader(raw))
	for {
		switch z.Next() {
		case html.ErrorToken:
			flush()
			return
		case html.TextToken:
			text.Write(z.Text())
		case html.StartTagToken, html.SelfClosingTagToken:
			token := z.Token()
			switch token.Data {
			case "script", "style", "iframe":
				z.Next()
			case "p", "div", "br", "section", "figure":
				flush()
			case "h1", "h2", "h3", "h4", "h5", "h6":
				flush()
				kind = "heading"
			case "blockquote":
				flush()
				kind = "quote"
			case "li":
				flush()
				kind = "list"
			case "pre":
				flush()
				kind = "code"
			case "hr":
				flush()
				a.Blocks = append(a.Blocks, ArticleBlock{Kind: "line"})
			case "img":
				flush()
				var pic articlePic
				var src string
				for _, attr := range token.Attr {
					switch attr.Key {
					case "data-src":
						pic.URL = attr.Val
					case "src":
						src = attr.Val
					case "width", "data-width":
						pic.Width = flexInt64(pathID(attr.Val))
					case "height", "data-height":
						pic.Height = flexInt64(pathID(attr.Val))
					}
				}
				pic.URL = first(pic.URL, src)
				a.image(pic)
			}
		case html.EndTagToken:
			switch z.Token().Data {
			case "p", "div", "figure", "section":
				flush()
			case "li", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "pre":
				flush()
				kind = "text"
			}
		}
	}
}
