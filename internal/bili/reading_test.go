package bili

import (
	"encoding/json"
	"testing"
)

func TestDynamicReadingTargets(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"id_str":"11","type":"DYNAMIC_TYPE_ARTICLE","modules":{"module_dynamic":{"major":{"article":{"id":"81","title":"标题"}}}}}`, "/read/cv81"},
		{`{"id_str":"11","type":"DYNAMIC_TYPE_ARTICLE","modules":{"module_dynamic":{"major":{"article":{"jump_url":"//www.bilibili.com/read/cv82?foo=1"}}}}}`, "/read/cv82"},
		{`{"id_str":"11","type":"DYNAMIC_TYPE_ARTICLE","modules":{"module_dynamic":{"major":{"opus":{"jump_url":"/opus/715","title":"专栏"}}}}}`, "/opus/715"},
		{`{"id_str":"12","type":"DYNAMIC_TYPE_FORWARD","orig":{"id_str":"11","type":"DYNAMIC_TYPE_ARTICLE","basic":{"comment_type":12,"comment_id_str":"741"}}}`, "/read/cv741"},
		{`{"id_str":"11","type":"DYNAMIC_TYPE_DRAW","modules":{"module_dynamic":{"major":{"opus":{"jump_url":"/opus/110","title":"图文"}}}}}`, "/opus/110"},
		{`{"id_str":"11","type":"DYNAMIC_TYPE_ARTICLE"}`, "/opus/11"},
	} {
		var row dynamicRow
		if err := json.Unmarshal([]byte(tc.raw), &row); err != nil {
			t.Fatal(err)
		}
		if got := row.post().Reading.ReadingURL(); got != site+tc.want {
			t.Errorf("%s got %q", tc.raw, got)
		}
	}
	for _, raw := range []string{"https://example.test/read/cv1", "file:///opus/7", "//www.bilibili.com/opus/1/extra", "cv-1", "//www.bilibili.com/opus/0", "//www.bilibili.com/video/av1"} {
		if got := readingLink(raw); got != (LinkTarget{}) {
			t.Errorf("unexpected reading link for %q: %v", raw, got)
		}
	}
	if dst, ok := ParseLink("CV234"); !ok || dst.ArticleID != 234 {
		t.Fatal(dst)
	}
}
