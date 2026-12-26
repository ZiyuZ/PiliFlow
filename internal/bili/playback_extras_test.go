package bili

import (
	"encoding/json"
	"testing"
)

func TestDASHAudioSelection(t *testing.T) {
	var d playData
	if err := json.Unmarshal([]byte(`{"dash":{"video":[{"id":80,"baseUrl":"https://v"}],"audio":[{"baseUrl":"https://a1","bandwidth":1},{"baseUrl":"https://a2","bandwidth":2}],"dolby":{"audio":[{"base_url":"//dolby","backup_url":["//backup"]}]},"flac":{"audio":{"baseUrl":"https://lossless"}}}}`), &d); err != nil {
		t.Fatal(err)
	}
	s, err := d.stream(80, "auto")
	if err != nil || s.AudioURL != "https://a2" || len(s.AudioTracks) != 3 {
		t.Fatal(s, err)
	}
	if s.SelectAudio("dolby") != "dolby" || len(s.AudioURLs) != 2 || s.AudioURLs[1] != "https://backup" {
		t.Fatal(s)
	}
	if s.SelectAudio("flac") != "flac" || s.AudioURL != "https://lossless" {
		t.Fatal(s)
	}
	s.AudioTracks = s.AudioTracks[:1]
	if s.SelectAudio("flac") != "standard" || s.AudioURL != "https://a2" {
		t.Fatal(s)
	}
}
