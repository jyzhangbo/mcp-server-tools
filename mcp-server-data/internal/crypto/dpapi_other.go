//go:build !windows

package crypto

import (
	"encoding/base64"
	"errors"
	"strings"
)

const dpapiPrefix = "dpapi:"

func Encrypt(plaintext string) (string, error) {
	return dpapiPrefix + base64.StdEncoding.EncodeToString([]byte(plaintext)), nil
}

func Decrypt(ciphertext string) (string, error) {
	if !strings.HasPrefix(ciphertext, dpapiPrefix) {
		return "", errors.New("无效的密文格式")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, dpapiPrefix))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
