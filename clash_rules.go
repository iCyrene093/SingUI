package main

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Mihomo creates these proxies before reading the subscription. Keep other
// aliases unchanged, including those that already use our display suffix.
func clashProxyNames(tags []string) []string {
	used := make(map[string]bool, len(tags))
	for _, name := range tags {
		used[name] = true
	}
	names := slices.Clone(tags)
	for i, name := range tags {
		switch name {
		case "DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE", "GLOBAL":
			alias := name + " (SingUI)"
			for n := 2; used[alias]; n++ {
				alias = fmt.Sprintf("%s (SingUI %d)", name, n)
			}
			names[i] = alias
			used[alias] = true
		}
	}
	return names
}

// Policies use PROXY as a placeholder. Each subscriber can have a different
// generated proxy group name, depending on which nodes they can see.
type ClashConfig struct {
	Rules []ClashRule
	Final string
}

type ClashRule struct {
	Type, Value, Policy string
	Options             string         `json:",omitempty"`
	Provider            *ClashProvider `json:",omitempty"`
}

type ClashProvider struct {
	URL, Behavior, Format string
	Interval              int
}

func clashPolicy(s string) bool {
	return s == "PROXY" || s == "DIRECT" || s == "REJECT"
}

func (c *ClashConfig) validate() error {
	if c == nil {
		return nil
	}
	if len(c.Rules) > 20000 || !clashPolicy(c.Final) {
		return errors.New("请检查 Clash 默认策略，规则不能超过 20000 条")
	}
	providers := make(map[string]ClashProvider)
	for i, r := range c.Rules {
		if err := r.validate(); err != nil {
			return fmt.Errorf("Clash 第 %d 条规则无效，%w", i+1, err)
		}
		if r.Provider != nil {
			if p, exists := providers[r.Value]; exists && p != *r.Provider {
				return fmt.Errorf("Clash 第 %d 条规则集与已有的同名规则集配置不同", i+1)
			}
			providers[r.Value] = *r.Provider
		}
	}
	if len(providers) > 128 {
		return errors.New("Clash 规则集不能超过 128 个")
	}
	return nil
}

func (r ClashRule) validate() error {
	v := r.Value
	if !clashPolicy(r.Policy) || v == "" || v != strings.TrimSpace(v) || len(v) > 2048 || strings.Contains(v, ",") || strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return errors.New("请检查匹配内容和策略")
	}
	if !slices.Contains([]string{"", "no-resolve", "src", "src,no-resolve", "no-resolve,src"}, r.Options) {
		return errors.New("仅支持 no-resolve 和 src 参数")
	}
	if r.Type == "RULE-SET" {
		p := r.Provider
		if p == nil || len(v) > 256 || !slices.Contains([]string{"domain", "ipcidr", "classical"}, p.Behavior) ||
			!slices.Contains([]string{"yaml", "text", "mrs"}, p.Format) || p.Format == "mrs" && p.Behavior == "classical" || p.Interval < 1 || p.Interval > 31536000 {
			return errors.New("请检查规则集的名称、类型、格式和刷新周期")
		}
		u, err := url.Parse(p.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(p.URL, "\\#") || len(p.URL) > 4096 || strings.IndexFunc(p.URL, unicode.IsSpace) >= 0 {
			return errors.New("规则集需要不含账号密码的 HTTPS 地址")
		}
		if u.Port() != "" {
			if port, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
				return errors.New("规则集地址的端口无效")
			}
		}
		return nil
	}
	if r.Provider != nil {
		return errors.New("只有 RULE-SET 可以引用规则集")
	}
	switch r.Type {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-WILDCARD", "GEOSITE", "GEOIP", "SRC-GEOIP", "PROCESS-NAME", "PROCESS-PATH", "PROCESS-NAME-WILDCARD", "PROCESS-PATH-WILDCARD", "IN-NAME", "IN-TYPE":
	case "IP-CIDR", "IP-CIDR6", "SRC-IP-CIDR":
		p, err := netip.ParsePrefix(v)
		if err != nil || r.Type == "IP-CIDR6" && !p.Addr().Is6() {
			return errors.New("请使用有效的 IP 网段")
		}
	case "IP-ASN", "SRC-IP-ASN":
		if _, err := strconv.ParseUint(v, 10, 32); err != nil {
			return errors.New("请检查 ASN")
		}
	case "DST-PORT", "SRC-PORT", "IN-PORT", "UID":
		for _, part := range strings.Split(v, "/") {
			lo, hi, ok := strings.Cut(part, "-")
			bits := 16
			if r.Type == "UID" {
				bits = 32
			}
			n, e := strconv.ParseUint(lo, 10, bits)
			m, f := strconv.ParseUint(hi, 10, bits)
			if e != nil || ok && (f != nil || m < n) {
				return errors.New("请检查端口或 UID 范围")
			}
		}
	case "NETWORK":
		if !strings.EqualFold(v, "tcp") && !strings.EqualFold(v, "udp") {
			return errors.New("网络类型应为 TCP 或 UDP")
		}
	default:
		return errors.New("不支持该匹配类型")
	}
	return nil
}

func (c *ClashConfig) render(profile Object, group string) {
	policy := func(s string) string {
		if s == "PROXY" {
			return group
		}
		return s
	}
	var rules []string
	providers := Object{}
	final := group
	if c != nil {
		final = policy(c.Final)
		for _, r := range c.Rules {
			if p := r.Provider; p != nil {
				// Never reuse a path, headers or other client settings from an imported profile.
				cache := hashText(r.Value + "\n" + p.URL + "\n" + p.Behavior + "\n" + p.Format)[:24]
				providers[r.Value] = Object{"type": "http", "behavior": p.Behavior, "url": p.URL,
					"path": "./ruleset/singui-" + cache + "." + p.Format, "format": p.Format, "interval": p.Interval}
			}
			line := r.Type + "," + r.Value + "," + policy(r.Policy)
			if r.Options != "" {
				line += "," + r.Options
			}
			rules = append(rules, line)
		}
	}
	if len(providers) > 0 {
		profile["rule-providers"] = providers
	}
	profile["rules"] = append(rules, "MATCH,"+final)
}
