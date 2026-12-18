package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	sj "github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/common/json/badjson"
)

// Preserve options the form editor cannot represent. Native listeners never
// acquire panel-generated credentials or get silently dropped on an edit.
type NativeConfig struct {
	Extra, Route, Log, Direct Object
	DirectIndex               int
	Inbounds, Rules           []Object
	ImplicitDNS               bool
}

func readNative(paths []string) (Object, error) {
	var merged sj.RawMessage
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		part, err := sj.UnmarshalExtended[Object](data)
		if err != nil || part == nil {
			return nil, fmt.Errorf("配置 %s 不是有效的 sing-box JSON", path)
		}
		clean, err := sj.Marshal(part)
		if err != nil {
			return nil, err
		}
		merged, err = badjson.MergeJSON(context.Background(), clean, merged, false)
		if err != nil {
			return nil, fmt.Errorf("无法合并配置 %s", path)
		}
	}
	var raw Object
	if len(merged) == 0 || json.Unmarshal(merged, &raw) != nil {
		return nil, errors.New("没有可用的 sing-box 配置")
	}
	return raw, nil
}

// Retain the meaning of paths when the core moves into the panel's private working directory.
func nativePaths(v any, dir string) {
	switch o := v.(type) {
	case []any:
		for _, x := range o {
			nativePaths(x, dir)
		}
	case Object:
		for k, x := range o {
			if s, ok := x.(string); ok && s != "" && !filepath.IsAbs(s) &&
				(slices.Contains([]string{"key_path", "certificate_path", "private_key_path", "config_path"}, k) || k == "path" && o["type"] == "local" || k == "output" && s != "stdout" && s != "stderr") {
				o[k] = filepath.Join(dir, s)
			} else {
				nativePaths(x, dir)
			}
		}
	}
}

func takeNative(o Object, key string, dst any) error {
	if x, ok := o[key]; ok {
		raw, err := json.Marshal(x)
		if err != nil || json.Unmarshal(raw, dst) != nil {
			return fmt.Errorf("原配置字段 %s 格式无效", key)
		}
		delete(o, key)
	}
	return nil
}
func str(o Object, key string) string { s, _ := o[key].(string); return s }
func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// Reserve explicit tags before naming anonymous entries. Endpoints share
// the outbound namespace, and a later tag can already use our default name.
func assignImportTags(items []Object, prefix string, endpoints []any) error {
	used := make(map[string]bool, len(items)+len(endpoints))
	for _, v := range endpoints {
		e, _ := v.(Object)
		used[str(e, "tag")] = true
	}
	for _, item := range items {
		if item == nil {
			return errors.New("原配置包含空的 DNS 或出站条目")
		}
		tag, valid := item["tag"].(string)
		if !valid && item["tag"] != nil {
			return errors.New("DNS 和出站的 tag 必须为字符串")
		}
		if tag != "" {
			if used[tag] {
				return fmt.Errorf("原配置的 tag 重复 · %s", tag)
			}
			used[tag] = true
		}
	}
	for j, item := range items {
		if str(item, "tag") != "" {
			continue
		}
		base := fmt.Sprintf("import-%s-%d", prefix, j)
		tag := base
		for k := 1; used[tag]; k++ {
			tag = fmt.Sprintf("%s-%d", base, k)
		}
		item["tag"] = tag
		used[tag] = true
	}
	return nil
}

