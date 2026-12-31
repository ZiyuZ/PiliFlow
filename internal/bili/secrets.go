package bili

import (
	"encoding/json"
	"errors"

	"github.com/ZiyuZ/PiliFlow/internal/credentials"
	"github.com/egoist/mygo"
)

// Mark the credential format independently of login method. SMS and imported
// cookies remain valid web-only sessions after the one-time QR upgrade.
type savedLogin struct {
	Version int `json:"version"`
	AuthCookies
}

var ErrLoginUpgrade = errors.New("bili: sign in again to upgrade saved login")

func SaveAuth(c AuthCookies) error { return SaveProfile("", c) }
func SaveProfile(uid string, c AuthCookies) error {
	b, err := json.Marshal(savedLogin{Version: 1, AuthCookies: c})
	if err != nil {
		return err
	}
	return credentials.Vault().Set(credentials.Bilibili+uid, b)
}

func LoadAuth() (AuthCookies, bool, error) { return LoadProfile("") }
func LoadProfile(uid string) (AuthCookies, bool, error) {
	b, err := credentials.Vault().Get(credentials.Bilibili + uid)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return AuthCookies{}, false, nil
	}
	if err != nil {
		return AuthCookies{}, false, err
	}
	var a savedLogin
	if err = json.Unmarshal(b, &a); err != nil {
		return AuthCookies{}, false, err
	}
	if a.Version == 0 {
		if uid == "" {
			return AuthCookies{}, false, ErrLoginUpgrade
		}
		// Saved profiles without usable credentials enter the existing sign-in flow.
		return AuthCookies{}, false, nil
	}
	return a.AuthCookies, true, nil
}

func ClearAuth() error { return ClearProfile("") }
func ClearProfile(uid string) error {
	return credentials.Delete(credentials.Bilibili + uid)
}
