package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gofrs/uuid/v5"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Object = map[string]any
type Inbound struct {
	SSKey                                                                                             string `json:",omitempty"`
	Destination, Network                                                                              string
	DestinationPort                                                                                   int
	ID, Name, Type, Listen, Host, Transport, Path, Security, SNI, Cert, Key, Private, ShortID, Method string
	Port                                                                                              int
	Enabled, Vision                                                                                   bool
}
type User struct {
	attached                                []externalLink
	SSKeys                                  map[string]string `json:",omitempty"`
	Groups                                  []string
	Reset                                   Schedule
	Note, TelegramID                        string
	MaxIPs, MaxDevices                      int
	Links                                   []string
	ID, Name, UUID, Password, Token, Expiry string
	Inbounds                                []string
	Enabled                                 bool
	Quota                                   float64
}
type Rule struct {
	Field, Value, Target string
	Enabled              bool
}
type Config struct {
	Sources                           []Source
	Reset                             Schedule
	Targets                           []string
	Groups                            []string
	Hosts                             []Host
	Subscription                      Subscription
	RuleSets                          []Object
	Native                            *NativeConfig `json:",omitempty"`
	Version                           int
	Name, Host, BaseURL, Level, Final string
	Running                           bool
	Inbounds                          []Inbound
	Users                             []User
	Outbounds                         []Object
	Rules                             []Rule
	DNS                               Object
}

