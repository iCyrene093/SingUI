package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	sb "github.com/sagernet/sing-box/log"
)

type botSettings struct {
	Version         int
	Enabled, Manage bool
	ChatID, Token   string
	Every           int
}
type botService struct {
	config    botSettings
	endpoint  string
	cancel    context.CancelFunc
	out       chan string
	connected bool
	offset    int64
}
type update struct {
	ID      int64 `json:"update_id"`
	Message struct {
		Date int64
		Text string
		Chat struct {
			ID   int64
			Type string
		}
		From struct {
			ID  int64
			Bot bool `json:"is_bot"`
		}
	}
}

var chatPattern = regexp.MustCompile("^[1-9][0-9]{0,15}$")
var tokenPattern = regexp.MustCompile("^[0-9]{4,16}:[A-Za-z0-9_-]{25,100}$")

func (b *botService) public() Object {
	c := b.config
	return Object{"Version": c.Version, "Enabled": c.Enabled, "Manage": c.Manage, "ChatID": c.ChatID, "Every": c.Every, "HasToken": c.Token != "", "Connected": b.connected}
}
func (p *Panel) loadBot() error {
	if p.demo {
		return nil
	}
	p.bot.endpoint = "https://api.telegram.org"
	var raw []byte
	err := p.db.QueryRow("SELECT v FROM kv WHERE k='telegram'").Scan(&raw)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	// A damaged optional integration must not keep the panel offline. Leave
	// the stored values untouched until an administrator saves a replacement.
	disable := func(reason string) {
		p.bot.config = botSettings{Version: p.bot.config.Version}
		p.bot.offset = 0
		p.logs.WriteMessage(sb.LevelWarn, "已暂停 Telegram 机器人，请重新配置 · "+reason)
	}
	if err = json.Unmarshal(raw, &p.bot.config); err != nil {
		disable("设置格式无效")
		return nil
	}
	if err = p.bot.config.validate(); err != nil {
		disable(err.Error())
		return nil
	}
	err = p.db.QueryRow("SELECT v FROM kv WHERE k='tgOffset'").Scan(&raw)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if p.bot.offset, err = strconv.ParseInt(string(raw), 10, 64); err != nil || p.bot.offset < 0 {
		disable("更新偏移量无效")
	}
	return nil
}

func (c botSettings) validate() error {
	if c.Token != "" && !tokenPattern.MatchString(c.Token) {
		return errors.New("请检查机器人令牌格式")
	}
	if c.Enabled && (!chatPattern.MatchString(c.ChatID) || c.Token == "") {
		return errors.New("请提供有效令牌及管理员私聊 ID")
	}
	if c.Every != 0 && c.Every != 1 && c.Every != 6 && c.Every != 24 {
		return errors.New("推送间隔无效")
	}
	return nil
}

