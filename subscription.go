package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

func uri(a Object) string {
	typ := a["type"].(string)
	host := a["server"].(string)
	port := fmt.Sprint(a["server_port"])
	cred := url.User(fmt.Sprint(a["password"]))
	q := url.Values{}
	security, transport, path, sni := "none", "tcp", "", ""
	if tls, ok := a["tls"].(Object); ok {
		security = "tls"
		sni = fmt.Sprint(tls["server_name"])
		q.Set("sni", sni)
		if r, ok := tls["reality"].(Object); ok {
			security = "reality"
			q.Set("fp", "chrome")
			q.Set("pbk", fmt.Sprint(r["public_key"]))
			q.Set("sid", fmt.Sprint(r["short_id"]))
		}
	}
	if t, ok := a["transport"].(Object); ok {
		transport = fmt.Sprint(t["type"])
		if transport == "grpc" {
			path = fmt.Sprint(t["service_name"])
			q.Set("serviceName", path)
		} else {
			path = fmt.Sprint(t["path"])
			q.Set("path", path)
		}
	}
	switch typ {
	case "vless", "trojan":
		q.Set("type", transport)
		q.Set("security", security)
		if typ == "vless" {
			cred = url.User(a["uuid"].(string))
			q.Set("encryption", "none")
			if flow, ok := a["flow"].(string); ok {
				q.Set("flow", flow)
			}
		}
	case "tuic":
		cred = url.UserPassword(a["uuid"].(string), a["password"].(string))
	case "http", "socks":
		cred = url.UserPassword(a["username"].(string), a["password"].(string))
	case "shadowsocks":
		typ = "ss"
		cred = url.User(base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprint(a["method"], ":", a["password"]))))
	case "vmess":
		if security == "none" {
			security = ""
		}
		data, _ := json.Marshal(Object{"v": "2", "ps": a["tag"], "add": host, "port": port, "id": a["uuid"], "aid": "0", "net": transport, "type": "none", "path": path, "tls": security, "sni": sni})
		return "vmess://" + base64.StdEncoding.EncodeToString(data)
	}
	return (&url.URL{Scheme: typ, User: cred, Host: net.JoinHostPort(host, port), RawQuery: q.Encode(), Fragment: a["tag"].(string)}).String()
}
func (p *Panel) sub(w http.ResponseWriter, r *http.Request) {
	p.Lock()
	defer p.Unlock()
	for _, u := range p.cfg.Users {
		if u.Token != r.PathValue("token") || !u.allowed(p.usage[u.ID]) {
			continue
		}
		var outs []Object
		var links, tags []string
		for _, i := range p.cfg.Inbounds {
			if i.Enabled && slices.Contains(u.Inbounds, i.ID) {
				a := i.outbound(u, p.cfg.Host)
				outs = append(outs, a)
				links = append(links, uri(a))
				tags = append(tags, i.Name)
			}
		}
		if len(outs) == 0 {
			break
		}
		info := fmt.Sprintf("upload=%d; download=%d; total=%d", p.uploaded[u.ID], p.usage[u.ID]-p.uploaded[u.ID], int64(u.Quota*(1<<30)))
		if u.Expiry != "" {
			d, _ := time.Parse("2006-01-02", u.Expiry)
			info += fmt.Sprintf("; expire=%d", d.Unix()+86400)
		}
		w.Header().Set("Subscription-Userinfo", info)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		tag := "SingUI"
		for slices.Contains(tags, tag) {
			tag += strconv.Itoa(len(tags))
		}
		switch r.URL.Query().Get("format") {
		case "clash":
			proxies := make([]Object, 0, len(outs))
			for _, out := range outs {
				proxies = append(proxies, clashNode(out))
			}
			w.Header().Set("Content-Type", "application/yaml")
			// JSON is a YAML 1.2 subset.
			json.NewEncoder(w).Encode(Object{"proxies": proxies, "proxy-groups": []Object{{"name": tag, "type": "select", "proxies": tags}}, "rules": []string{"MATCH," + tag}})
		case "raw":
			fmt.Fprint(w, strings.Join(links, "\n"))
		case "base64":
			fmt.Fprint(w, base64.StdEncoding.EncodeToString([]byte(strings.Join(links, "\n"))))
		default:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(Object{"outbounds": append([]Object{{"type": "selector", "tag": tag, "outbounds": tags}}, outs...), "route": Object{"final": tag}})
		}
		return
	}
	http.NotFound(w, r)
}

func clashNode(o Object) Object {
	n := Object{"name": o["tag"], "type": o["type"], "server": o["server"], "port": o["server_port"]}
	for _, k := range []string{"uuid", "username", "password", "flow"} {
		if v, ok := o[k]; ok {
			n[k] = v
		}
	}
	switch o["type"] {
	case "socks":
		n["type"] = "socks5"
	case "shadowsocks":
		n["type"] = "ss"
		n["cipher"] = o["method"]
	case "vmess":
		n["cipher"] = "auto"
		n["alterId"] = 0
	}
	if tls, ok := o["tls"].(Object); ok {
		n["tls"] = true
		if o["type"] == "vless" || o["type"] == "vmess" {
			n["servername"] = tls["server_name"]
		} else {
			n["sni"] = tls["server_name"]
		}
		if r, ok := tls["reality"].(Object); ok {
			n["client-fingerprint"] = "chrome"
			n["reality-opts"] = Object{"public-key": r["public_key"], "short-id": r["short_id"]}
		}
	}
	if t, ok := o["transport"].(Object); ok {
		n["network"] = t["type"]
		switch t["type"] {
		case "grpc":
			n["grpc-opts"] = Object{"grpc-service-name": t["service_name"]}
		case "ws", "httpupgrade":
			n["network"] = "ws"
			n["ws-opts"] = Object{"path": t["path"], "v2ray-http-upgrade": t["type"] == "httpupgrade"}
		case "http":
			n["http-opts"] = Object{"path": []any{t["path"]}}
		}
	}
	return n
}
