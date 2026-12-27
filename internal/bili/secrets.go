package bili

import (
	"encoding/json"
	"errors"

	"github.com/egoist/mygo"
)

const (
	authService = "io.github.ziyuz.piliflow"
	authKey     = "bilibili.auth"
)

func authSecrets() mygo.SecretsModule { return mygo.Secrets.Service(authService) }

func SaveAuth(c AuthCookies) error { return SaveProfile("", c) }
func SaveProfile(uid string, c AuthCookies) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return authSecrets().Set(authKey+uid, b)
}

func LoadAuth() (AuthCookies, bool, error) { return LoadProfile("") }
func LoadProfile(uid string) (AuthCookies, bool, error) {
	b, err := authSecrets().Get(authKey + uid)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return AuthCookies{}, false, nil
	}
	if err != nil {
		return AuthCookies{}, false, err
	}
	var a AuthCookies
	if err = json.Unmarshal(b, &a); err != nil {
		return AuthCookies{}, false, err
	}
	return a, true, nil
}

func ClearAuth() error { return ClearProfile("") }
func ClearProfile(uid string) error {
	err := authSecrets().Delete(authKey + uid)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}