func initial() Config {
	return Config{Version: 1, Name: "主服务器", Host: "127.0.0.1", Level: "info", Final: "direct", Running: true, Inbounds: []Inbound{}, Users: []User{}, Rules: []Rule{}, Outbounds: []Object{}, DNS: Object{"servers": []Object{{"type": "local", "tag": "system"}}, "final": "system"}}
}
func secret(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
func (u User) allowed(used int64) bool {
	return u.allowedOn(used, time.Now().UTC().Format(time.DateOnly))
}
func (u User) allowedOn(used int64, today string) bool {
	return u.Enabled && (u.Expiry == "" || today <= u.Expiry) && (u.Quota == 0 || float64(used) < u.Quota*(1<<30))
}

var validID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")
var validHost = regexp.MustCompile("^[a-zA-Z0-9._-]+$")

func hostOK(h string) bool { return validHost.MatchString(h) || net.ParseIP(h) != nil }
func validURLPort(u *url.URL) bool {
	if u.Port() == "" {
		return !strings.HasSuffix(u.Host, ":")
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port > 0
}

func (c *Config) prepare() error {
	if c.Inbounds == nil || c.Users == nil || c.Rules == nil || c.Outbounds == nil || c.DNS == nil || strings.TrimSpace(c.Name) == "" || !hostOK(c.Host) {
		return errors.New("请检查服务器信息或备份格式")
	}
	if c.BaseURL != "" {
		base, err := url.Parse(c.BaseURL)
		if err != nil || base.Hostname() == "" || base.User != nil || strings.ContainsAny(c.BaseURL, "\\?#") || (base.Scheme != "https" && base.Scheme != "http") || !validURLPort(base) {
			return errors.New("订阅服务地址必须为完整的 HTTP 或 HTTPS 地址")
		}
	}
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, c.Level) && !(c.Native != nil && slices.Contains([]string{"trace", "fatal", "panic"}, c.Level)) {
		return errors.New("日志级别无效")
	}
	tags := map[string]bool{"direct": true}
	// Built-ins and native endpoints cannot belong to an outbound source.
	claimed := map[string]bool{"direct": true}
	if c.Native != nil {
		endpoints, _ := c.Native.Extra["endpoints"].([]any)
		for _, v := range endpoints {
			e, _ := v.(Object)
			if t := str(e, "tag"); t != "" {
				tags[t], claimed[t] = true, true
			}
		}
	}
	for _, o := range c.Outbounds {
		if err := prepareSSOutbound(o); err != nil {
			return err
		}
		tag, _ := o["tag"].(string)
		if tag == "" || tag == "reject" || tags[tag] {
			return errors.New("出站 tag 缺失、重复或保留")
		}
		tags[tag] = true
	}
	// A manually removed outbound no longer belongs to a source. Never
	// let a later refresh replace an unrelated outbound reusing its tag.
	for j := range c.Sources {
		v := &c.Sources[j]
		if !sourceURL(v.URL) || strings.TrimSpace(v.Name) == "" {
			return errors.New("订阅来源无效")
		}
		kept := make([]string, 0, len(v.Tags))
		for _, tag := range v.Tags {
			if tags[tag] && !claimed[tag] {
				kept = append(kept, tag)
				claimed[tag] = true
			}
		}
		v.Tags = kept
	}
	if !tags[c.Final] {
		return errors.New("请先更改默认出站")
	}
	for _, r := range c.Rules {
		if !tags[r.Target] && r.Target != "reject" {
			return errors.New("路由规则引用了不存在的出站")
		}
		if r.Field == "inbound" && !hasInbound(c.Inbounds, r.Value) {
			return errors.New("路由规则引用了不存在的入站")
		}
	}
	var servers []Object
	raw, _ := json.Marshal(c.DNS["servers"])
	if json.Unmarshal(raw, &servers) != nil || len(servers) == 0 {
		return errors.New("请至少保留一个 DNS 服务器")
	}
	resolvers := map[string]bool{}
	for _, o := range servers {
		tag, _ := o["tag"].(string)
		if tag == "" || resolvers[tag] {
			return errors.New("DNS tag 不能为空或重复")
		}
		resolvers[tag] = true
	}
	final, _ := c.DNS["final"].(string)
	if !resolvers[final] {
		return errors.New("请指定有效的默认 DNS 解析器")
	}
	ids, names, ports := map[string]bool{}, map[string]bool{}, map[int]bool{}
	inboundTypes := make(map[string]string, len(c.Inbounds))
	for j := range c.Inbounds {
		i := &c.Inbounds[j]
		if i.Listen == "" {
			i.Listen = "0.0.0.0"
		}
		inboundTypes[i.ID] = i.Type
		if ports[i.Port] {
			return portError(fmt.Sprintf("端口 %d 已被其他入站占用，请更换端口。", i.Port))
		}
		if !validID.MatchString(i.ID) || ids[i.ID] || strings.TrimSpace(i.Name) == "" || names[i.Name] || i.Port < 1 || i.Port > 65535 || net.ParseIP(i.Listen) == nil || (i.Host != "" && !hostOK(i.Host)) {
			return fmt.Errorf("请检查入站名称、地址和端口是否有效且无重复 · %s", i.Name)
		}
		ids[i.ID], ports[i.Port], names[i.Name] = true, true, true
		if !slices.Contains([]string{"vless", "vmess", "trojan", "shadowsocks", "anytls", "tuic", "hysteria2", "socks", "http", "mixed", "direct"}, i.Type) {
			return errors.New("入站协议无效")
		}
		if i.Type == "direct" {
			if !hostOK(i.Destination) || i.DestinationPort < 1 || i.DestinationPort > 65535 || !slices.Contains([]string{"tcp", "udp", "dual"}, i.Network) || i.Security != "none" {
				return errors.New("请检查转发目标地址、端口和网络类型")
			}
			ip := net.ParseIP(i.Destination)
			if i.Port == i.DestinationPort && (i.Listen == i.Destination || strings.EqualFold(i.Destination, "localhost") || ip.IsLoopback() || ip.IsUnspecified()) {
				return errors.New("请避免将流量转发到当前监听端口")
			}
		}
		if !slices.Contains([]string{"none", "tls", "reality"}, i.Security) {
			return errors.New("安全类型无效")
		}
		if i.Vision && (i.Transport != "tcp" || i.Type != "vless" || i.Security == "none") {
			return errors.New("Vision 需要 VLESS、TCP 和 TLS 或 REALITY")
		}
		if err := i.prepareSS(); err != nil {
			return err
		}
		if i.Security == "reality" {
			if i.Private == "" {
				k, err := ecdh.X25519().GenerateKey(rand.Reader)
				if err != nil {
					return err
				}
				i.Private = base64.RawURLEncoding.EncodeToString(k.Bytes())
			}
			if i.ShortID == "" {
				b := make([]byte, 8)
				rand.Read(b)
				i.ShortID = hex.EncodeToString(b)
			}
			if _, err := hex.DecodeString(i.ShortID); err != nil || len(i.ShortID) > 16 || i.publicKey() == "" || !hostOK(i.SNI) || i.ShortID == "" || i.Type != "vless" {
				return errors.New("请检查 REALITY 密钥和握手域名")
			}
		}
		if i.Security == "tls" && (i.Cert == "" || i.Key == "") {
			return errors.New("请填写 TLS 证书和私钥路径")
		}
		if slices.Contains([]string{"hysteria2", "anytls", "tuic"}, i.Type) && i.Security != "tls" {
			return errors.New("该协议需要 TLS")
		}
	}
	if err := c.validateExtras(); err != nil {
		return err
	}
	names = map[string]bool{}
	keys := map[string]bool{}
	for j := range c.Users {
		u := &c.Users[j]
		if !validID.MatchString(u.ID) || ids[u.ID] || strings.TrimSpace(u.Name) == "" || names[u.Name] || u.Quota < 0 || u.Quota > 8e9 {
			return errors.New("请检查用户名、配额与绑定入站，名称不可重复")
		}
		// Normalize imported bindings before assigning per-listener credentials.
		bindings := make([]string, 0, len(u.Inbounds))
		seen := make(map[string]bool, len(u.Inbounds))
		for _, id := range u.Inbounds {
			switch inboundTypes[id] {
			case "direct":
				return errors.New("端口转发不支持用户绑定，请先解绑用户")
			case "":
				return errors.New("用户绑定的入站不存在")
			}
			if !seen[id] {
				bindings = append(bindings, id)
				seen[id] = true
			}
		}
		u.Inbounds = bindings
		if u.Expiry != "" {
			if _, err := time.Parse("2006-01-02", u.Expiry); err != nil {
				return errors.New("日期格式无效")
			}
		}
		if u.UUID == "" {
			u.UUID = uuid.Must(uuid.NewV4()).String()
		}
		if parsed, err := uuid.FromString(u.UUID); err != nil || parsed.String() != u.UUID {
			return errors.New("UUID 无效")
		}
		if u.Password == "" {
			u.Password = secret(20)
		}
		if u.Token == "" {
			u.Token = secret(32)
		}
		if len(u.Password) < 8 || len(u.Token) < 24 || !validID.MatchString(u.Token) || keys[u.UUID] || keys[u.Password] || keys[u.Token] {
			return errors.New("凭据重复或过短，密码至少 8 位")
		}
		keys[u.UUID], keys[u.Password], keys[u.Token] = true, true, true
		ids[u.ID], names[u.Name] = true, true
	}
	return c.prepareSSUsers()
}
func hasInbound(in []Inbound, id string) bool {
	return slices.ContainsFunc(in, func(i Inbound) bool { return i.ID == id })
}
func (i Inbound) publicKey() string {
	raw, err := base64.RawURLEncoding.DecodeString(i.Private)
	if err != nil {
		return ""
	}
	k, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
}
func (i Inbound) transport() Object {
	if i.Transport == "grpc" {
		return Object{"type": "grpc", "service_name": i.Path}
	}
	return Object{"type": i.Transport, "path": i.Path}
}
func (i Inbound) credentials(u User, server bool) Object {
	a := Object{}
	if server {
		a["name"] = u.Name
	}
	switch i.Type {
	case "shadowsocks":
		password := u.Password
		if ssKeySize(i.Method) > 0 {
			password = u.SSKeys[i.ssKeyID()]
			if !server && !i.ssSingle() {
				password = i.SSKey + ":" + password
			}
		}
		a["password"] = password
	case "vless", "vmess", "tuic":
		a["uuid"] = u.UUID
		if i.Type == "tuic" {
			a["password"] = u.Password
		}
		if i.Type == "vless" && i.Vision {
			a["flow"] = "xtls-rprx-vision"
		}
	case "mixed", "http", "socks":
		delete(a, "name")
		a["username"] = u.Name
		a["password"] = u.Password
	default:
		a["password"] = u.Password
	}
	return a
}
func (i Inbound) inbound(users []Object) Object {
	if i.Type == "direct" {
		a := Object{"type": "direct", "tag": i.ID, "listen": i.Listen, "listen_port": i.Port, "override_address": i.Destination, "override_port": i.DestinationPort}
		if i.Network != "dual" {
			a["network"] = i.Network
		}
		return a
	}
	a := Object{"type": i.Type, "tag": i.ID, "listen": i.Listen, "listen_port": i.Port, "users": users}
	if i.Type == "shadowsocks" {
		a["method"] = i.Method
		if i.ssSingle() && len(users) == 1 {
			delete(a, "users")
			a["password"] = users[0]["password"]
		} else if i.SSKey != "" {
			a["password"] = i.SSKey
		}
	}
	if i.Transport != "tcp" && i.Transport != "" {
		a["transport"] = i.transport()
	}
	if i.Security != "none" {
		t := Object{"enabled": true, "server_name": i.SNI}
		if i.Security == "tls" {
			t["certificate_path"] = i.Cert
			t["key_path"] = i.Key
		} else {
			t["reality"] = Object{"enabled": true, "handshake": Object{"server": i.SNI, "server_port": 443}, "private_key": i.Private, "short_id": []string{i.ShortID}}
		}
		a["tls"] = t
	}
	return a
}
func (i Inbound) outbound(u User, host string) Object {
	a := i.credentials(u, false)
	if i.Host != "" {
		host = i.Host
	}
	a["type"], a["tag"], a["server"], a["server_port"] = i.Type, i.Name, host, i.Port
	if i.Type == "mixed" {
		a["type"] = "socks"
		if i.Security == "tls" {
			a["type"] = "http"
		}
	}
	if i.Type == "shadowsocks" {
		a["method"] = i.Method
	}
	if i.Transport != "tcp" && i.Transport != "" {
		a["transport"] = i.transport()
	}
	if i.Security != "none" {
		t := Object{"enabled": true, "server_name": i.SNI}
		if i.Security == "reality" {
			t["utls"] = Object{"enabled": true, "fingerprint": "chrome"}
			t["reality"] = Object{"enabled": true, "public_key": i.publicKey(), "short_id": i.ShortID}
		}
		a["tls"] = t
	}
	return a
}
func (c Config) render(usage map[string]int64) ([]byte, error) {
	return c.renderActive(c.allowedSet(usage))
}

func (c Config) renderActive(active map[string]bool) ([]byte, error) {
	in, rules := []Object{}, []Object{}
	// Walk actual bindings once, preserving account order for every listener.
	bindings := make(map[string][]int, len(c.Inbounds))
	for j, u := range c.Users {
		if active[u.ID] {
			for _, id := range u.Inbounds {
				bindings[id] = append(bindings[id], j)
			}
		}
	}
	for _, i := range c.Inbounds {
		if !i.Enabled {
			continue
		}
		users := make([]Object, 0, len(bindings[i.ID]))
		for _, j := range bindings[i.ID] {
			users = append(users, i.credentials(c.Users[j], true))
		}
		// Never open a passwordless listener when all accounts are suspended.
		if len(users) > 0 || i.Type == "direct" {
			in = append(in, i.inbound(users))
		}
	}
	for _, r := range c.Rules {
		if !r.Enabled {
			continue
		}
		if !slices.Contains([]string{"domain", "domain_suffix", "domain_keyword", "ip_cidr", "source_ip_cidr", "rule_set", "protocol", "auth_user", "domain_regex", "network", "inbound", "ip_is_private"}, r.Field) || r.Value == "" {
			return nil, errors.New("路由匹配项无效")
		}
		values := r.values()
		if slices.Contains(values, "") {
			return nil, errors.New("路由匹配内容不能为空")
		}
		a := Object{r.Field: values}
		if r.Field == "ip_is_private" {
			a[r.Field] = true
		}
		if r.Target == "reject" {
			a["action"] = "reject"
		} else {
			a["action"] = "route"
			a["outbound"] = r.Target
		}
		rules = append(rules, a)
	}
	if c.Native != nil {
		return c.Native.render(c, in, rules)
	}
	out := append([]Object{{"type": "direct", "tag": "direct"}}, c.Outbounds...)
	route := Object{"rules": rules, "final": c.Final}
	if len(c.RuleSets) > 0 {
		route["rule_set"] = c.RuleSets
	}
	if tag, ok := c.DNS["final"].(string); ok && tag != "" {
		route["default_domain_resolver"] = tag
	}
	return json.Marshal(Object{"log": Object{"level": c.Level, "disabled": false, "timestamp": false}, "dns": c.DNS, "route": route, "inbounds": in, "outbounds": out})
}
