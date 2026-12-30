//go:build windows

package crypto

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const dpapiPrefix = "dpapi:"

type dataBlob struct {
	cbData uint32
	pbData *byte
}

var (
	crypt32              = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtectData = crypt32.NewProc("CryptProtectData")
	procCryptUnprotect   = crypt32.NewProc("CryptUnprotectData")
)

func newBlob(d []byte) *dataBlob {
	if len(d) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{
		cbData: uint32(len(d)),
		pbData: &d[0],
	}
}

func (b *dataBlob) bytes() []byte {
	if b.cbData == 0 || b.pbData == nil {
		return nil
	}
	return unsafe.Slice(b.pbData, b.cbData)
}

// Encrypt protects plaintext using Windows DPAPI (current user scope).
func Encrypt(plaintext string) (string, error) {
	in := newBlob([]byte(plaintext))
	var out dataBlob
	r1, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(in)),
		0,
		0,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return "", fmt.Errorf("DPAPI 加密失败: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.pbData)))

	copied := append([]byte(nil), out.bytes()...)
	return dpapiPrefix + base64.StdEncoding.EncodeToString(copied), nil
}

// Decrypt unprotects a dpapi:-prefixed ciphertext using Windows DPAPI.
func Decrypt(ciphertext string) (string, error) {
	if !strings.HasPrefix(ciphertext, dpapiPrefix) {
		return "", errors.New("无效的密文格式")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, dpapiPrefix))
	if err != nil {
		return "", fmt.Errorf("密文解码失败: %w", err)
	}
	in := newBlob(raw)
	var out dataBlob
	r1, _, callErr := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(in)),
		0,
		0,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return "", fmt.Errorf("DPAPI 解密失败: %w", callErr)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.pbData)))

	return string(out.bytes()), nil
}
