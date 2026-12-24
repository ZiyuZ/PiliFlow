package bili

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const liveAPI = "https://api.live.bilibili.com"

// LiveArea is a top-level live streaming area.
type LiveArea struct {
	ID   int
	Name string
}

// LiveAreas lists the popular live parent areas in display order.
var LiveAreas = []LiveArea{
	{0, "热门"},
	{2, "网游"},
	{3, "手游"},
	{6, "单机"},
	{1, "娱乐"},
	{9, "虚拟主播"},
	{11, "知识"},
}

// LiveHeaders returns the minimal headers required by live.bilibili.com APIs.
func LiveHeaders() map[string]string {
	return map[string]string{
		"User-Agent": userAgent,
		"Referer":    "https://live.bilibili.com/",
		"Origin":     "https://live.bilibili.com",
	}
}

// LiveHeaders delegates to the package-level header set for compatibility.
func (c *Client) LiveHeaders() map[string]string { return LiveHeaders() }

func (c *Client) liveGet(ctx context.Context, path string, q url.Values, out any) error {
	_, err := c.callWithOptions(ctx, liveAPI+path, q, nil, out, requestOptions{cookies: true, headers: LiveHeaders()})
	return err
}

type liveRoomListEntry struct {
	RoomID         int64  `json:"roomid"`
	RoomIDAlt      int64  `json:"room_id"`
	ShortID        int64  `json:"short_id"`
	UID            int64  `json:"uid"`
	Uname          string `json:"uname"`
	Title          string `json:"title"`
	Face           string `json:"face"`
	Cover          string `json:"cover"`
	RoomCover      string `json:"room_cover"`
	Pic            string `json:"pic"`
	UserCover      string `json:"user_cover"`
	Keyframe       string `json:"keyframe"`
	AreaName       string `json:"area_name"`
	AreaNameV2     string `json:"area_name_v2"`
	ParentAreaName string `json:"parent_area_name"`
	Online         int64  `json:"online"`
	LiveStatus     int    `json:"live_status"`
	TextSmall      string `json:"text_small"`
}

func (e liveRoomListEntry) room() LiveRoom {
	roomID := e.RoomID
	if roomID == 0 {
		roomID = e.RoomIDAlt
	}
	return LiveRoom{
		RoomID:         roomID,
		ShortID:        e.ShortID,
		UID:            e.UID,
		Title:          e.Title,
		Uname:          e.Uname,
		Face:           mediaURL(e.Face),
		Cover:          mediaURL(first(e.Cover, e.RoomCover, e.Pic, e.UserCover, e.Keyframe)),
		AreaName:       first(e.AreaNameV2, e.AreaName),
		ParentAreaName: e.ParentAreaName,
		Online:         e.Online,
		LiveStatus:     e.LiveStatus,
	}
}

// FetchLiveFollowed lists followed anchors that are currently live.
func (c *Client) FetchLiveFollowed(ctx context.Context, page int) ([]LiveRoom, bool, error) {
	if page < 1 {
		page = 1
	}
	const pageSize = 20
	q := url.Values{
		"page":         {strconv.Itoa(page)},
		"page_size":    {strconv.Itoa(pageSize)},
		"ignoreRecord": {"1"},
		"hit_ab":       {"true"},
	}
	var d struct {
		List    []liveRoomListEntry `json:"list"`
		Total   int                 `json:"total"`
		HasMore int                 `json:"has_more"`
	}
	if err := c.liveGet(ctx, "/xlive/web-ucenter/user/following", q, &d); err != nil {
		return nil, false, err
	}
	rooms := make([]LiveRoom, 0, len(d.List))
	for _, entry := range d.List {
		if entry.LiveStatus == 1 {
			rooms = append(rooms, entry.room())
		}
	}
	hasMore := false
	if d.Total > 0 {
		hasMore = page*pageSize < d.Total
	} else if d.HasMore != 0 {
		hasMore = true
	} else {
		hasMore = len(d.List) >= pageSize
	}
	return rooms, hasMore, nil
}

// FetchLivePopular lists popular live rooms, optionally restricted to a parent area.
func (c *Client) FetchLivePopular(ctx context.Context, parentAreaID, page int) ([]LiveRoom, bool, error) {
	if page < 1 {
		page = 1
	}
	const pageSize = 24
	q := url.Values{
		"platform":       {"web"},
		"sort":           {"online"},
		"page":           {strconv.Itoa(page)},
		"page_size":      {strconv.Itoa(pageSize)},
		"parent_area_id": {strconv.Itoa(parentAreaID)},
	}
	var d struct {
		List    []liveRoomListEntry `json:"list"`
		HasMore int                 `json:"has_more"`
	}
	if err := c.liveGet(ctx, "/xlive/web-interface/v1/second/getListByArea", q, &d); err != nil {
		return nil, false, err
	}
	rooms := make([]LiveRoom, 0, len(d.List))
	for _, entry := range d.List {
		rooms = append(rooms, entry.room())
	}
	return rooms, d.HasMore != 0, nil
}

