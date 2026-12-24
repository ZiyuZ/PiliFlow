package bili

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net/url"
	"path"
	"strings"
	"time"
)

const navPath = "/x/web-interface/nav"

var mixinKeyEncTab = [64]int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
	27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
	37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
	22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
}

func MixinKey(img, sub string) string {
	if len(img) != 32 || len(sub) != 32 {
		return ""
	}
	key := img + sub
	var buf [32]byte
	for i := range buf {
		buf[i] = key[mixinKeyEncTab[i]]
	}
	return string(buf[:])
}

func imageKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	key := strings.TrimSuffix(path.Base(u.Path), path.Ext(u.Path))
	if _, err = hex.DecodeString(key); err != nil {
		return ""
	}
	return key
}

func encodeQuery(q url.Values) string { return strings.ReplaceAll(q.Encode(), "+", "%20") }

func SignParams(params url.Values, mixin string, wts int64) url.Values {
	q := make(url.Values, len(params)+2)
	for k, vs := range params {
		if k == "w_rid" || k == "wts" {
			continue
		}
		for _, v := range vs {
			q.Add(k, strings.Map(func(r rune) rune {
				if strings.ContainsRune("!'()*", r) {
					return -1
				}
				return r
			}, v))
		}
	}
	q.Set("wts", num(wts))
	digest := md5.Sum([]byte(encodeQuery(q) + mixin))
	q.Set("w_rid", hex.EncodeToString(digest[:]))
	return q
}

type wbiNav struct {
	Images struct {
		Img string `json:"img_url"`
		Sub string `json:"sub_url"`
	} `json:"wbi_img"`
}

func isKeyRequest(out any) bool { _, ok := out.(*wbiNav); return ok }

func (c *Client) wbiKey(ctx context.Context) (string, error) {
	c.wbiMu.Lock()
	defer c.wbiMu.Unlock()
	if time.Now().After(c.expires) {
		var d wbiNav
		if err := c.get(ctx, navPath, nil, &d); err != nil {
			return "", err
		}
		key := MixinKey(imageKey(d.Images.Img), imageKey(d.Images.Sub))
		if key == "" {
			return "", errors.New("bili: invalid WBI keys")
		}
		c.mixin, c.expires = key, time.Now().Add(12*time.Hour)
	}
	return c.mixin, nil
}

func (c *Client) resetWBI() {
	c.wbiMu.Lock()
	c.mixin, c.expires = "", time.Time{}
	c.wbiMu.Unlock()
}

func (c *Client) SignWBI(ctx context.Context, params url.Values) (url.Values, error) {
	key, err := c.wbiKey(ctx)
	if err != nil {
		return nil, err
	}
	return SignParams(params, key, time.Now().Unix()), nil
}
