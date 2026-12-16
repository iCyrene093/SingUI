package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

type factor struct {
	Key, Recovery string
	Last          int64
}
type grant struct {
	ID, Name, Scope, Pin string
	Enabled              bool
	Until                int64
}
type token struct {
	Grant  grant
	Digest string
}
type security struct {
	Factor       factor
	Tokens       []token
	Pending      factor
	PendingUntil time.Time
}

func hashText(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func otp(key string, counter int64) string {
	raw, e := base32.StdEncoding.DecodeString(key)
	if e != nil || len(raw) != 20 {
		return ""
	}
	m := hmac.New(sha1.New, raw)
	m.Write(binary.BigEndian.AppendUint64(nil, uint64(counter)))
	sum := m.Sum(nil)
	index := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[index:index+4])&0x7fffffff)%1000000)
}
func (f *factor) accept(code string, t time.Time) bool {
	if f.Recovery != "" && hmac.Equal([]byte(hashText(code)), []byte(f.Recovery)) {
		f.Recovery = ""
		return true
	}
	if len(code) != 6 {
		return false
	}
	for i := t.Unix()/30 - 1; i <= t.Unix()/30+1; i++ {
		if i > f.Last && hmac.Equal([]byte(otp(f.Key, i)), []byte(code)) {
			f.Last = i
			return true
		}
	}
	return false
}
func (p *Panel) secondFactor(w http.ResponseWriter, action, code string) bool {
	now := time.Now()
	if action == "enroll" {
		if p.Factor.Key != "" {
			http.Error(w, "已启用两步验证", 400)
			return false
		}
		raw := make([]byte, 20)
		rand.Read(raw)
		recovery := secret(18)
		p.Pending = factor{Key: base32.StdEncoding.EncodeToString(raw), Recovery: hashText(recovery)}
		p.PendingUntil = now.Add(10 * time.Minute)
		send(w, Object{"Key": p.Pending.Key, "Recovery": recovery})
		return false
	}
	if action == "disable-otp" && p.Factor.Key == "" {
		http.Error(w, "尚未启用两步验证", 400)
		return false
	}
	f := p.Factor
	if action == "enable-otp" {
		if f.Key != "" || !now.Before(p.PendingUntil) || len(code) != 6 {
			http.Error(w, "请重新获取密钥，输入六位动态验证码", 400)
			return false
		}
		f = p.Pending
	}
	if f.Key == "" {
		return true
	}
	if action == "login" && code == "" {
		send(w, Object{"RequiresOTP": true})
		return false
	}
	if !f.accept(strings.TrimSpace(code), now) {
		http.Error(w, "验证码错误或已使用", 400)
		return false
	}
	if action == "disable-otp" {
		f = factor{}
	}
	if err := p.saveValue("factor", f); err != nil {
		http.Error(w, "验证状态保存失败", 500)
		return false
	}
	p.Factor = f
	if action == "enable-otp" || action == "disable-otp" {
		p.Pending = factor{}
		p.PendingUntil = time.Time{}
		clear(p.sessions)
	}
	return true
}
func (p *Panel) grants() []grant {
	result := []grant{}
	for _, t := range p.Tokens {
		result = append(result, t.Grant)
	}
	return result
}
func (p *Panel) tokenChange(w http.ResponseWriter, f grant, op string) error {
	next := slices.Clone(p.Tokens)
	key := ""
	if op == "create" {
		if len(next) >= 100 || strings.TrimSpace(f.Name) == "" || len(f.Name) > 80 || !slices.Contains([]string{"monitor", "operate", "config"}, f.Scope) || f.Until != 0 && (f.Until <= time.Now().Unix() || f.Until > time.Now().Add(366*24*time.Hour).Unix()) {
			return errors.New("请检查名称、权限和有效期")
		}
		f.Pin = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(f.Pin), ":", ""))
		if f.Pin != "" {
			if b, err := hex.DecodeString(f.Pin); err != nil || len(b) != 32 {
				return errors.New("客户端证书 SHA-256 指纹无效")
			}
		}
		key = "sui_" + secret(32)
		f.ID = secret(12)
		f.Enabled = true
		next = append(next, token{f, hashText(key)})
	} else {
		idx := slices.IndexFunc(next, func(v token) bool { return v.Grant.ID == f.ID })
		if idx < 0 {
			return errors.New("令牌不存在")
		}
		switch op {
		case "remove":
			next = slices.Delete(next, idx, idx+1)
		case "toggle":
			next[idx].Grant.Enabled = f.Enabled
		default:
			return errors.New("未知操作")
		}
	}
	if err := p.saveValue("tokens", next); err != nil {
		return err
	}
	p.Tokens = next
	send(w, Object{"Key": key, "Tokens": p.grants()})
	return nil
}

