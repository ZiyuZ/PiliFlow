package bili

import (
	"encoding/json"
	"errors"

	"github.com/egoist/mygo"
)

const authKey = "bilibili.auth"

func SaveAuth(c AuthCookies) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return mygo.Secrets.Set(authKey, b)
}

func LoadAuth() (AuthCookies, bool, error) {
	b, err := mygo.Secrets.Get(authKey)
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

func ClearAuth() error {
	err := mygo.Secrets.Delete(authKey)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}
