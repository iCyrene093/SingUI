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
		if ssKeySize(str(a, "method")) != 0 {
			// SIP002 requires plain, percent-encoded userinfo for AEAD-2022.
			authority := str(a, "method") + ":" + url.QueryEscape(str(a, "password")) + "@" + net.JoinHostPort(host, port)
			return (&url.URL{Scheme: "ss", Opaque: "//" + authority, Fragment: str(a, "tag")}).String()
		}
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
	p.writeSubscription(w, r, false)
}
func (p *Panel) writeSubscription(w http.ResponseWriter, r *http.Request, preview bool) {
	for _, u := range p.cfg.Users {
		if !u.allowed(p.usage[u.ID]) || (preview && u.ID != r.URL.Query().Get("id")) || (!preview && u.Token != r.PathValue("token")) {
			continue
		}
		var outs []Object
		var links, tags []string
		var entries []Inbound
		for _, h := range p.cfg.Hosts {
			if !h.Enabled || h.Group != "" && !slices.Contains(u.Groups, h.Group) {
				continue
			}
			for _, i := range p.cfg.Inbounds {
				if i.ID == h.Inbound {
					i.Name = h.Name
					i.Host = h.Address
					if h.Port != 0 {
						i.Port = h.Port
					}
					if h.SNI != "" {
						i.SNI = h.SNI
					}
					entries = append(entries, i)
					break
				}
			}
		}
		entries = append(entries, p.cfg.Inbounds...)
		for _, i := range entries {
			if i.Enabled && slices.Contains(u.Inbounds, i.ID) {
				a := i.outbound(u, p.cfg.Host)
				outs = append(outs, a)
				links = append(links, uri(a))
				tags = append(tags, i.Name)
			}
		}
		links = append(links, u.Links...)
		status := strings.HasSuffix(r.URL.Path, "/hwid-status")
		if status {
			p.acceptDevice(w, r, u)
			return
		}
		f := r.URL.Query().Get("format")
		if f == "" || f == "auto" {
			ua := strings.ToLower(r.UserAgent())
			switch {
			case strings.Contains(ua, "clash") || strings.Contains(ua, "mihomo"):
				f = "clash"
			case strings.Contains(ua, "v2ray") || strings.Contains(ua, "shadowrocket") || strings.Contains(ua, "happ/"):
				f = "base64"
			}
		}
		if f == "raw" || f == "base64" {
			if len(links) == 0 {
				break
			}
		} else {
			if f == "clash" {
				for i, out := range outs {
					outs[i] = clashNode(out)
				}
			}
			if len(u.attached) > 0 {
				var skipped int
				outs, tags, skipped = appendExternal(outs, tags, u.attached, f == "clash")
				if skipped > 0 {
					w.Header().Set("X-SingUI-Skipped-Links", strconv.Itoa(skipped))
				}
			}
			if len(outs) == 0 {
				break
			}
		}
		if !preview && !p.acceptDevice(w, r, u) {
			return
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
		s := p.cfg.Subscription
		if s.Title != "" {
			w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(s.Title)))
		}
		if s.Interval > 0 {
			w.Header().Set("Profile-Update-Interval", strconv.Itoa(s.Interval))
		}
		group := Object{"type": "selector", "tag": tag, "outbounds": tags}
		clashGroup := Object{"name": tag, "type": "select", "proxies": tags}
		if s.Mode == "urltest" {
			addr := s.URL
			if addr == "" {
				addr = "https://www.gstatic.com/generate_204"
			}
			group["type"] = "urltest"
			group["url"] = addr
			clashGroup["type"] = "url-test"
			clashGroup["url"] = addr
			clashGroup["interval"] = 300
		}
		switch f {
		case "clash":
			names := clashProxyNames(tags)
			for i, proxy := range outs {
				proxy["name"] = names[i]
			}
			clashGroup["proxies"] = names
			w.Header().Set("Content-Type", "application/yaml")
			// JSON is a YAML 1.2 subset.
			profile := Object{"proxies": outs, "proxy-groups": []Object{clashGroup}}
			s.Clash.render(profile, tag)
			json.NewEncoder(w).Encode(profile)
		case "raw":
			fmt.Fprint(w, strings.Join(links, "\n"))
		case "base64":
			fmt.Fprint(w, base64.StdEncoding.EncodeToString([]byte(strings.Join(links, "\n"))))
		default:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(Object{"outbounds": append([]Object{group}, outs...), "route": Object{"final": tag}})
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
