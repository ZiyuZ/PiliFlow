package bili

import "encoding/json"

type dynamicLiveRcmd struct {
	Content json.RawMessage `json:"content"`
}

// Live recommendations embed a second JSON document in content. Decode it
// separately so an unavailable room never breaks the rest of the feed.
func (r *dynamicLiveRcmd) info() *dynamicLiveInfo {
	if r == nil || len(r.Content) == 0 {
		return nil
	}
	raw := r.Content
	if raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return nil
		}
		raw = []byte(text)
	}
	var content struct {
		Play *dynamicLiveInfo `json:"live_play_info"`
	}
	if json.Unmarshal(raw, &content) != nil {
		return nil
	}
	return content.Play
}

// Shared rooms use id/live_state, while live_play_info uses room_id/live_status.
type dynamicLiveInfo struct {
	ID, UID, Online    flexInt64
	RoomID             flexInt64 `json:"room_id"`
	Title, Cover, Link string
	AreaName           string     `json:"area_name"`
	DescFirst          string     `json:"desc_first"`
	LiveStatus         *flexInt64 `json:"live_status"`
	LiveState          *flexInt64 `json:"live_state"`
	Badge              struct{ Text string }
	WatchedShow        struct {
		TextLarge string `json:"text_large"`
	} `json:"watched_show"`
}

func (v *dynamicLiveInfo) room(p DynamicPost) *LiveRoom {
	id := int64(v.RoomID)
	if id <= 0 {
		id = int64(v.ID)
	}
	if id <= 0 {
		id, _ = ParseLiveTarget(v.Link)
	}
	if id <= 0 {
		return nil
	}
	room := LiveRoom{
		RoomID: id, UID: int64(v.UID), Title: first(v.Title, "直播间 "+num(id)),
		Cover: mediaURL(v.Cover), AreaName: v.AreaName, Online: int64(v.Online), LiveStatus: -1,
	}
	if room.UID == 0 && v.RoomID > 0 {
		room.UID = p.AuthorMID
	}
	if room.UID > 0 && room.UID == p.AuthorMID {
		room.Uname, room.Face = p.Author, p.AuthorFace
	}
	status := v.LiveStatus
	if status == nil {
		status = v.LiveState
	}
	if status != nil {
		room.LiveStatus = int(*status)
	}
	badge := v.Badge.Text
	if badge == "" {
		switch room.LiveStatus {
		case 1:
			badge = "直播中"
		case 0:
			badge = "已下播"
		case 2:
			badge = "轮播中"
		default:
			badge = "直播间"
		}
	}
	room.Badge, room.WatchedText = badge, first(v.WatchedShow.TextLarge, v.DescFirst)
	return &room
}
