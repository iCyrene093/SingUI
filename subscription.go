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
		if typ == "http" && security == "tls" {
			typ = "https"
		}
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
	q := r.URL.Query()
	token, id := r.PathValue("token"), q.Get("id")
	for _, u := range p.cfg.Users {
		if (preview && u.ID != id) || (!preview && u.Token != token) {
			continue
		}
		used, uploaded := p.usage[u.ID], p.uploaded[u.ID]
		if !u.allowed(used) {
			break
		}
		if strings.HasSuffix(r.URL.Path, "/hwid-status") {
			p.acceptDevice(w, r, u)
			return
		}
		f := q.Get("format")
		if f == "" || f == "auto" {
			ua := strings.ToLower(r.UserAgent())
			switch {
			case strings.Contains(ua, "clash") || strings.Contains(ua, "mihomo"):
				f = "clash"
			case strings.Contains(ua, "v2ray") || strings.Contains(ua, "shadowrocket") || strings.Contains(ua, "happ/"):
				f = "base64"
			}
		}
		raw := f == "raw" || f == "base64"
		c := p.cfg
		entries := c.subscriptionEntries(u)
		if len(entries) == 0 {
			available := len(u.Links) != 0
			if !raw {
				available = slices.ContainsFunc(u.attached, func(v externalLink) bool { return v.err == nil })
			}
			if !available {
				break
			}
		}
		if !preview && !p.acceptDevice(w, r, u) {
			return
		}
		// Configurations are replaced atomically. Everything read below belongs
		// to this snapshot; do not hold the panel lock while encoding profiles.
		p.Unlock()
		defer p.Lock()
		var outs []Object
		var links, tags []string
		for _, i := range entries {
			a := i.outbound(u, c.Host)
			if raw {
				links = append(links, uri(a))
				continue
			}
			if f == "clash" {
				a = clashNode(a)
			}
			outs = append(outs, a)
			tags = append(tags, i.Name)
		}
		if raw {
			links = append(links, u.Links...)
		} else if len(u.attached) > 0 {
			var skipped int
			outs, tags, skipped = appendExternal(outs, tags, u.attached, f == "clash")
			if skipped > 0 {
				w.Header().Set("X-SingUI-Skipped-Links", strconv.Itoa(skipped))
			}
		}
		info := fmt.Sprintf("upload=%d; download=%d; total=%d", uploaded, used-uploaded, int64(u.Quota*(1<<30)))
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
		s := c.Subscription
		if s.Title != "" {
			w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(s.Title)))
		}
		if s.Interval > 0 {
			w.Header().Set("Profile-Update-Interval", strconv.Itoa(s.Interval))
		}
		if raw {
			data := strings.Join(links, "\n")
			if f == "base64" {
				data = base64.StdEncoding.EncodeToString([]byte(data))
			}
			fmt.Fprint(w, data)
			return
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
		default:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(Object{"outbounds": append([]Object{group}, outs...), "route": Object{"final": tag}})
		}
		return
	}
	http.NotFound(w, r)
}

// Preserve the configured order of aliases first and original listeners
// second. Only index the enabled listeners bound to this subscriber.
func (c Config) subscriptionEntries(u User) []Inbound {
	bound := make(map[string]Inbound, len(u.Inbounds))
	for _, id := range u.Inbounds {
		bound[id] = Inbound{}
	}
	var originals, entries []Inbound
	for _, i := range c.Inbounds {
		if _, ok := bound[i.ID]; ok && i.Enabled && i.Type != "direct" {
			bound[i.ID] = i
			originals = append(originals, i)
		}
	}
	for _, h := range c.Hosts {
		i := bound[h.Inbound]
		if !i.Enabled || !h.Enabled || h.Group != "" && !slices.Contains(u.Groups, h.Group) {
			continue
		}
		i.Name, i.Host = h.Name, h.Address
		if h.Port != 0 {
			i.Port = h.Port
		}
		if h.SNI != "" {
			i.SNI = h.SNI
		}
		entries = append(entries, i)
	}
	if len(entries) == 0 {
		return originals
	}
	return append(entries, originals...)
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
			if _, tls := o["tls"]; tls {
				n["network"] = "h2"
				n["h2-opts"] = Object{"path": t["path"]}
			} else {
				n["http-opts"] = Object{"path": []any{t["path"]}}
			}
		}
	}
	return n
}