func importNative(raw Object, host string) (Config, error) {
	c := initial()
	if host != "" {
		c.Host = host
	}
	n := &NativeConfig{Extra: raw, Route: Object{}, Log: Object{}, Direct: Object{"type": "direct", "tag": "direct"}}
	c.Native = n
	var in, out []Object
	for key, dst := range map[string]any{"log": &n.Log, "route": &n.Route, "inbounds": &in, "outbounds": &out} {
		if err := takeNative(raw, key, dst); err != nil {
			return c, err
		}
	}
	if l := str(n.Log, "level"); l != "" {
		c.Level = l
	}
	if dns, ok := raw["dns"].(Object); ok {
		if ss, ok := dns["servers"].([]any); ok && len(ss) > 0 {
			servers := make([]Object, len(ss))
			for k, s := range ss {
				servers[k], _ = s.(Object)
			}
			if err := assignImportTags(servers, "dns", nil); err != nil {
				return c, err
			}
			if str(dns, "final") == "" {
				dns["final"] = servers[0]["tag"]
			}
			c.DNS = dns
			delete(raw, "dns")
		} else {
			// Keep DNS options even if the source uses the implicit system resolver.
			n.ImplicitDNS = true
			for k, v := range dns {
				if k != "servers" && k != "final" {
					c.DNS[k] = v
				}
			}
		}
	} else if _, ok := raw["dns"]; ok {
		return c, errors.New("DNS 配置格式无效")
	} else {
		n.ImplicitDNS = true
	}
	endpoints, _ := raw["endpoints"].([]any)
	if err := assignImportTags(out, "out", endpoints); err != nil {
		return c, err
	}
	for j, o := range out {
		if j == 0 {
			c.Final = str(o, "tag")
		}
		if o["tag"] == "direct" {
			if o["type"] != "direct" {
				return c, errors.New("原出站占用了面板保留标识 direct")
			}
			n.Direct = o
			n.DirectIndex = j
			continue
		}
		c.Outbounds = append(c.Outbounds, o)
	}
	if tag := str(n.Route, "final"); tag != "" {
		c.Final = tag
	}
	delete(n.Route, "final")
	if err := takeNative(n.Route, "rules", &n.Rules); err != nil {
		return c, err
	}
	for _, i := range in {
		if i == nil {
			return c, errors.New("入站配置格式无效")
		}
		if !c.importInbound(i) {
			n.Inbounds = append(n.Inbounds, i)
		}
	}
	// Manage a simple suffix of the rule list. All previous rules stay in
	// their original order, including complex logical and DNS actions.
	for len(n.Rules) > 0 {
		r, ok := c.importRule(n.Rules[len(n.Rules)-1])
		if !ok {
			break
		}
		c.Rules = append(c.Rules, r)
		n.Rules = n.Rules[:len(n.Rules)-1]
	}
	slices.Reverse(c.Rules)
	return c, c.prepare()
}

func (c Config) importRule(o Object) (Rule, bool) {
	a := maps.Clone(o)
	r := Rule{Target: str(a, "outbound"), Enabled: true}
	switch str(a, "action") {
	case "reject":
		if r.Target != "" {
			return r, false
		}
		r.Target = "reject"
	case "", "route":
		if r.Target == "" {
			return r, false
		}
	default:
		return r, false
	}
	delete(a, "action")
	delete(a, "outbound")
	if len(a) != 1 {
		return r, false
	}
	for k, v := range a {
		r.Field = k
		switch k {
		case "ip_is_private":
			r.Value = "true"
			return r, v == true
		case "domain", "domain_suffix", "domain_keyword", "ip_cidr", "source_ip_cidr", "network", "inbound":
		default:
			return r, false
		}
		switch s := v.(type) {
		case string:
			if strings.Contains(s, ",") {
				return r, false
			}
			r.Value = s
		case []any:
			var parts []string
			for _, x := range s {
				t, ok := x.(string)
				if !ok || strings.Contains(t, ",") {
					return r, false
				}
				parts = append(parts, t)
			}
			r.Value = strings.Join(parts, ",")
		}
	}
	return r, r.Value != "" && (r.Field != "inbound" || hasInbound(c.Inbounds, r.Value))
}

