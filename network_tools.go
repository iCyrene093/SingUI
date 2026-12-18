package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	N "github.com/sagernet/sing/common/network"
)

type routeInput struct{ Domain, IP, Source, User, Inbound, Protocol, Network string }

// Use identical list semantics for the preview and the generated rules.
// A repetition range or a character class in a regular expression can
// contain commas that are not item separators.
func (r Rule) values() []string {
	if r.Field != "domain_regex" {
		parts := strings.Split(r.Value, ",")
		if r.Field != "auth_user" && r.Field != "rule_set" {
			for j := range parts {
				parts[j] = strings.TrimSpace(parts[j])
			}
		}
		return parts
	}
	var parts []string
	start := 0
	var escaped, class, repeat bool
	for i, ch := range r.Value {
		switch {
		case escaped:
			escaped = false
		case ch == '\\':
			escaped = true
		case class:
			class = ch != ']'
		case ch == '[':
			class = true
		case ch == '{':
			repeat = true
		case ch == '}':
			repeat = false
		case ch == ',' && !repeat:
			parts = append(parts, strings.TrimSpace(r.Value[start:i]))
			start = i + 1
		}
	}
	return append(parts, strings.TrimSpace(r.Value[start:]))
}

// Preview the panel's ordered rules locally. Never try to infer the result
// of a native rule or external rule set from partial inputs.
func (c Config) routePreview(t routeInput) Object {
	unknown := c.Native != nil && len(c.Native.Rules) > 0
	result := func(i int, tag string) Object { return Object{"Index": i, "Target": tag, "Partial": unknown} }
	domain := strings.ToLower(strings.TrimSuffix(t.Domain, "."))
	for idx, r := range c.Rules {
		if !r.Enabled {
			continue
		}
		for _, v := range r.values() {
			yes := false
			switch r.Field {
			case "domain":
				yes = domain == strings.ToLower(v)
			case "domain_suffix":
				v = strings.ToLower(v)
				yes = domain == v || strings.HasSuffix(domain, "."+strings.TrimPrefix(v, "."))
			case "domain_keyword":
				yes = strings.Contains(domain, strings.ToLower(v))
			case "domain_regex":
				if domain != "" {
					yes, _ = regexp.MatchString(v, domain)
				}
			case "network":
				yes = t.Network == v
			case "protocol":
				yes = t.Protocol == v
			case "inbound":
				yes = t.Inbound == v
			case "auth_user":
				yes = t.User == v
			case "ip_cidr", "source_ip_cidr":
				ip := net.ParseIP(t.IP)
				if r.Field == "source_ip_cidr" {
					ip = net.ParseIP(t.Source)
				}
				if _, n, e := net.ParseCIDR(v); e == nil {
					yes = n.Contains(ip)
				} else {
					yes = ip != nil && ip.Equal(net.ParseIP(v))
				}
			case "ip_is_private":
				ip, err := netip.ParseAddr(t.IP)
				yes = err == nil && !N.IsPublicAddr(ip.Unmap())
			default:
				unknown = true
			}
			if yes {
				return result(idx+1, r.Target)
			}
		}
	}
	return result(0, c.Final)
}
func (p *Panel) preview(w http.ResponseWriter, r *http.Request, action string) error {
	if action == "route-test" {
		var t routeInput
		if decode(r, &t) != nil {
			return errors.New("路由条件无效")
		}
		cfg := p.cfg
		p.Unlock()
		defer p.Lock()
		send(w, cfg.routePreview(t))
		return nil
	}
	var raw Object
	if decode(r, &raw) != nil || len(raw) == 0 {
		return errors.New("请输入 sing-box JSON 配置")
	}
	if _, ok := raw["Version"]; ok {
		return errors.New("请在面板设置中恢复 SingUI 备份")
	}
	cfg := p.cfg
	p.Unlock()
	defer p.Lock()
	c, e := importNative(raw, cfg.Host)
	if e != nil {
		return e
	}
	c.Version = cfg.Version
	c.Name = cfg.Name
	c.BaseURL = cfg.BaseURL
	c.Running = cfg.Running
	send(w, c)
	return nil
}

type Source struct {
	Name, URL string
	Tags      []string
}

func sourceURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.User == nil && u.Hostname() != "" && validURLPort(u) && (u.Port() == "" || u.Port() == "443") && u.Fragment == ""
}

// Fetch a single explicitly configured subscription. Resolve the host in the dialer
// and connect to the checked address. Never send panel cookies or follow redirects.
func (p *Panel) readSource(w http.ResponseWriter, r *http.Request) error {
	var f struct{ URL string }
	if p.demo || decode(r, &f) != nil || !sourceURL(f.URL) {
		return errors.New("请使用 HTTPS 订阅地址，演示模式不支持远程订阅")
	}
	p.Unlock()
	defer p.Lock()
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(addr)
		if e != nil {
			return nil, e
		}
		ips, e := net.DefaultResolver.LookupIPAddr(ctx, host)
		if e != nil {
			return nil, e
		}
		for _, v := range ips {
			ip := v.IP
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || v.Zone != "" {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
				continue
			}
			d := net.Dialer{Timeout: 4 * time.Second}
			conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		return nil, errors.New("地址不可用")
	}}
	client := http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(r.Context(), "GET", f.URL, nil)
	if e != nil {
		return errors.New("订阅地址无效")
	}
	req.Header.Set("User-Agent", "sing-box/SingUI")
	res, e := client.Do(req)
	if e != nil {
		return errors.New("无法下载订阅")
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if res.StatusCode != 200 || e != nil || len(raw) > 2<<20 || !json.Valid(raw) {
		return errors.New("订阅必须是 2 MiB 以内的 sing-box JSON")
	}
	var src struct{ Outbounds []Object }
	if json.Unmarshal(raw, &src) != nil || len(src.Outbounds) == 0 {
		return errors.New("未找到 sing-box 出站")
	}
	send(w, src.Outbounds)
	return nil
}