// FetchLiveRoomInfo resolves a room (including short IDs) and its anchor profile.
func (c *Client) FetchLiveRoomInfo(ctx context.Context, roomID int64) (LiveRoom, error) {
	var d struct {
		RoomID         int64  `json:"room_id"`
		ShortID        int64  `json:"short_id"`
		UID            int64  `json:"uid"`
		Title          string `json:"title"`
		UserCover      string `json:"user_cover"`
		Keyframe       string `json:"keyframe"`
		Cover          string `json:"cover"`
		AreaName       string `json:"area_name"`
		ParentAreaName string `json:"parent_area_name"`
		Online         int64  `json:"online"`
		LiveStatus     int    `json:"live_status"`
	}
	if err := c.liveGet(ctx, "/room/v1/Room/get_info", url.Values{"room_id": {num(roomID)}}, &d); err != nil {
		return LiveRoom{}, err
	}
	if d.RoomID == 0 && d.ShortID == 0 && d.UID == 0 {
		return LiveRoom{}, errors.New("bili: live room not found")
	}
	room := LiveRoom{
		RoomID:         d.RoomID,
		ShortID:        d.ShortID,
		UID:            d.UID,
		Title:          d.Title,
		Cover:          mediaURL(first(d.UserCover, d.Keyframe, d.Cover)),
		AreaName:       d.AreaName,
		ParentAreaName: d.ParentAreaName,
		Online:         d.Online,
		LiveStatus:     d.LiveStatus,
	}
	if room.RoomID == 0 {
		room.RoomID = roomID
	}
	if room.UID > 0 {
		var master struct {
			Info struct {
				UID   int64  `json:"uid"`
				Uname string `json:"uname"`
				Face  string `json:"face"`
			} `json:"info"`
		}
		if err := c.liveGet(ctx, "/live_user/v1/Master/info", url.Values{"uid": {num(room.UID)}}, &master); err == nil {
			room.Uname = master.Info.Uname
			room.Face = mediaURL(master.Info.Face)
		}
	}
	return room, nil
}

type livePlayCodec struct {
	CodecName string `json:"codec_name"`
	CurrentQN int    `json:"current_qn"`
	AcceptQN  []int  `json:"accept_qn"`
	BaseURL   string `json:"base_url"`
	URLInfo   []struct {
		Host  string `json:"host"`
		Extra string `json:"extra"`
	} `json:"url_info"`
}

type livePlayFormat struct {
	FormatName string          `json:"format_name"`
	Codec      []livePlayCodec `json:"codec"`
}

type livePlayProtocol struct {
	ProtocolName string           `json:"protocol_name"`
	Format       []livePlayFormat `json:"format"`
}

type livePlayData struct {
	LiveStatus  int `json:"live_status"`
	PlayurlInfo *struct {
		Playurl struct {
			GQNDesc []struct {
				QN   int    `json:"qn"`
				Desc string `json:"desc"`
			} `json:"g_qn_desc"`
			Stream []livePlayProtocol `json:"stream"`
		} `json:"playurl"`
	} `json:"playurl_info"`
}

func liveProtocolRank(name string) int {
	switch name {
	case "http_stream":
		return 0
	case "http_hls":
		return 1
	default:
		return 2
	}
}

func liveFormatRank(name string) int {
	switch name {
	case "flv":
		return 0
	case "fmp4":
		return 1
	case "ts":
		return 2
	default:
		return 3
	}
}

func liveCodecRank(name string) int {
	switch name {
	case "avc":
		return 0
	case "hevc":
		return 1
	default:
		return 2
	}
}

func liveFullURL(host, baseURL, extra string) string {
	if baseURL == "" {
		return ""
	}
	if strings.Contains(baseURL, "://") {
		return strings.TrimSpace(baseURL + extra)
	}
	if host == "" {
		return ""
	}
	return strings.TrimSpace(host + baseURL + extra)
}