// Keep delegated workspaces and API tokens on the same explicit allowlist.
// Account, database, other nodes and notification settings require a local session.
func nodePermission(method, action string) string {
	switch method {
	case "GET":
		switch action {
		case "summary", "health", "schema", "panel-check", "panel-update":
			return "monitor"
		case "state", "config", "logs", "activity", "metrics", "inbound-defaults", "defaults", "share", "user-targets":
			return "config"
		}
	case "POST":
		switch action {
		case "restart", "restart-panel", "reset", "running":
			return "operate"
		case "panel-update", "apply", "parse-links", "device", "clear-ips", "balance", "route-test", "import-native", "source", "clear", "create-user":
			return "config"
		}
	}
	return ""
}

// The installer owns this file. Only the digest is stored, outside the
// database, so restoring a backup cannot re-enable a previous management key.
func readNodeKey(path string) (token, error) {
	var data struct {
		Digest string
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return token{}, err
	}
	if json.Unmarshal(raw, &data) != nil || (data.Digest != "" && len(data.Digest) != 64) {
		return token{}, errors.New("子节点密钥记录无效")
	}
	if data.Digest == "" {
		return token{}, nil // Explicitly revoked. Subscriptions continue serving.
	}
	if _, err := hex.DecodeString(data.Digest); err != nil {
		return token{}, errors.New("子节点密钥摘要无效")
	}
	return token{Grant: grant{ID: "client-only", Name: "远程管理", Scope: "config", Enabled: true}, Digest: data.Digest}, nil
}

func (p *Panel) requestGrant(r *http.Request) grant {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || p.demo {
		return grant{}
	}
	digest := hashText(key)
	if p.clientKeyFile != "" {
		// An atomic local key change takes effect on the next API request,
		// without a panel restart or interruption of existing proxy sessions.
		t, err := readNodeKey(p.clientKeyFile)
		if err != nil || !t.Grant.Enabled || !hmac.Equal([]byte(digest), []byte(t.Digest)) {
			return grant{}
		}
		return t.Grant
	}
	for _, t := range p.Tokens {
		g := t.Grant
		if !g.Enabled || (g.Until != 0 && g.Until <= time.Now().Unix()) || !hmac.Equal([]byte(digest), []byte(t.Digest)) {
			continue
		}
		if g.Pin != "" && (r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || hashText(string(r.TLS.PeerCertificates[0].Raw)) != g.Pin) {
			return grant{}
		}
		return g
	}
	return grant{}
}

func (p *Panel) authorized(r *http.Request, action string) bool {
	if r.Header.Get("Authorization") == "" {
		return p.clientKeyFile == "" && p.auth(r)
	}
	scope := p.requestGrant(r).Scope
	if scope == "" {
		return false
	}
	if action == "mcp" && r.Method == "POST" {
		return true
	}
	switch nodePermission(r.Method, action) {
	case "monitor":
		return true
	case "operate":
		return scope == "operate" || scope == "config"
	case "config":
		return scope == "config"
	}
	return false
}

const panelVersion = "0.2.4alpha"

