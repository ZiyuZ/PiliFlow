package bili

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"
)

func TestParseCookieString(t *testing.T) {
	got, err := ParseCookieString(` Cookie: "SESSDATA=abc%2Cdef; bili_jct=tok; DedeUserID=12345; buvid3=b3; buvid4=b4; b_nut=99; other=x" `)
	if err != nil {
		t.Fatal(err)
	}
	want := AuthCookies{
		SESSDATA:   "abc%2Cdef",
		BiliJCT:    "tok",
		DedeUserID: "12345",
		Buvid3:     "b3",
		Buvid4:     "b4",
		BNut:       "99",
	}
	if got != want {
		t.Fatalf("ParseCookieString = %+v, want %+v", got, want)
	}

	if _, err := ParseCookieString("bili_jct=tok; DedeUserID=1"); err == nil {
		t.Fatal("missing SESSDATA should return an error")
	}
	if _, err := ParseCookieString("SESSDATA=; bili_jct=tok"); err == nil {
		t.Fatal("empty SESSDATA should return an error")
	}
	if _, err := ParseCookieString(""); err == nil {
		t.Fatal("empty cookie string should return an error")
	}

	plain, err := ParseCookieString("SESSDATA=only; DedeUserID=7")
	if err != nil || plain.SESSDATA != "only" || plain.DedeUserID != "7" || plain.BiliJCT != "" {
		t.Fatalf("plain cookies = %+v %v", plain, err)
	}
}

func TestParseSubtitleFileSRT(t *testing.T) {
	data := "\ufeff1\r\n00:00:02,500 --> 00:00:04,000\r\n<i>Second</i>\r\n\r\n2\r\n00:00:00,500 --> 00:00:01,000\r\nFirst\r\n\r\n3\r\n00:00:05,000 --> 00:00:06,000\r\n   \r\n"
	cues, err := ParseSubtitleFile("movie.srt", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := []SubtitleCue{{From: 0.5, To: 1, Content: "First"}, {From: 2.5, To: 4, Content: "Second"}}
	if !reflect.DeepEqual(cues, want) {
		t.Fatalf("SRT cues = %+v, want %+v", cues, want)
	}
}

func TestParseSubtitleFileVTT(t *testing.T) {
	data := "WEBVTT\n\nNOTE ignore me\n\ncue-1\n00:01.250 --> 00:03.500 align:start\n<b>Short</b> form\n\ncue-2\n00:00:04.000 --> 00:00:05.750\nLong form\n"
	cues, err := ParseSubtitleFile("captions.vtt", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := []SubtitleCue{
		{From: 1.25, To: 3.5, Content: "Short form"},
		{From: 4, To: 5.75, Content: "Long form"},
	}
	if !reflect.DeepEqual(cues, want) {
		t.Fatalf("VTT cues = %+v, want %+v", cues, want)
	}

	// Content detection works even when the extension is wrong.
	cues, err = ParseSubtitleFile("captions.txt", []byte(data))
	if err != nil || !reflect.DeepEqual(cues, want) {
		t.Fatalf("VTT content detection = %+v %v", cues, err)
	}
}

func TestParseSubtitleFileBCCJSON(t *testing.T) {
	data := `{"body":[
		{"from":3.5,"to":4.5,"content":"<b>Later</b>"},
		{"from":0,"to":1,"content":" "},
		{"from":1,"to":2,"content":"First"}
	]}`
	cues, err := ParseSubtitleFile("sub.json", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := []SubtitleCue{{From: 1, To: 2, Content: "First"}, {From: 3.5, To: 4.5, Content: "Later"}}
	if !reflect.DeepEqual(cues, want) {
		t.Fatalf("BCC cues = %+v, want %+v", cues, want)
	}
	// Content sniffing for JSON without a .json extension.
	cues, err = ParseSubtitleFile("sub.dat", []byte(data))
	if err != nil || !reflect.DeepEqual(cues, want) {
		t.Fatalf("BCC sniff = %+v %v", cues, err)
	}
}

func TestParseSubtitleFileMalformed(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{"empty", "   \n"},
		{"bad json", `{"body":[`},
		{"no timestamps", "just some text"},
		{"bad timing", "1\nnot-a-time --> also-bad\nText\n"},
		{"empty text", "1\n00:00:01,000 --> 00:00:02,000\n\n"},
	} {
		if cues, err := ParseSubtitleFile("bad.srt", []byte(tc.data)); err == nil {
			t.Errorf("%s: expected error, got cues %+v", tc.name, cues)
		}
	}
}

func TestBlockUserCSRF(t *testing.T) {
	var calls []map[string]string
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/x/relation/modify" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		calls = append(calls, map[string]string{
			"fid": r.PostForm.Get("fid"), "act": r.PostForm.Get("act"),
			"re_src": r.PostForm.Get("re_src"), "csrf": r.PostForm.Get("csrf"),
		})
		fmt.Fprint(w, `{"code":0}`)
	})
	if err := c.BlockUser(t.Context(), 42, true); err != nil {
		t.Fatal(err)
	}
	if err := c.BlockUser(t.Context(), 42, false); err != nil {
		t.Fatal(err)
	}
	want := []map[string]string{
		{"fid": "42", "act": "5", "re_src": "11", "csrf": "token"},
		{"fid": "42", "act": "6", "re_src": "11", "csrf": "token"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("BlockUser forms = %+v, want %+v", calls, want)
	}

	if err := c.BlockUser(t.Context(), -1, true); err != nil {
		t.Fatal(err)
	}

	// Missing CSRF cookie must fail before calling the API.
	empty := NewClient()
	if err := empty.BlockUser(t.Context(), 42, true); err == nil || err.Error() != "bili: missing CSRF cookie" {
		t.Fatalf("missing csrf error = %v", err)
	}
}
