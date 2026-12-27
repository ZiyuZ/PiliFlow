package bili

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

type MessageKind int

const (
	Replies MessageKind = iota
	Mentions
	ReceivedLikes
	SystemNotices
)
const messageSite = "https://message.bilibili.com"

type Unread [4]int

func (n Unread) Total() int { return n[0] + n[1] + n[2] + n[3] }
func (c *Client) UnreadMessages(ctx context.Context) (Unread, error) {
	var d struct {
		Reply, At, Like int
		System          int `json:"sys_msg"`
	}
	err := c.get(ctx, "/x/msgfeed/unread", url.Values{"mobi_app": {"web"}, "build": {"0"}, "web_location": {"333.1365"}}, &d)
	return Unread{d.Reply, d.At, d.Like, d.System}, err
}

type Message struct {
	Kind                                MessageKind
	Business, SecondAuthor              string
	ID, MID, Time                       int64
	Author, Avatar, Body, Context, Date string
	Target                              LinkTarget
	CommentRoot, CommentID              int64
	Count                               int
}
type MessageCursor struct{ ID, Time int64 }
type MessagePage struct {
	Items      []Message
	Next       MessageCursor
	More       bool
	ReadCursor int64
}
type messageUser struct {
	MID              flexInt64
	Nickname, Avatar string
}
type messageRow struct {
	ID        flexInt64
	User      messageUser
	Users     []messageUser
	Counts    int
	ReplyTime int64 `json:"reply_time"`
	AtTime    int64 `json:"at_time"`
	LikeTime  int64 `json:"like_time"`
	Item      struct {
		Business, Title, URI string
		Native               string    `json:"native_uri"`
		Subject              flexInt64 `json:"subject_id"`
		BusinessID           int       `json:"business_id"`
		Source               string    `json:"source_content"`
		Root                 string    `json:"root_reply_content"`
		Target               string    `json:"target_reply_content"`
	}
}

func (r messageRow) message(kind MessageKind) Message {
	u := r.User
	if len(r.Users) > 0 {
		u = r.Users[0]
	}
	v := r.Item
	m := Message{Kind: kind, Business: strings.TrimSpace(v.Business), ID: int64(r.ID), MID: int64(u.MID), Author: u.Nickname, Avatar: u.Avatar, Time: max(r.ReplyTime, r.AtTime, r.LikeTime), Count: r.Counts}
	if kind == ReceivedLikes && len(r.Users) > 1 {
		m.SecondAuthor = r.Users[1].Nickname
		m.Count = max(m.Count, len(r.Users))
	}
	// Business describes the action, never the quoted text.
	for _, s := range []string{v.Source, v.Target, v.Root} {
		s = strings.TrimSpace(s)
		if s == "" || s == m.Body {
			continue
		}
		if m.Body == "" {
			m.Body = s
		} else {
			m.Context = s
			break
		}
	}
	if m.Body == "" {
		m.Body = strings.TrimSpace(v.Title)
	}
	if u, err := url.Parse(v.Native); err == nil && u.Scheme == "bilibili" && u.Host == "comment" {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 4 && (parts[0] == "detail" || parts[0] == "msg_fold") && parts[1] == "1" {
			m.Target.AID = pathID(parts[2])
			m.CommentRoot = pathID(parts[3])
			m.CommentID = pathID(u.Query().Get("anchor"))
			if m.CommentID == 0 && len(parts) > 4 {
				m.CommentID = pathID(parts[4])
			}
			if m.CommentID == 0 {
				m.CommentID = m.CommentRoot
			}
		}
	}
	for _, s := range []string{v.URI, v.Native} {
		if s == "" {
			continue
		}
		if id, ok := strings.CutPrefix(s, "bilibili://video/"); ok {
			s = site + "/video/av" + id
		} else if id, ok := strings.CutPrefix(s, "bilibili://article/"); ok {
			s = site + "/read/cv" + id
		} else if id, ok := strings.CutPrefix(s, "bilibili://opus/"); ok {
			s = site + "/opus/" + id
		}
		if dest, ok := ParseLink(s); ok {
			m.Target = dest
			if u, err := url.Parse(s); err == nil && m.CommentID == 0 && m.Business != "弹幕" {
				m.CommentID = pathID(strings.TrimPrefix(u.Fragment, "reply"))
				if m.CommentID == 0 {
					m.CommentID = pathID(u.Query().Get("rpid"))
				}
			}
			break
		}
	}
	if m.Target == (LinkTarget{}) && v.BusinessID == 1 {
		m.Target.AID = int64(v.Subject)
	}
	return m
}

