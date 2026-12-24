package bili

import (
	"encoding/json"
	"testing"
)

func TestCommentAuthorLevelDecoded(t *testing.T) {
	raw := `{
		"rpid": 100,
		"member": {"mid": "42", "uname": "Top", "level_info": {"current_level": 5}},
		"content": {"message": "top"},
		"replies": [
			{"rpid": 101, "member": {"mid": "43", "uname": "Nested", "level_info": {"current_level": 2}}, "content": {"message": "reply"}},
			{"rpid": 102, "member": {"mid": "44", "uname": "NoLevel"}, "content": {"message": "missing"}}
		]
	}`
	var r reply
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatal(err)
	}
	c := commentFromReply(r, false)
	if c.AuthorLevel != 5 {
		t.Fatalf("top-level AuthorLevel = %d, want 5", c.AuthorLevel)
	}
	if len(c.Replies) != 2 {
		t.Fatalf("nested replies = %d, want 2", len(c.Replies))
	}
	if c.Replies[0].AuthorLevel != 2 {
		t.Fatalf("nested AuthorLevel = %d, want 2", c.Replies[0].AuthorLevel)
	}
	if c.Replies[1].AuthorLevel != 0 {
		t.Fatalf("missing level_info AuthorLevel = %d, want 0", c.Replies[1].AuthorLevel)
	}
}
