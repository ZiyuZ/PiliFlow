package bili

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const liveAPI = "https://api.live.bilibili.com"

const liveWebIDTTL = 30 * time.Minute

var liveWebIDPattern = regexp.MustCompile(`"access_id":"(.*?)"`)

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

func (c *Client) liveSignedGet(ctx context.Context, path string, q url.Values, out any) error {
	params, err := c.SignWBI(ctx, q)
	if err != nil {
		return err
	}
	_, err = c.callWithOptions(ctx, liveAPI+path, params, nil, out, requestOptions{cookies: true, headers: LiveHeaders()})
	return err
}

func isLiveRiskError(err error) bool {
	if err == nil || errors.Is(err, ErrRateLimited) {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Code == -352 {
		return true
	}
	var httpErr *HTTPError
	return errors.As(err, &httpErr) && httpErr.Status == http.StatusPreconditionFailed
}

func extractLiveWebID(body []byte) string {
	m := liveWebIDPattern.FindSubmatch(body)
	if len(m) < 2 {
		return ""
	}
	id := strings.ReplaceAll(string(m[1]), `\/`, `/`)
	id = strings.ReplaceAll(id, `\\`, `\`)
	return strings.TrimSpace(id)
}

// fetchLiveWebID fetches and caches the live room list access_id (w_webid).
// Failures are non-fatal: callers simply omit w_webid when it is empty.
func (c *Client) fetchLiveWebID(ctx context.Context, forceRefresh bool) string {
	c.mu.RLock()
	cached, at := c.liveWebID, c.liveWebIDAt
	c.mu.RUnlock()
	if !forceRefresh && cached != "" && !at.IsZero() && time.Since(at) < liveWebIDTTL {
		return cached
	}
	if forceRefresh {
		c.mu.Lock()
		c.liveWebID, c.liveWebIDAt = "", time.Time{}
		c.mu.Unlock()
	}
	body, _, err := c.doRequest(ctx, "https://live.bilibili.com/lol", nil, nil, requestOptions{cookies: true, headers: LiveHeaders()})
	if err != nil {
		return ""
	}
	if len(body) > 2<<20 {
		body = body[:2<<20]
	}
	id := extractLiveWebID(body)
	if id == "" {
		return ""
	}
	c.mu.Lock()
	c.liveWebID, c.liveWebIDAt = id, time.Now()
	c.mu.Unlock()
	return id
}

type liveRoomListEntry struct {
	RoomID           int64  `json:"roomid"`
	RoomIDAlt        int64  `json:"room_id"`
	ShortID          int64  `json:"short_id"`
	UID              int64  `json:"uid"`
	Uname            string `json:"uname"`
	Title            string `json:"title"`
	Face             string `json:"face"`
	Cover            string `json:"cover"`
	RoomCover        string `json:"room_cover"`
	Pic              string `json:"pic"`
	UserCover        string `json:"user_cover"`
	Keyframe         string `json:"keyframe"`
	AreaName         string `json:"area_name"`
	AreaNameV2       string `json:"area_name_v2"`
	AreaV2Name       string `json:"area_v2_name"`
	ParentAreaName   string `json:"parent_area_name"`
	AreaV2ParentName string `json:"area_v2_parent_name"`
	ParentName       string `json:"parent_name"`
	Online           int64  `json:"online"`
	LiveStatus       int    `json:"live_status"`
	TextSmall        string `json:"text_small"`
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
		AreaName:       first(e.AreaNameV2, e.AreaV2Name, e.AreaName),
		ParentAreaName: first(e.ParentAreaName, e.AreaV2ParentName, e.ParentName),
		Online:         e.Online,
		LiveStatus:     e.LiveStatus,
	}
}

// FetchLiveFollowed lists followed anchors that are currently live.
func (c *Client) FetchLiveFollowed(ctx context.Context, page int) ([]LiveRoom, bool, error) {
	if page < 1 {
		page = 1
	}
	_ = c.EnsureBuvid(ctx)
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

type liveListData struct {
	List    []liveRoomListEntry `json:"list"`
	HasMore int                 `json:"has_more"`
}

func liveRooms(entries []liveRoomListEntry) []LiveRoom {
	rooms := make([]LiveRoom, 0, len(entries))
	for _, entry := range entries {
		rooms = append(rooms, entry.room())
	}
	return rooms
}

// FetchLivePopular lists popular live rooms, optionally restricted to a parent area.
func (c *Client) FetchLivePopular(ctx context.Context, parentAreaID, page int) ([]LiveRoom, bool, error) {
	if page < 1 {
		page = 1
	}
	_ = c.EnsureBuvid(ctx)
	if parentAreaID > 0 {
		return c.fetchLiveArea(ctx, parentAreaID, page)
	}
	return c.fetchLiveHot(ctx, page)
}

// fetchLiveHot implements the popular (热门) list: primary getListByArea with
// WBI signing, one WBI-refresh retry on risk control, then non-WBI fallbacks.
func (c *Client) fetchLiveHot(ctx context.Context, page int) ([]LiveRoom, bool, error) {
	const path = "/xlive/web-interface/v1/second/getListByArea"
	q := url.Values{
		"platform":  {"web"},
		"sort":      {"online"},
		"page_size": {"30"},
		"page":      {strconv.Itoa(page)},
	}
	var d liveListData
	err := c.liveSignedGet(ctx, path, q, &d)
	if err == nil {
		return liveRooms(d.List), d.HasMore != 0 || len(d.List) >= 24, nil
	}
	if !isLiveRiskError(err) {
		return nil, false, err
	}
	c.clearCooldown(path)
	c.resetWBI()
	d = liveListData{}
	err = c.liveSignedGet(ctx, path, q, &d)
	if err == nil {
		return liveRooms(d.List), d.HasMore != 0 || len(d.List) >= 24, nil
	}
	rooms, hasMore, recErr := c.fetchLiveHotRecommend(ctx, page)
	if recErr == nil {
		return rooms, hasMore, nil
	}
	rooms, hasMore, listErr := c.fetchLiveHotList(ctx, page)
	if listErr == nil {
		return rooms, hasMore, nil
	}
	return nil, false, err
}

func decodeLiveRoomFallback(raw json.RawMessage) ([]LiveRoom, bool, error) {
	const pageSize = 30
	var entries []liveRoomListEntry
	if err := json.Unmarshal(raw, &entries); err == nil {
		rooms := liveRooms(entries)
		return rooms, len(rooms) >= pageSize, nil
	}
	var d liveListData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, false, err
	}
	return liveRooms(d.List), d.HasMore != 0, nil
}

func (c *Client) fetchLiveHotRecommend(ctx context.Context, page int) ([]LiveRoom, bool, error) {
	q := url.Values{
		"page":      {strconv.Itoa(page)},
		"page_size": {"30"},
	}
	var raw json.RawMessage
	if err := c.liveGet(ctx, "/room/v1/room/get_user_recommend", q, &raw); err != nil {
		return nil, false, err
	}
	return decodeLiveRoomFallback(raw)
}

func (c *Client) fetchLiveHotList(ctx context.Context, page int) ([]LiveRoom, bool, error) {
	const path = "/xlive/web-interface/v1/second/getList"
	q := url.Values{
		"platform":       {"web"},
		"parent_area_id": {"0"},
		"area_id":        {"0"},
		"sort_type":      {""},
		"page":           {strconv.Itoa(page)},
	}
	if webID := c.fetchLiveWebID(ctx, false); webID != "" {
		q.Set("w_webid", webID)
	}
	var d liveListData
	if err := c.liveSignedGet(ctx, path, q, &d); err != nil {
		return nil, false, err
	}
	return liveRooms(d.List), d.HasMore != 0, nil
}

// fetchLiveArea implements area lists (分区): primary second/getList with WBI
// signing and w_webid, one refresh/retry on risk control, then Area/getRoomList.
func (c *Client) fetchLiveArea(ctx context.Context, parentAreaID, page int) ([]LiveRoom, bool, error) {
	const path = "/xlive/web-interface/v1/second/getList"
	buildQuery := func(webID string) url.Values {
		q := url.Values{
			"platform":       {"web"},
			"parent_area_id": {strconv.Itoa(parentAreaID)},
			"area_id":        {"0"},
			"sort_type":      {""},
			"page":           {strconv.Itoa(page)},
		}
		if webID != "" {
			q.Set("w_webid", webID)
		}
		return q
	}
	webID := c.fetchLiveWebID(ctx, false)
	var d liveListData
	err := c.liveSignedGet(ctx, path, buildQuery(webID), &d)
	if isLiveRiskError(err) {
		c.clearCooldown(path)
		c.resetWBI()
		webID = c.fetchLiveWebID(ctx, true)
		d = liveListData{}
		err = c.liveSignedGet(ctx, path, buildQuery(webID), &d)
		if err == nil {
			return liveRooms(d.List), d.HasMore != 0, nil
		}
		rooms, hasMore, fallbackErr := c.fetchLiveAreaList(ctx, parentAreaID, page)
		if fallbackErr == nil {
			return rooms, hasMore, nil
		}
		return nil, false, err
	}
	if err != nil {
		return nil, false, err
	}
	return liveRooms(d.List), d.HasMore != 0, nil
}

func (c *Client) fetchLiveAreaList(ctx context.Context, parentAreaID, page int) ([]LiveRoom, bool, error) {
	q := url.Values{
		"platform":       {"web"},
		"parent_area_id": {strconv.Itoa(parentAreaID)},
		"area_id":        {"0"},
		"sort_type":      {"online"},
		"page":           {strconv.Itoa(page)},
		"page_size":      {"30"},
	}
	var raw json.RawMessage
	if err := c.liveGet(ctx, "/room/v1/Area/getRoomList", q, &raw); err != nil {
		return nil, false, err
	}
	return decodeLiveRoomFallback(raw)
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
	if err := c.EnsureBuvid(ctx); err != nil {
		return LiveDanmakuInfo{}, err
	}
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
