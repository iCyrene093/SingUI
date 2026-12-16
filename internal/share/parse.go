// SPDX-License-Identifier: GPL-3.0-or-later
// Share URI handling adapted from MetaCubeX/mihomo v1.19.35 common/convert.
// Only fields with known semantics are copied. Input values are never logged.
package share

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"
	"github.com/sagernet/sing-box/transport/sip003"
)

type object = map[string]any
type Node struct {
	Name           string
	SingBox, Clash object
}

func valueOr(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}
func first(q url.Values, names ...string) string {
	for _, n := range names {
		if v := q.Get(n); v != "" {
			return v
		}
	}
	return ""
}
func flag(v string) bool  { return v == "1" || strings.EqualFold(v, "true") }
func clean(v string) bool { return utf8.ValidString(v) && strings.IndexFunc(v, unicode.IsControl) < 0 }

var badURI = errors.New("请检查节点地址和端口")
var badAuth = errors.New("请检查节点认证信息")

// Parse is entirely local. Even an HTTP(S) URI describes one proxy, never
// a subscription to fetch. Share credentials must not appear in errors.
func Parse(link string) (Node, error) {
	var zero Node
	scheme, body, ok := strings.Cut(strings.TrimSpace(link), "://")
	if !ok || body == "" || !clean(link) || len(link) > 65536 {
		return zero, errors.New("分享链接不完整或过长")
	}
	scheme = strings.ToLower(scheme)
	var u *url.URL
	var err error
	part, _, _ := strings.Cut(body, "#")
	part, _, _ = strings.Cut(part, "?")
	at := strings.LastIndexByte(part, '@')
	if scheme == "vmess" && at < 0 {
		u, err = vmess(body)
	} else if scheme == "ss" && at < 0 {
		u, err = legacySS(body)
	} else if scheme == "ss" {
		// Some exporters leave standard Base64 slashes unescaped in
		// SIP002 userinfo. Keep them out of the URL path.
		u, err = url.Parse("ss://" + strings.ReplaceAll(body[:at], "/", "%2F") + body[at:])
	} else {
		u, err = url.Parse(link)
	}
	if err != nil || u == nil || !clean(u.Fragment) {
		return zero, badURI
	}
	server := u.Hostname()
	port := u.Port()
	if port == "" && (scheme == "hy2" || scheme == "hysteria2") {
		port = "443"
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 || server == "" || !clean(server) || strings.ContainsAny(server, " /\\@?#") || strings.Contains(server, ":") && net.ParseIP(server) == nil {
		return zero, badURI
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return zero, errors.New("分享链接参数格式无效")
	}
	for _, vs := range q {
		for _, v := range vs {
			if !clean(v) {
				return zero, errors.New("分享链接参数包含无效字符")
			}
		}
	}
	name := valueOr(strings.TrimSpace(u.Fragment), net.JoinHostPort(server, port))
	if len(name) > 1024 {
		return zero, errors.New("节点名称过长")
	}
	out := object{"type": scheme, "server": server, "server_port": int(number)}
	proxy := object{"type": scheme, "server": server, "port": int(number)}
	n := Node{name, out, proxy}
	user := u.User.Username()
	pass, hasPass := u.User.Password()
	if !clean(user) || !clean(pass) {
		return zero, badAuth
	}
	auth := user
	if hasPass {
		auth += ":" + pass
	}
	tls := false
	switch scheme {
	case "vless", "vmess", "trojan":
		if scheme == "trojan" {
			if auth == "" {
				return zero, badAuth
			}
			out["password"], proxy["password"] = auth, auth
		} else {
			id, e := uuid.FromString(user)
			if e != nil || hasPass {
				return zero, errors.New("节点 UUID 无效")
			}
			out["uuid"], proxy["uuid"] = id.String(), id.String()
			switch strings.ToLower(q.Get("packetEncoding")) {
			case "none":
				if scheme == "vless" {
					out["packet_encoding"] = ""
				}
			case "packet", "packetaddr":
				out["packet_encoding"], proxy["packet-addr"] = "packetaddr", true
			case "", "xudp":
				out["packet_encoding"], proxy["xudp"] = "xudp", true
			default:
				return zero, errors.New("不支持此数据包编码")
			}
		}
		proxy["udp"] = true
		sec := strings.ToLower(q.Get("security"))
		switch sec {
		case "":
			tls = scheme == "trojan"
		case "tls", "reality":
			tls = true
		case "none":
		default:
			return zero, errors.New("不支持此安全模式")
		}
		if first(q, "pbk", "publicKey") != "" && sec != "reality" {
			return zero, errors.New("含 REALITY 公钥的链接需指定 security=reality")
		}
		if scheme == "trojan" && !tls {
			return zero, errors.New("Clash 的 Trojan 节点需要 TLS")
		}
		if scheme == "vless" {
			if enc := q.Get("encryption"); enc != "" && enc != "none" {
				return zero, errors.New("sing-box 不支持此 VLESS 加密方式")
			}
			if flow := strings.ToLower(q.Get("flow")); flow != "" {
				if flow != "xtls-rprx-vision" || !tls || !slices.Contains([]string{"", "tcp", "raw"}, q.Get("type")) {
					return zero, errors.New("请检查 VLESS 流控和传输方式")
				}
				out["flow"], proxy["flow"] = flow, flow
			}
		}
		if scheme == "vmess" {
			aid, e := strconv.ParseUint(valueOr(q.Get("aid"), "0"), 10, 16)
			if e != nil {
				return zero, errors.New("VMess alterId 无效")
			}
			cipher := valueOr(q.Get("encryption"), "auto")
			if !slices.Contains([]string{"auto", "none", "zero", "aes-128-cfb", "aes-128-gcm", "chacha20-poly1305"}, cipher) {
				return zero, errors.New("VMess 加密方式无效")
			}
			proxy["cipher"], out["security"] = cipher, cipher
			proxy["alterId"], out["alter_id"] = int(aid), int(aid)
		}
		if q.Get("type") == "raw" {
			q.Set("type", "tcp")
		}
		if q.Get("type") == "grpc" && q.Get("serviceName") == "" {
			q.Set("serviceName", strings.TrimPrefix(q.Get("path"), "/"))
		}
		if q.Get("type") == "ws" {
			normalizeWS(q)
		}
		if e := transport(q, proxy, out); e != nil {
			return zero, e
		}
	case "ss":
		if !hasPass {
			b, e := decodeBase64(user)
			if e != nil {
				return zero, badAuth
			}
			user, pass, hasPass = strings.Cut(string(b), ":")
		}
		if !hasPass || user == "" || pass == "" || !clean(pass) || !clean(user) {
			return zero, badAuth
		}
		switch user {
		case "none", "aes-128-gcm", "aes-192-gcm", "aes-256-gcm", "chacha20-ietf-poly1305", "xchacha20-ietf-poly1305",
			"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305",
			"aes-128-ctr", "aes-192-ctr", "aes-256-ctr", "aes-128-cfb", "aes-192-cfb", "aes-256-cfb", "rc4-md5", "chacha20-ietf", "xchacha20":
		default:
			return zero, errors.New("Shadowsocks 加密方式无效")
		}
		out["type"], out["method"], out["password"] = "shadowsocks", user, pass
		proxy["cipher"], proxy["password"], proxy["udp"] = user, pass, true
		if flag(first(q, "udp-over-tcp", "uot")) {
			proxy["udp-over-tcp"] = true
			out["udp_over_tcp"] = object{"enabled": true}
		}
		if plugin := q.Get("plugin"); plugin != "" {
			if e := ssPlugin(plugin, proxy, out); e != nil {
				return zero, e
			}
		}
	case "anytls", "hysteria2", "hy2":
		tls = true
		if scheme == "anytls" && hasPass {
			auth = pass
		}
		if auth == "" {
			return zero, badAuth
		}
		out["password"], proxy["password"] = auth, auth
		proxy["udp"] = true
		if scheme != "anytls" {
			out["type"], proxy["type"] = "hysteria2", "hysteria2"
			if obfs := q.Get("obfs"); obfs != "" {
				secret := first(q, "obfs-password", "obfsPassword")
				if obfs != "salamander" || secret == "" {
					return zero, errors.New("Hysteria2 混淆参数无效")
				}
				out["obfs"] = object{"type": obfs, "password": secret}
				proxy["obfs"], proxy["obfs-password"] = obfs, secret
			}
		}
	case "tuic":
		tls = true
		id, e := uuid.FromString(user)
		if e != nil || !hasPass || pass == "" {
			return zero, errors.New("TUIC v5 需要 UUID 和密码")
		}
		out["uuid"], proxy["uuid"] = id.String(), id.String()
		out["password"], proxy["password"] = pass, pass
		proxy["udp"] = true
		if cc := first(q, "congestion_control", "congestion-controller"); cc != "" {
			if !slices.Contains([]string{"bbr", "cubic", "new_reno"}, cc) {
				return zero, errors.New("TUIC 拥塞控制无效")
			}
			out["congestion_control"], proxy["congestion-controller"] = cc, cc
		}
		if mode := first(q, "udp_relay_mode", "udp-relay-mode"); mode != "" {
			if mode != "native" && mode != "quic" {
				return zero, errors.New("TUIC UDP 转发模式无效")
			}
			out["udp_relay_mode"], proxy["udp-relay-mode"] = mode, mode
		}
	case "socks", "socks5", "socks5h", "http", "https":
		if u.Path != "" && u.Path != "/" {
			return zero, errors.New("请输入代理节点链接，不能使用订阅地址")
		}
		if !hasPass && user != "" {
			if b, e := decodeBase64(user); e == nil && clean(string(b)) && strings.Contains(string(b), ":") {
				user, pass, _ = strings.Cut(string(b), ":")
			}
		}
		if strings.HasPrefix(scheme, "socks") {
			out["type"], proxy["type"], proxy["udp"] = "socks", "socks5", true
		} else {
			out["type"], proxy["type"] = "http", "http"
			tls = scheme == "https"
		}
		if user != "" || pass != "" {
			out["username"], proxy["username"] = user, user
			out["password"], proxy["password"] = pass, pass
		}
	default:
		return zero, errors.New("不支持此分享协议")
	}
	if tls {
		if e := applyTLS(scheme, q, proxy, out); e != nil {
			return zero, e
		}
	}
	return n, nil
}

func applyTLS(scheme string, q url.Values, p, o object) error {
	t := object{"enabled": true}
	o["tls"] = t
	p["tls"] = true
	sni := first(q, "sni", "peer", "serverName", "servername")
	if sni != "" {
		t["server_name"] = sni
		if scheme == "vmess" || scheme == "vless" {
			p["servername"] = sni
		} else {
			p["sni"] = sni
		}
	}
	if flag(first(q, "insecure", "allowInsecure", "allow_insecure", "skip-cert-verify")) {
		t["insecure"], p["skip-cert-verify"] = true, true
	}
	if alpn := q.Get("alpn"); alpn != "" {
		list := strings.Split(alpn, ",")
		for i, s := range list {
			list[i] = strings.TrimSpace(s)
			if len(list[i]) == 0 || len(list[i]) > 255 {
				return errors.New("ALPN 参数无效")
			}
		}
		t["alpn"], p["alpn"] = list, list
	}
	if scheme == "tuic" && flag(q.Get("disable_sni")) {
		t["disable_sni"], p["disable-sni"] = true, true
	}
	// A certificate hash cannot be used as a public-key hash. Never silently
	// turn a pinned link into a client profile without that verification.
	if first(q, "pinSHA256", "pinsha256", "pcs", "hpkp", "fingerprint") != "" {
		return errors.New("此证书固定参数无法在两种客户端间等价转换")
	}
	if first(q, "ech", "echConfig") != "" {
		return errors.New("暂不支持转换 ECH 参数")
	}
	fp := strings.ToLower(q.Get("fp"))
	if strings.EqualFold(q.Get("security"), "reality") {
		key, sid := first(q, "pbk", "publicKey"), first(q, "sid", "shortId")
		b, e := base64.RawURLEncoding.DecodeString(key)
		_, h := hex.DecodeString(sid)
		if e != nil || len(b) != 32 || h != nil || len(sid) > 16 || sni == "" {
			return errors.New("请检查 REALITY 公钥、短 ID 和 SNI")
		}
		p["reality-opts"] = object{"public-key": key, "short-id": sid}
		t["reality"] = object{"enabled": true, "public_key": key, "short_id": sid}
		fp = valueOr(fp, "chrome")
	}
	if fp != "" && scheme != "tuic" && scheme != "hy2" && scheme != "hysteria2" {
		switch fp {
		case "chrome", "firefox", "edge", "safari", "360", "qq", "ios", "android", "random", "randomized":
		default:
			return errors.New("不支持此 TLS 客户端指纹")
		}
		p["client-fingerprint"] = fp
		t["utls"] = object{"enabled": true, "fingerprint": fp}
	}
	return nil
}

func normalizeWS(q url.Values) {
	path, e := url.Parse(q.Get("path"))
	if e != nil {
		return
	}
	nested := path.Query()
	if nested.Get("ed") == "" {
		return
	}
	for _, name := range []string{"ed", "eh"} {
		if nested.Has(name) && !q.Has(name) {
			q.Set(name, nested.Get(name))
		}
		nested.Del(name)
	}
	path.RawQuery = nested.Encode()
	q.Set("path", path.String())
}

func ssPlugin(spec string, p, o object) error {
	name, options, _ := strings.Cut(spec, ";")
	args, err := sip003.ParsePluginOptions(options)
	if err != nil {
		return errors.New("Shadowsocks 插件参数无效")
	}
	switch name {
	case "obfs-local", "simple-obfs", "obfs":
		mode, ok := args.Get("obfs")
		if !ok {
			mode = "http"
		}
		if mode != "http" && mode != "tls" {
			return errors.New("Shadowsocks 混淆方式无效")
		}
		host, _ := args.Get("obfs-host")
		name = "obfs-local"
		p["plugin"] = "obfs"
		p["plugin-opts"] = object{"mode": mode, "host": host}
	case "v2ray-plugin":
		for k := range args {
			// Never propagate file paths, client-specific certificate
			// overrides or unsupported plugin parameters.
			switch k {
			case "mode", "host", "path", "tls", "mux":
			default:
				return errors.New("不支持此 v2ray-plugin 参数")
			}
		}
		if mode, ok := args.Get("mode"); ok && mode != "websocket" {
			return errors.New("v2ray-plugin 仅支持 WebSocket")
		}
		host, _ := args.Get("host")
		path, _ := args.Get("path")
		_, tls := args.Get("tls")
		mux := true
		if raw, ok := args.Get("mux"); ok {
			count, err := strconv.ParseUint(raw, 10, 16)
			if err != nil {
				return errors.New("v2ray-plugin 复用参数无效")
			}
			mux = count > 0
		}
		p["plugin"] = name
		p["plugin-opts"] = object{"mode": "websocket", "host": valueOr(host, "cloudfront.com"), "path": valueOr(path, "/"), "tls": tls, "mux": mux}
	default:
		return errors.New("不支持此 Shadowsocks 插件")
	}
	o["plugin"], o["plugin_opts"] = name, options
	return nil
}

// Convert the original Shadowsocks base64(method:password@host:port)
// syntax to SIP002 without interpreting password bytes as URL syntax.
func legacySS(body string) (*url.URL, error) {
	s, fragment, _ := strings.Cut(body, "#")
	u, err := url.Parse("ss://placeholder#" + fragment)
	if err != nil {
		return nil, badURI
	}
	s, query, _ := strings.Cut(s, "?")
	b, e := decodeBase64(s)
	if e != nil {
		return nil, badURI
	}
	pos := strings.LastIndexByte(string(b), '@')
	if pos < 1 {
		return nil, badURI
	}
	method, pass, ok := strings.Cut(string(b[:pos]), ":")
	if !ok {
		return nil, badAuth
	}
	return &url.URL{Scheme: "ss", Host: string(b[pos+1:]), User: url.UserPassword(method, pass), RawQuery: query, Fragment: u.Fragment}, nil
}

// Normalize v2rayN VMess JSON into the same fields as the AEAD URI.
func vmess(body string) (*url.URL, error) {
	body, frag, _ := strings.Cut(body, "#")
	b, e := decodeBase64(body)
	if e != nil {
		return nil, badURI
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(b, &v) != nil {
		return nil, badURI
	}
	field := func(key string) string {
		data := v[key]
		if key == "allowInsecure" && string(data) == "true" {
			return "true"
		}
		var s string
		if json.Unmarshal(data, &s) == nil {
			return s
		}
		var num json.Number
		if json.Unmarshal(data, &num) == nil {
			return num.String()
		}
		return ""
	}
	q := url.Values{}
	for src, dst := range map[string]string{"net": "type", "type": "headerType", "host": "host", "path": "path", "tls": "security", "sni": "sni", "alpn": "alpn", "fp": "fp", "scy": "encryption", "aid": "aid", "allowInsecure": "allowInsecure", "serviceName": "serviceName"} {
		if val := field(src); val != "" {
			q.Set(dst, val)
		}
	}
	name, e := url.PathUnescape(frag)
	if e != nil {
		return nil, badURI
	}
	return &url.URL{Scheme: "vmess", User: url.User(field("id")), Host: net.JoinHostPort(strings.Trim(field("add"), "[]"), field("port")), RawQuery: q.Encode(), Fragment: valueOr(name, field("ps"))}, nil
}