// FetchLivePlayStream returns playable FLV/HLS URLs for a live room.
func (c *Client) FetchLivePlayStream(ctx context.Context, roomID int64, preferQN int) (LiveStream, error) {
	if preferQN <= 0 {
		preferQN = 10000
	}
	q := url.Values{
		"room_id":  {num(roomID)},
		"protocol": {"0,1"},
		"format":   {"0,1,2"},
		"codec":    {"0,1"},
		"qn":       {strconv.Itoa(preferQN)},
		"platform": {"web"},
		"ptype":    {"8"},
		"dolby":    {"5"},
		"panorama": {"1"},
	}
	var d livePlayData
	if err := c.liveGet(ctx, "/xlive/web-room/v2/index/getRoomPlayInfo", q, &d); err != nil {
		return LiveStream{}, err
	}
	if d.LiveStatus != 1 {
		return LiveStream{}, errors.New("主播当前未开播")
	}
	if d.PlayurlInfo == nil {
		return LiveStream{}, errors.New("bili: no live stream available")
	}
	p := d.PlayurlInfo.Playurl

	labels := make(map[int]string, len(p.GQNDesc))
	for _, desc := range p.GQNDesc {
		if desc.Desc != "" {
			labels[desc.QN] = desc.Desc
		}
	}
	available := make(map[int]bool)
	for _, proto := range p.Stream {
		for _, format := range proto.Format {
			for _, codec := range format.Codec {
				if codec.CurrentQN > 0 {
					available[codec.CurrentQN] = true
				}
				for _, qn := range codec.AcceptQN {
					if qn > 0 {
						available[qn] = true
					}
				}
			}
		}
	}

	streams := append([]livePlayProtocol(nil), p.Stream...)
	sort.SliceStable(streams, func(i, j int) bool {
		return liveProtocolRank(streams[i].ProtocolName) < liveProtocolRank(streams[j].ProtocolName)
	})

	var (
		urls     []string
		chosenQN int
		found    bool
		seenURL  = make(map[string]struct{})
	)
	for _, proto := range streams {
		formats := append([]livePlayFormat(nil), proto.Format...)
		sort.SliceStable(formats, func(i, j int) bool {
			return liveFormatRank(formats[i].FormatName) < liveFormatRank(formats[j].FormatName)
		})
		for _, format := range formats {
			codecs := append([]livePlayCodec(nil), format.Codec...)
			sort.SliceStable(codecs, func(i, j int) bool {
				return liveCodecRank(codecs[i].CodecName) < liveCodecRank(codecs[j].CodecName)
			})
			for _, codec := range codecs {
				var candidate []string
				for _, info := range codec.URLInfo {
					full := liveFullURL(info.Host, codec.BaseURL, info.Extra)
					if full == "" {
						continue
					}
					if _, ok := seenURL[full]; ok {
						continue
					}
					seenURL[full] = struct{}{}
					candidate = append(candidate, full)
				}
				if len(candidate) == 0 {
					continue
				}
				urls = candidate
				chosenQN = codec.CurrentQN
				found = true
				break
			}
			if found {
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return LiveStream{}, errors.New("bili: no playable live stream")
	}
	if chosenQN <= 0 {
		chosenQN = preferQN
	}
	available[chosenQN] = true

	label := func(qn int) string {
		return first(labels[qn], fmt.Sprintf("QN %d", qn))
	}
	qualities := make([]QualityOption, 0, len(available))
	for qn := range available {
		qualities = append(qualities, QualityOption{QN: qn, Label: label(qn)})
	}
	sort.Slice(qualities, func(i, j int) bool { return qualities[i].QN > qualities[j].QN })

	return LiveStream{
		URLs:      urls,
		QN:        chosenQN,
		QNLabel:   label(chosenQN),
		Qualities: qualities,
		Headers:   LiveHeaders(),
	}, nil
}

// FetchLiveDanmakuInfo fetches the WBI-signed danmaku token and WebSocket hosts.
func (c *Client) FetchLiveDanmakuInfo(ctx context.Context, roomID int64) (LiveDanmakuInfo, error) {
	params, err := c.SignWBI(ctx, url.Values{"id": {num(roomID)}, "type": {"0"}})
	if err != nil {
		return LiveDanmakuInfo{}, err
	}
	var d struct {
		Token    string `json:"token"`
		HostList []struct {
			Host    string `json:"host"`
			WSSPort int    `json:"wss_port"`
			Port    int    `json:"port"`
		} `json:"host_list"`
	}
	if _, err := c.callWithOptions(ctx, liveAPI+"/xlive/web-room/v1/index/getDanmuInfo", params, nil, &d, requestOptions{cookies: true, headers: LiveHeaders()}); err != nil {
		return LiveDanmakuInfo{}, err
	}
	info := LiveDanmakuInfo{Token: d.Token}
	seen := make(map[string]bool)
	for _, host := range d.HostList {
		h := strings.TrimSpace(host.Host)
		if h == "" {
			continue
		}
		port := host.WSSPort
		if port <= 0 {
			port = 443
		}
		raw := "wss://" + h + ":" + strconv.Itoa(port) + "/sub"
		if seen[raw] {
			continue
		}
		seen[raw] = true
		info.Hosts = append(info.Hosts, raw)
	}
	return info, nil
}

// SendLiveDanmaku posts a danmaku message to a live room.
func (c *Client) SendLiveDanmaku(ctx context.Context, roomID int64, msg string, color uint32) error {
	if strings.TrimSpace(msg) == "" {
		return errors.New("bili: empty danmaku")
	}
	if utf8.RuneCountInString(msg) > 40 {
		return errors.New("bili: live danmaku too long (max 40 characters)")
	}
	csrf, err := c.requireCSRF()
	if err != nil {
		return err
	}
	if color == 0 {
		color = 0xFFFFFF
	}
	form := url.Values{
		"bubble":     {"0"},
		"msg":        {msg},
		"color":      {num(int64(color))},
		"mode":       {"1"},
		"fontsize":   {"25"},
		"rnd":        {num(time.Now().UnixMicro())},
		"roomid":     {num(roomID)},
		"csrf":       {csrf},
		"csrf_token": {csrf},
	}
	_, err = c.callWithOptions(ctx, liveAPI+"/msg/send", nil, form, nil, requestOptions{cookies: true, headers: LiveHeaders()})
	return err
}
