package bili

import (
	"net/http"
	"testing"
)

func TestArticleFormats(t *testing.T) {
	var a Article
	a.legacyContent(`<h2>标题</h2><p>一 &amp; <strong>二</strong></p><script>ignore()</script><img data-src="//i0.hdslb.com/ok.jpg"><img src="file:///no">`)
	if len(a.Blocks) != 3 || a.Blocks[0].Kind != "heading" || a.Blocks[1].Text != "一 & 二" || len(a.Images) != 1 || !a.Partial {
		t.Fatal(a)
	}
	a = Article{}
	a.legacyContent(`{"ops":[{"insert":"段"},{"insert":"落\n"},{"insert":{"image":"//i0.hdslb.com/test"}}]}`)
	if len(a.Blocks) != 2 || a.Blocks[0].Text != "段落" || len(a.Images) != 1 {
		t.Fatal(a)
	}
	c := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		if r.URL.Path == "/x/web-interface/nav" {
			return response(`{"code":0,"data":{"wbi_img":{"img_url":"https://i0.hdslb.com/12345678901234567890123456789012.png","sub_url":"https://i0.hdslb.com/12345678901234567890123456789012.png"}}}`)
		}
		if r.URL.Query().Get("id") == "2" {
			return response(`{"code":0,"data":{"item":{"modules":[{"module_type":"MODULE_TYPE_BLOCKED"}]}}}`)
		}
		return response(`{"code":0,"data":{"item":{"modules":[{"module_title":{"text":"标题"}},{"module_author":{"name":"作者"}},{"module_content":{"paragraphs":[{"text":{"nodes":[{"word":{"words":"一"}},{"rich":{"text":"二"}}]}},{"pic":{"pics":[{"url":"//i0.hdslb.com/1","width":"640","height":480}]}},{"blockquote":{"children":[{"text":{"nodes":[{"word":{"words":"引用"}}]}}]}}]}}]}}}`)
	}))
	x, err := c.FetchArticle(t.Context(), LinkTarget{OpusID: 1})
	if err != nil || x.Author != "作者" || x.Title != "标题" || len(x.Blocks) != 3 || x.Blocks[0].Text != "一二" || x.Blocks[1].Width != 640 || x.Blocks[2].Kind != "quote" {
		t.Fatal(x, err)
	}
	if _, err = c.FetchArticle(t.Context(), LinkTarget{OpusID: 2}); err == nil {
		t.Fatal("expected blocked")
	}
}
