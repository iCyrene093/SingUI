package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/sagernet/sing-box/log"
)

type channels struct {
	Discord, Wechat, Mail                                    bool
	DiscordURL, WechatURL, Host, Sender, Recipient, Password string
	Version                                                  int
}

func (c channels) public() channels {
	c.Password = ""
	c.WechatURL = ""
	c.DiscordURL = ""
	return c
}
func (p *Panel) saveChannels(c channels) error {
	old := p.channels
	if p.demo || old.Version != c.Version {
		return errors.New("请在真实面板刷新后重试")
	}
	if c.DiscordURL == "" {
		c.DiscordURL = old.DiscordURL
	}
	if c.WechatURL == "" {
		c.WechatURL = old.WechatURL
	}
	if c.Password == "" && c.Host == old.Host && c.Sender == old.Sender {
		c.Password = old.Password
	}
	discord, e := url.Parse(c.DiscordURL)
	if c.Discord && (e != nil || discord.Scheme != "https" || discord.Host != "discord.com" || discord.User != nil || !strings.HasPrefix(discord.Path, "/api/webhooks/")) {
		return errors.New("请填写 Discord 官方 Webhook 地址")
	}
	wechat, e := url.Parse(c.WechatURL)
	if c.Wechat && (e != nil || wechat.Scheme != "https" || wechat.Host != "qyapi.weixin.qq.com" || wechat.User != nil || wechat.Path != "/cgi-bin/webhook/send" || wechat.Query().Get("key") == "") {
		return errors.New("请填写企业微信机器人 Webhook")
	}
	if c.Mail {
		if !hostOK(c.Host) || c.Password == "" {
			return errors.New("请检查 SMTP 主机和应用密码")
		}
		for _, address := range []string{c.Sender, c.Recipient} {
			if a, e := mail.ParseAddress(address); e != nil || a.Address != address || strings.ContainsAny(address, "\r\n") {
				return errors.New("邮件地址无效")
			}
		}
	}
	c.Version++
	if err := p.saveValue("channels", c); err != nil {
		return err
	}
	p.channels = c
	return nil
}
func (c channels) email(text string) error {
	conn, e := tls.DialWithDialer(&net.Dialer{Timeout: 8 * time.Second}, "tcp", net.JoinHostPort(c.Host, "465"), &tls.Config{MinVersion: tls.VersionTLS12, ServerName: c.Host})
	if e != nil {
		return e
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	client, e := smtp.NewClient(conn, c.Host)
	if e != nil {
		return e
	}
	defer client.Close()
	if e = client.Auth(smtp.PlainAuth("", c.Sender, c.Password, c.Host)); e != nil {
		return e
	}
	if e = client.Mail(c.Sender); e != nil {
		return e
	}
	if e = client.Rcpt(c.Recipient); e != nil {
		return e
	}
	out, e := client.Data()
	if e != nil {
		return e
	}
	_, e = fmt.Fprintf(out, "From: %s\r\nTo: %s\r\nSubject: SingUI\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n", c.Sender, c.Recipient, base64.StdEncoding.EncodeToString([]byte(text)))
	if e != nil {
		return e
	}
	return out.Close()
}
func webhook(address string, body Object, wechat bool) bool {
	data, _ := json.Marshal(body)
	resp, e := botHTTP.Post(address, "application/json", bytes.NewReader(data))
	if e != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false
	}
	if !wechat {
		return true
	}
	var v struct{ Errcode *int }
	return json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&v) == nil && v.Errcode != nil && *v.Errcode == 0
}
func (c channels) deliver(text string) error {
	var bad []string
	if c.Discord && !webhook(c.DiscordURL, Object{"content": text, "allowed_mentions": Object{"parse": []string{}}}, false) {
		bad = append(bad, "Discord")
	}
	if c.Wechat && !webhook(c.WechatURL, Object{"msgtype": "text", "text": Object{"content": text}}, true) {
		bad = append(bad, "企业微信")
	}
	if c.Mail && c.email(text) != nil {
		bad = append(bad, "SMTP")
	}
	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "、") + " 通知失败")
	}
	return nil
}
func (p *Panel) alert(msg string) {
	c := p.channels
	if !c.Mail && !c.Discord && !c.Wechat {
		return
	}
	if p.sending == nil {
		p.sending = make(chan struct{}, 3)
	}
	ch := p.sending
	select {
	case ch <- struct{}{}:
		go func() {
			defer func() { <-ch }()
			if err := c.deliver(msg); err != nil {
				p.logs.WriteMessage(log.LevelWarn, err.Error())
			}
		}()
	default:
		p.logs.WriteMessage(log.LevelWarn, "通知队列已满")
	}
}

// The decryption key never travels with the uploaded document.
func (p *Panel) telegramBackup(w http.ResponseWriter, r *http.Request) error {
	c := p.bot.config
	if !c.Enabled || p.demo {
		return errors.New("请先配置 Telegram 管理员私聊")
	}
	if err := p.flush(); err != nil {
		return err
	}
	snap, e := snapshotDB(p.db)
	if e != nil {
		return e
	}
	endpoint := p.bot.endpoint
	p.Unlock()
	defer p.Lock()
	data, e := json.Marshal(snap)
	if e != nil {
		return e
	}
	key := make([]byte, 32)
	rand.Read(key)
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	payload := aead.Seal(nonce, nonce, data, nil)
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	form.WriteField("chat_id", c.ChatID)
	part, e := form.CreateFormFile("document", "SingUI.enc")
	if e != nil {
		return e
	}
	part.Write(payload)
	form.Close()
	req, e := http.NewRequestWithContext(r.Context(), "POST", endpoint+"/bot"+c.Token+"/sendDocument", &buf)
	if e != nil {
		return errors.New("备份请求无效")
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, e := botHTTP.Do(req)
	if e != nil {
		return errors.New("备份发送失败")
	}
	defer resp.Body.Close()
	var result struct{ OK bool }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil || !result.OK {
		return errors.New("Telegram 未接收备份")
	}
	send(w, Object{"Key": base64.RawURLEncoding.EncodeToString(key)})
	return nil
}
func decryptBackup(data []byte) ([]byte, error) {
	k, e := base64.RawURLEncoding.DecodeString(os.Getenv("SINGUI_BACKUP_KEY"))
	if e != nil || len(k) != 32 || len(data) < 28 {
		return nil, errors.New("请设置有效的 SINGUI_BACKUP_KEY")
	}
	block, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(block)
	return gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
}