func (p *Panel) nodeSummary(r *http.Request, hours int64) Object {
	g := p.requestGrant(r)
	data := Object{"Started": p.started, "CoreVersion": p.version, "Users": len(p.cfg.Users), "Metric": p.metric}
	if r.URL.Query().Get("compact") != "1" {
		data = p.summaryData(hours)
	}
	data["PanelVersion"], data["Scope"], data["Until"] = panelVersion, g.Scope, g.Until
	data["Sample"], data["InboundCount"] = p.sample(), len(p.cfg.Inbounds)
	return data
}

func (p *Panel) summaryData(hours int64) Object {
	list := []Object{}
	for _, i := range p.cfg.Inbounds {
		list = append(list, Object{"Name": i.Name, "Type": i.Type, "Port": i.Port, "Enabled": i.Enabled, "Used": p.usage[i.ID], "Live": p.meter(i.ID).live.Load()})
	}
	return Object{"Name": p.cfg.Name, "Started": p.started, "CoreVersion": p.version, "Metric": p.metric, "Series": p.history(hours), "Inbounds": list, "Users": len(p.cfg.Users), "Report": p.summary()}
}

// Serve a stateless, read-only subset of the MCP Streamable HTTP transport.
func (p *Panel) mcp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		JSONRPC, Method string
		ID              json.RawMessage
		Params          struct{ Name string }
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.JSONRPC != "2.0" {
		http.Error(w, "Invalid JSON-RPC", 400)
		return
	}
	if len(in.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result := Object{"id": in.ID, "jsonrpc": "2.0"}
	switch in.Method {
	case "initialize":
		result["result"] = Object{"protocolVersion": "2025-06-18", "capabilities": Object{"tools": Object{}}, "serverInfo": Object{"name": "SingUI", "version": panelVersion}}
	case "ping":
		result["result"] = Object{}
	case "tools/list":
		result["result"] = Object{"tools": []Object{{"name": "status", "description": "Current sing-box service health and managed inbound usage", "inputSchema": Object{"type": "object", "properties": Object{}}, "annotations": Object{"readOnlyHint": true}}}}
	case "tools/call":
		if in.Params.Name != "status" {
			result["error"] = Object{"code": -32602, "message": "Unknown tool"}
			break
		}
		data := p.summaryData(1)
		delete(data, "Series")
		raw, _ := json.Marshal(data)
		result["result"] = Object{"content": []Object{{"type": "text", "text": string(raw)}}}
	default:
		result["error"] = Object{"code": -32601, "message": "Method not found"}
	}
	send(w, result)
}
func apiSpec() Object {
	paths := Object{}
	for _, v := range []string{"GET panel-check", "GET panel-update", "POST panel-update", "GET summary", "GET health", "GET config", "GET state", "GET logs", "GET activity", "GET metrics", "GET defaults", "GET share", "GET user-targets", "POST create-user", "GET inbound-defaults", "POST balance", "POST route-test", "POST import-native", "POST source", "POST clear", "POST reset", "POST restart", "POST restart-panel", "POST running", "POST apply", "POST parse-links", "POST device", "POST clear-ips", "POST mcp"} {
		m, name, _ := strings.Cut(v, " ")
		op := Object{"operationId": name, "responses": Object{"200": Object{"description": "OK"}, "401": Object{"description": "Authorization required"}}}
		if name == "panel-update" && m == "GET" {
			op["operationId"] = "panel-update-status"
		}
		if m == "POST" {
			op["requestBody"] = Object{"content": Object{"application/json": Object{"schema": Object{"type": "object"}}}}
			if name != "mcp" {
				op["parameters"] = []Object{{"in": "header", "name": "X-SingUI", "required": true, "schema": Object{"type": "string", "enum": []string{"1"}}}}
			}
		}
		path := "/api/" + name
		if paths[path] == nil {
			paths[path] = Object{}
		}
		paths[path].(Object)[strings.ToLower(m)] = op
	}
	return Object{"openapi": "3.1.0", "info": Object{"title": "SingUI", "version": panelVersion}, "servers": []Object{{"url": ".."}}, "paths": paths, "components": Object{"securitySchemes": Object{"apiToken": Object{"type": "http", "scheme": "bearer"}}}, "security": []Object{{"apiToken": []string{}}}}
}
