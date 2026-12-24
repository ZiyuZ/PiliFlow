package bili

type VideoItem struct {
	BVID                    string
	AID, CID                int64
	Title, Author           string
	AuthorMID               int64
	AuthorFace, CoverURL    string
	DurationSec             int
	Views, Danmaku, PubDate int64
	Desc, Reason            string
}

type DynamicPost struct {
	ID, Type, Author                   string
	AuthorMID                          int64
	AuthorFace, TimeLabel, Text        string
	Video                              *VideoItem
	Images                             []string
	QuoteTitle, QuoteText, QuoteSource string
	Shares, Comments, Likes            int64
}

type FavFolder struct {
	ID         int64
	Title      string
	MediaCount int `json:"media_count"`
}

type VideoDetail struct {
	VideoItem
	Pages                           []VideoPage
	Tags                            []string
	Likes, Coins, Favorites, Shares int64
}

type VideoPage struct {
	CID         int64
	Page        int
	Part        string
	DurationSec int `json:"duration"`
}

type QualityOption struct {
	QN    int
	Label string
}

type PlayStream struct {
	VideoURL, AudioURL string
	Quality            int
	QualityLabel       string
	Qualities          []QualityOption
	Width, Height      int
	VideoCodec         string
	Headers            map[string]string
}

type Comment struct {
	RPID               int64
	Author, AuthorFace string
	TimeUnix           int64
	Content            string
	Likes              int64
	Replies            []Comment
}

type DanmakuItem struct {
	ID             int64
	TimeSec        float64
	Mode, FontSize int
	Color          uint32
	Text           string
}