type messageList struct {
	Cursor struct {
		ID, Time flexInt64
		End      bool `json:"is_end"`
	}
	Items []messageRow
}

func (c *Client) Messages(ctx context.Context, kind MessageKind, cursor MessageCursor) (MessagePage, error) {
	if kind == SystemNotices {
		return c.systemMessages(ctx, cursor)
	}
	if kind < Replies || kind > ReceivedLikes {
		return MessagePage{}, errors.New("未知消息类型")
	}
	path := [...]string{"reply", "at", "like"}[kind]
	q := url.Values{"mobi_app": {"web"}, "platform": {"web"}, "build": {"0"}, "web_location": {"333.40164"}}
	if cursor != (MessageCursor{}) {
		q.Set("id", num(cursor.ID))
		q.Set(path+"_time", num(cursor.Time))
	}
	var d struct {
		messageList
		Total, Latest messageList
	}
	if err := c.get(ctx, "/x/msgfeed/"+path, q, &d); err != nil {
		return MessagePage{}, err
	}
	list := d.messageList
	if kind == ReceivedLikes {
		list = d.Total
		if cursor == (MessageCursor{}) {
			list.Items = append(d.Latest.Items, list.Items...)
		}
	}
	out := MessagePage{Next: MessageCursor{int64(list.Cursor.ID), int64(list.Cursor.Time)}}
	out.More = !list.Cursor.End && out.Next != (MessageCursor{}) && out.Next != cursor
	seen := map[int64]bool{}
	for _, r := range list.Items {
		m := r.message(kind)
		if !seen[m.ID] {
			seen[m.ID] = true
			out.Items = append(out.Items, m)
		}
	}
	return out, nil
}
func (c *Client) systemMessages(ctx context.Context, cursor MessageCursor) (MessagePage, error) {
	q := url.Values{"page_size": {"20"}, "mobi_app": {"web"}, "build": {"0"}, "web_location": {"333.40164"}}
	if cursor.ID > 0 {
		q.Set("cursor", num(cursor.ID))
	}
	var rows []struct {
		ID, Cursor     flexInt64
		Title, Content string
		Date           string `json:"time_at"`
	}
	if _, err := c.call(ctx, messageSite+"/x/sys-msg/query_notify_list", q, nil, &rows); err != nil {
		return MessagePage{}, err
	}
	var out MessagePage
	for _, r := range rows {
		body := r.Content
		var content struct{ Web string }
		if json.Unmarshal([]byte(body), &content) == nil && content.Web != "" {
			body = content.Web
		}
		out.Items = append(out.Items, Message{Kind: SystemNotices, ID: int64(r.ID), Author: r.Title, Body: body, Date: r.Date})
		out.Next.ID = int64(r.Cursor)
		out.ReadCursor = max(out.ReadCursor, out.Next.ID)
	}
	out.More = len(rows) >= 20 && out.Next.ID > 0 && out.Next != cursor
	return out, nil
}
func (c *Client) MarkSystemRead(ctx context.Context, cursor int64) error {
	csrf, err := c.requireCSRF()
	if err != nil {
		return err
	}
	q := url.Values{"cursor": {num(cursor)}, "csrf": {csrf}, "has_up": {"0"}, "mobi_app": {"web"}, "build": {"0"}}
	_, err = c.call(ctx, messageSite+"/x/sys-msg/update_cursor", q, nil, nil)
	return err
}
