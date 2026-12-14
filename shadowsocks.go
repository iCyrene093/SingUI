package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	ssDefault = "2022-blake3-aes-128-gcm"
	ssAES256  = "2022-blake3-aes-256-gcm"
	ssChaCha  = "2022-blake3-chacha20-poly1305"
)

func ssKeySize(method string) int {
	switch method {
	case ssDefault:
		return 16
	case ssAES256, ssChaCha:
		return 32
	}
	return 0
}

func ssKeyValid(key string, size int) bool {
	b, err := base64.StdEncoding.DecodeString(key)
	return err == nil && len(b) == size && base64.StdEncoding.EncodeToString(b) == key
}

func ssKey(size int) string {
	b := make([]byte, size)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func (i Inbound) ssSingle() bool { return i.Type == "shadowsocks" && i.Method == ssChaCha }

// Keep a user's PSKs separate across listeners and cipher changes. Neither
// the generic account password nor a subscription token is an SS2022 key.
func (i Inbound) ssKeyID() string { return i.ID + "/" + i.Method }

func (i *Inbound) prepareSS() error {
	if i.Type != "shadowsocks" {
		i.SSKey = ""
		return nil
	}
	if i.Method == "" {
		i.Method = ssDefault
	}
	switch i.Method {
	case "aes-256-gcm", "aes-128-gcm", "chacha20-ietf-poly1305", ssChaCha:
		i.SSKey = ""
	case ssDefault, ssAES256:
		size := ssKeySize(i.Method)
		if i.SSKey == "" {
			i.SSKey = ssKey(size)
		}
		if !ssKeyValid(i.SSKey, size) {
			return fmt.Errorf("入站 %s 的 SS2022 服务端密钥应为 %d 字节的标准 Base64 编码", i.Name, size)
		}
	default:
		return errors.New("Shadowsocks 加密方式无效")
	}
	return nil
}

func prepareSSOutbound(o Object) error {
	if str(o, "type") != "shadowsocks" {
		return nil
	}
	method := str(o, "method")
	if method == "" {
		method = ssDefault
		o["method"] = method
	}
	size := ssKeySize(method)
	if size == 0 {
		return nil
	} // let the core validate other native ciphers
	parts := strings.Split(str(o, "password"), ":")
	if method == ssChaCha && len(parts) != 1 {
		return errors.New("SS2022 ChaCha20 出站只能填写一个密钥")
	}
	for _, key := range parts {
		// Match sing-box when importing existing credentials, including
		// Base64 with CR/LF, without rewriting the remote server's password.
		decoded, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(decoded) != size {
			return fmt.Errorf("出站 %s 的每段 SS2022 密钥应为 %d 字节的标准 Base64 编码", str(o, "tag"), size)
		}
	}
	return nil
}

func (c *Config) prepareSSUsers() error {
	listeners := map[string]Inbound{}
	used := map[string]map[string]bool{}
	for _, i := range c.Inbounds {
		if i.Type == "shadowsocks" && ssKeySize(i.Method) > 0 {
			listeners[i.ID] = i
			used[i.ID] = map[string]bool{}
		}
	}
	for j := range c.Users {
		u := &c.Users[j]
		var keys map[string]string
		for _, id := range u.Inbounds {
			i, ok := listeners[id]
			if !ok {
				continue
			}
			if i.ssSingle() && len(used[id]) > 0 {
				return fmt.Errorf("入站 %s 使用 SS2022 ChaCha20，只能绑定一个用户。多用户请使用 SS2022 AES", i.Name)
			}
			size := ssKeySize(i.Method)
			key := u.SSKeys[i.ssKeyID()]
			if key == "" {
				key = ssKey(size)
			}
			if !ssKeyValid(key, size) {
				return fmt.Errorf("用户 %s 在入站 %s 的 SS2022 密钥应为 %d 字节的标准 Base64 编码", u.Name, i.Name, size)
			}
			if used[id][key] || key == i.SSKey {
				return fmt.Errorf("入站 %s 的 SS2022 密钥重复，请为每个用户和服务端设置不同的密钥", i.Name)
			}
			used[id][key] = true
			if keys == nil {
				keys = map[string]string{}
			}
			keys[i.ssKeyID()] = key
		}
		// Drop obsolete keys when detaching an account or switching methods.
		u.SSKeys = keys
	}
	return nil
}
