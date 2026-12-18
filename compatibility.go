package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

func before(version string, minor int) bool {
	var major, n int
	_, err := fmt.Sscanf(version, "%d.%d.", &major, &n)
	return err == nil && major == 1 && n < minor
}

// Convert the DNS forms produced by the editor. Old releases keep their
// original address-based servers. Unsupported options go to the actual
// binary's check command rather than being silently discarded.
func adaptDNS(o Object, version string) error {
	typ, addr := str(o, "type"), str(o, "address")
	if before(version, 12) && typ != "" {
		if typ == "local" {
			o["address"] = "local"
		} else {
			switch typ {
			case "udp", "tcp", "https", "tls":
			default:
				return fmt.Errorf("sing-box %s 不支持 DNS 类型 %s", version, typ)
			}
			host := str(o, "server")
			if port, ok := o["server_port"].(float64); ok {
				host = net.JoinHostPort(host, strconv.Itoa(int(port)))
			} else if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			o["address"] = typ + "://" + host + str(o, "path")
			delete(o, "server")
			delete(o, "server_port")
			delete(o, "path")
		}
		delete(o, "type")
		if v, ok := o["domain_resolver"].(string); ok {
			o["address_resolver"] = v
			delete(o, "domain_resolver")
		}
	} else if !before(version, 13) && typ == "" && addr != "" {
		if addr == "local" {
			o["type"] = "local"
		} else {
			if ip := net.ParseIP(addr); ip != nil {
				o["type"] = "udp"
				o["server"] = addr
			} else {
				if !strings.Contains(addr, "://") {
					addr = "udp://" + addr
				}
				u, e := url.Parse(addr)
				if e != nil || u.Hostname() == "" || u.User != nil || !validURLPort(u) || u.RawQuery != "" || u.Fragment != "" {
					return errors.New("旧版 DNS 地址无法无损转换")
				}
				switch u.Scheme {
				case "udp", "tcp", "tls", "https", "quic", "h3":
				default:
					return errors.New("旧版 DNS 类型无法无损转换")
				}
				o["type"] = u.Scheme
				o["server"] = u.Hostname()
				if u.Port() != "" {
					port, e := strconv.Atoi(u.Port())
					if e != nil {
						return e
					}
					o["server_port"] = port
				}
				if u.Path != "" {
					o["path"] = u.Path
				}
			}
		}
		if v, ok := o["address_resolver"].(string); ok {
			o["domain_resolver"] = v
			delete(o, "address_resolver")
		}
		delete(o, "address")
	}
	return nil
}

func hasLegacyDNS(dns Object) bool {
	switch servers := dns["servers"].(type) {
	case []any:
		for _, v := range servers {
			if s, ok := v.(Object); ok && str(s, "address") != "" {
				return true
			}
		}
	case []Object:
		for _, s := range servers {
			if str(s, "address") != "" {
				return true
			}
		}
	}
	return false
}

func (c Config) renderFor(usage map[string]int64, version string) ([]byte, error) {
	return c.renderActiveFor(c.allowedSet(usage), version)
}

func (c Config) renderActiveFor(active map[string]bool, version string) ([]byte, error) {
	if before(version, 14) {
		if c.Reset.enabled() {
			return nil, errors.New("当前内核不支持流量自动重置")
		}
		for _, u := range c.Users {
			if u.Quota > 0 || u.MaxIPs > 0 || u.Reset.enabled() {
				return nil, errors.New("当前版本缺少计量接口，不能安全执行流量配额或 IP 限制，请使用 sing-box 1.14 或更高版本")
			}
		}

	}
	raw, e := c.renderActive(active)
	if e != nil {
		return nil, e
	}
	if c.Native == nil && !before(version, 12) && !hasLegacyDNS(c.DNS) {
		return raw, nil
	}
	var config Object
	if e = json.Unmarshal(raw, &config); e != nil {
		return nil, e
	}
	dns, _ := config["dns"].(Object)
	servers, _ := dns["servers"].([]any)
	for _, s := range servers {
		o, _ := s.(Object)
		if e := adaptDNS(o, version); e != nil {
			return nil, e
		}
	}
	route, _ := config["route"].(Object)
	if before(version, 12) && c.Native == nil {
		delete(route, "default_domain_resolver")
	}
	if before(version, 11) {
		rules, _ := route["rules"].([]any)
		out, _ := config["outbounds"].([]any)
		block := ""
		for _, x := range out {
			if o, _ := x.(Object); o["type"] == "block" {
				block = str(o, "tag")
			}
		}
		for _, x := range rules {
			r, _ := x.(Object)
			switch str(r, "action") {
			case "reject":
				if block == "" {
					block = "singui-reject"
					config["outbounds"] = append(out, Object{"type": "block", "tag": block})
				}
				r["outbound"] = block
				delete(r, "action")
			case "route":
				delete(r, "action")
			}
		}
	}
	return json.Marshal(config)
}

// Used after the service has flushed its counters during standalone handoff.
// Do not start a second core or include the panel's private accounting API.
func exportConfig(path, version string) error {
	db, err := openStore(path, true)
	if err != nil {
		return err
	}
	defer db.Close()
	c := initial()
	usage := map[string]int64{}
	for k, target := range map[string]any{"config": &c, "usage": &usage} {
		var data []byte
		err = db.QueryRow("SELECT v FROM kv WHERE k=$1", k).Scan(&data)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, target); err != nil {
			return err
		}
	}
	if err = c.prepare(); err != nil {
		return err
	}
	raw, err := c.renderFor(usage, version)
	if err != nil {
		return err
	}
	if !c.Running {
		fmt.Fprintln(os.Stderr, "stopped")
	} else {
		fmt.Fprintln(os.Stderr, "running")
	}
	_, err = os.Stdout.Write(raw)
	return err
}
