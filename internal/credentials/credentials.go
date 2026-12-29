// Package credentials names the secrets shared by PiliFlow installations
// running under the same Windows account.
package credentials

import (
	"errors"

	"github.com/egoist/mygo"
)

const (
	Bilibili = "bilibili.auth"
	Bangumi  = "bangumi.auth"
)

func Vault() mygo.SecretsModule { return mygo.Secrets.Service("io.github.ziyuz.piliflow") }

func Delete(key string) error {
	err := Vault().Delete(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}