func (p *Panel) saveBot(c botSettings) error {
	if p.demo {
		return errors.New("演示模式禁止配置真实机器人")
	}
	b := &p.bot
	if c.Version != b.config.Version {
		return errors.New("机器人设置已变更，请刷新")
	}
	if !c.Enabled {
		c.Manage = false
	}
	if c.Token == "" {
		c.Token = b.config.Token
	}
	if !c.Enabled && c.ChatID == "" {
		c.Token = ""
	}
	if err := c.validate(); err != nil {
		return err
	}
	c.Version++
	offset := b.offset
	if c.Token != b.config.Token {
		offset = 0
	}
	raw, _ := json.Marshal(c)
	if _, err := p.db.Exec("INSERT INTO kv VALUES('telegram',$1),('tgOffset',$2)"+upsert, raw, offset); err != nil {
		return err
	}
	b.config, b.offset = c, offset
	p.startBot()
	p.logs.WriteMessage(sb.LevelInfo, "已更新 Telegram 设置")
	return nil
}
func (p *Panel) startBot() {
	b := &p.bot
	if b.cancel != nil {
		b.cancel()
	}
	b.connected = false
	b.out = nil
	if !b.config.Enabled || p.demo {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	b.out = make(chan string, 64)
	c := b.config
	go p.pushLoop(ctx, c, b.out)
	go p.poll(ctx, c, b.offset)
	p.notify("面板已上线\n" + p.summary())
}
func (p *Panel) notify(msg string) {
	p.alert("SingUI · " + p.cfg.Name + "\n" + msg)
	p.sendBot(msg)
}
func (p *Panel) sendBot(msg string) {
	if p.bot.out == nil {
		return
	}
	select {
	case p.bot.out <- "SingUI · " + p.cfg.Name + "\n" + msg:
	default:
		p.logs.WriteMessage(sb.LevelWarn, "Telegram 通知队列已满")
	}
}
func (p *Panel) summary() string {
	state := "已停止"
	if p.started != 0 {
		state = "运行中 " + time.Since(time.Unix(p.started, 0)).Round(time.Second).String()
	}
	var live, conns, used int64
	for _, u := range p.cfg.Users {
		n := p.meter(u.ID).live.Load()
		if n > 0 {
			live++
			conns += n
		}
		used += p.usage[u.ID]
	}
	return fmt.Sprintf("sing-box %s · %s\nCPU %.1f%% · 内存 %.1f%%\n在线 %d/%d · 连接 %d\n用户累计 %.2f GB · ↑ %.2f ↓ %.2f MB/s", p.version, state, p.metric.CPU, 100*p.metric.Memory/max(1, p.metric.Total), live, len(p.cfg.Users), conns, float64(used)/(1<<30), p.metric.Up/(1<<20), p.metric.Down/(1<<20))
}

var botHTTP = &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Never surface request URLs, remote response descriptions or message contents in logs.
func botCall(ctx context.Context, endpoint, token, method string, body Object, result any) error {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/bot"+token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return errors.New("Telegram 请求无效")
	}
	req.Header.Set("Content-Type", "application/json")
	r, err := botHTTP.Do(req)
	if err != nil {
		return errors.New("无法连接 Telegram")
	}
	defer r.Body.Close()
	var resp struct {
		OK     bool
		Result json.RawMessage
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&resp) != nil || r.StatusCode != 200 || !resp.OK {
		return fmt.Errorf("Telegram 接口异常 HTTP %d", r.StatusCode)
	}
	if result != nil && json.Unmarshal(resp.Result, result) != nil {
		return errors.New("Telegram 响应无效")
	}
	return nil
}
func (p *Panel) pushLoop(ctx context.Context, c botSettings, out <-chan string) {
	var reports <-chan time.Time
	if c.Every > 0 {
		t := time.NewTicker(time.Duration(c.Every) * time.Hour)
		defer t.Stop()
		reports = t.C
	}
	for {
		var text string
		select {
		case <-ctx.Done():
			return
		case <-reports:
			p.Lock()
			text = "SingUI · " + p.cfg.Name + "\n" + p.summary()
			p.Unlock()
		case text = <-out:
		}
		if len([]rune(text)) > 3500 {
			text = string([]rune(text)[:3500]) + "…"
		}
		if err := botCall(ctx, p.bot.endpoint, c.Token, "sendMessage", Object{"chat_id": c.ChatID, "text": text}, nil); err != nil && ctx.Err() == nil {
			p.logs.WriteMessage(sb.LevelWarn, "状态推送失败 · "+err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
func (p *Panel) poll(ctx context.Context, c botSettings, offset int64) {
	failures := 0
	for ctx.Err() == nil {
		var updates []update
		err := botCall(ctx, p.bot.endpoint, c.Token, "getUpdates", Object{"timeout": 22, "offset": offset, "limit": 30, "allowed_updates": []string{"message"}}, &updates)
		p.Lock()
		if ctx.Err() != nil || p.bot.config.Version != c.Version {
			p.Unlock()
			return
		}
		p.bot.connected = err == nil
		if err == nil {
			for _, u := range updates {
				if u.ID < offset {
					continue
				}
				// Persist the high water mark before executing an administrative action.
				if _, err = p.db.Exec("INSERT INTO kv VALUES('tgOffset',$1)"+upsert, u.ID+1); err != nil {
					break
				}
				offset = u.ID + 1
				p.bot.offset = offset
				if reply := p.command(c, u); reply != "" {
					p.sendBot(reply)
				}
				// A batch can contain many administrative commands; allow other requests in between.
				p.Unlock()
				p.Lock()
				if ctx.Err() != nil || p.bot.config.Version != c.Version {
					p.Unlock()
					return
				}
			}
		}
		p.Unlock()
		if err != nil {
			if failures == 0 {
				p.logs.WriteMessage(sb.LevelWarn, err.Error())
			}
			failures = min(5, failures+1)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second << failures):
			}
		} else {
			failures = 0
		}
	}
}
func (p *Panel) command(c botSettings, u update) string {
	m := u.Message
	age := time.Now().Unix() - m.Date
	if !c.Enabled || m.Chat.Type != "private" || m.From.Bot || m.Chat.ID != m.From.ID || strconv.FormatInt(m.From.ID, 10) != c.ChatID || age > 120 || age < -15 {
		return ""
	}
	cmd, arg, _ := strings.Cut(strings.TrimSpace(m.Text), " ")
	arg = strings.TrimSpace(arg)
	switch cmd {
	case "/start", "/help":
		return "/status 状态\n/inbounds 入站列表\n/users 用户列表\n/on 启动内核\n/stop yes 停止内核\n/restart yes 重启内核\n/enable 用户名 · /disable 用户名\n/in_on 入站名 · /in_off 入站名"
	case "/status":
		return p.summary()
	case "/inbounds":
		var lines []string
		for _, i := range p.cfg.Inbounds {
			lines = append(lines, fmt.Sprintf("%s · %s · %s", i.Name, i.Type, onOff(i.Enabled)))
		}
		return fmt.Sprintf("%d 个入站\n%s", len(lines), strings.Join(lines, "\n"))
	case "/users":
		var lines []string
		for _, v := range p.cfg.Users {
			lines = append(lines, fmt.Sprintf("%s · %s · %.2f GB", v.Name, onOff(v.allowed(p.usage[v.ID])), float64(p.usage[v.ID])/(1<<30)))
		}
		return fmt.Sprintf("%d 个用户\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !c.Manage {
		return "远程管理未开启。发送 /help 查看帮助。"
	}
	next := p.cfg
	next.Version++
	switch cmd {
	case "/on":
		next.Running = true
	case "/stop", "/restart":
		if arg != "yes" {
			return "当前连接将断开。请发送 " + cmd + " yes 确认。"
		}
		next.Running = cmd == "/restart"
	case "/enable", "/disable":
		next.Users = append([]User{}, next.Users...)
		found := false
		for i, v := range next.Users {
			if v.Name == arg {
				next.Users[i].Enabled = cmd == "/enable"
				found = true
				break
			}
		}
		if !found {
			return "找不到该用户。"
		}
	case "/in_on", "/in_off":
		next.Inbounds = append([]Inbound{}, next.Inbounds...)
		found := false
		for j, i := range next.Inbounds {
			if i.Name == arg {
				next.Inbounds[j].Enabled = cmd == "/in_on"
				found = true
				break
			}
		}
		if !found {
			return "找不到该入站。"
		}
	default:
		return "请发送 /help 查看命令。"
	}
	var err error
	if cmd == "/restart" {
		err = p.reload(next, true)
	} else {
		err = p.apply(next)
	}
	if err != nil {
		p.logs.WriteMessage(sb.LevelError, "Telegram 管理失败 · "+err.Error())
		return "操作失败，请在面板查看日志。"
	}
	p.logs.WriteMessage(sb.LevelInfo, "Telegram 管理员已执行 "+cmd)
	return "已执行 " + cmd + "\n" + p.summary()
}
func onOff(v bool) string {
	if v {
		return "启用"
	}
	return "停用"
}