func (c *Config) importInbound(o Object) bool {
	port, _ := o["listen_port"].(float64)
	i := Inbound{ID: str(o, "tag"), Name: str(o, "tag"), Type: str(o, "type"), Listen: str(o, "listen"), Port: int(port), Method: str(o, "method"), Transport: "tcp", Security: "none", Enabled: true}
	if t, ok := o["transport"].(Object); ok {
		i.Transport = str(t, "type")
		i.Path = str(t, "path")
		if i.Transport == "grpc" {
			i.Path = str(t, "service_name")
		}
	}
	if t, ok := o["tls"].(Object); ok {
		i.Security = "tls"
		i.SNI = str(t, "server_name")
		i.Cert = str(t, "certificate_path")
		i.Key = str(t, "key_path")
		if r, ok := t["reality"].(Object); ok {
			i.Security = "reality"
			i.Private = str(r, "private_key")
			if ids, ok := r["short_id"].([]any); ok && len(ids) == 1 {
				i.ShortID, _ = ids[0].(string)
			}
		}
	}
	ssMulti := i.Type == "shadowsocks" && ssKeySize(i.Method) > 0 && !i.ssSingle()
	if ssMulti {
		i.SSKey = str(o, "password")
	}
	accounts, _ := o["users"].([]any)
	if i.Type == "direct" {
		i.Network = str(o, "network")
		if i.Network == "" {
			i.Network = "dual"
		}
		i.Destination = str(o, "override_address")
		n, _ := o["override_port"].(float64)
		i.DestinationPort = int(n)
	} else if len(accounts) == 0 {
		return false
	}
	candidate := *c
	candidate.Inbounds = append(slices.Clone(c.Inbounds), i)
	candidate.Users = slices.Clone(c.Users)
	byName := make(map[string]int, len(c.Users)+len(accounts))
	for idx, u := range c.Users {
		byName[u.Name] = idx
	}
	var users []Object
	for _, entry := range accounts {
		a, ok := entry.(Object)
		if !ok {
			return false
		}
		u := User{ID: secret(16), Name: str(a, "name"), UUID: str(a, "uuid"), Password: str(a, "password"), Inbounds: []string{i.ID}, Enabled: true}
		if ssMulti {
			u.SSKeys = map[string]string{i.ssKeyID(): u.Password}
			u.Password = ""
		}
		if u.Name == "" {
			u.Name = str(a, "username")
		}
		if str(a, "flow") == "xtls-rprx-vision" {
			i.Vision = true
		}
		if idx, found := byName[u.Name]; found {
			old := candidate.Users[idx]
			if slices.Contains(old.Inbounds, i.ID) || u.UUID != "" && old.UUID != u.UUID || u.Password != "" && old.Password != u.Password {
				return false
			}
			if ssMulti {
				old.SSKeys = maps.Clone(old.SSKeys)
				if old.SSKeys == nil {
					old.SSKeys = map[string]string{}
				}
				old.SSKeys[i.ssKeyID()] = u.SSKeys[i.ssKeyID()]
			}
			old.Inbounds = append(slices.Clone(old.Inbounds), i.ID)
			candidate.Users[idx] = old
		} else {
			byName[u.Name] = len(candidate.Users)
			candidate.Users = append(candidate.Users, u)
		}
	}
	candidate.Inbounds[len(candidate.Inbounds)-1] = i
	if candidate.prepare() != nil {
		return false
	}
	for _, u := range candidate.Users {
		if slices.Contains(u.Inbounds, i.ID) {
			users = append(users, i.credentials(u, true))
		}
	}
	if !sameJSON(i.inbound(users), o) {
		return false
	}
	c.Users, c.Inbounds = candidate.Users, candidate.Inbounds
	return true
}

func (n *NativeConfig) render(c Config, in, rules []Object) ([]byte, error) {
	body := maps.Clone(n.Extra)
	if body == nil {
		body = Object{}
	}
	route, log := maps.Clone(n.Route), maps.Clone(n.Log)
	if route == nil {
		route = Object{}
	}
	if log == nil {
		log = Object{}
	}
	route["rules"] = append(slices.Clone(n.Rules), rules...)
	if len(n.Rules)+len(rules) == 0 {
		delete(route, "rules")
	}
	route["final"] = c.Final
	if len(c.RuleSets) > 0 {
		prev, _ := route["rule_set"].([]any)
		all := slices.Clone(prev)
		for _, v := range c.RuleSets {
			all = append(all, v)
		}
		route["rule_set"] = all
	}
	log["level"] = c.Level
	if !n.ImplicitDNS || !sameJSON(c.DNS, initial().DNS) {
		body["dns"] = c.DNS
	}
	body["log"] = log
	body["route"] = route
	body["inbounds"] = append(slices.Clone(n.Inbounds), in...)
	if len(n.Inbounds)+len(in) == 0 {
		delete(body, "inbounds")
	}
	direct := n.Direct
	if direct == nil {
		direct = Object{"type": "direct", "tag": "direct"}
	}
	body["outbounds"] = slices.Insert(slices.Clone(c.Outbounds), max(0, min(n.DirectIndex, len(c.Outbounds))), direct)
	return json.Marshal(body)
}

func readSeed(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var c Config
	if json.Unmarshal(data, &c) != nil || c.Native == nil {
		return c, errors.New("导入配置无效")
	}
	return c, c.prepare()
}
