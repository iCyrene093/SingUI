package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type node struct {
	ID, Name, URL, CA, Certificate, Key, Token string
	Enabled                                    bool
}

func (n node) transport() (*http.Transport, error) {
	u, err := url.Parse(n.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || !hostOK(u.Hostname()) || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || !validPrefix(u.Path) || !strings.HasPrefix(n.Token, "sui_") || strings.TrimSpace(n.Name) == "" {
		return nil, errors.New("请检查节点名称、HTTPS 面板地址与 API 令牌")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if n.CA != "" {
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM([]byte(n.CA)) {
			return nil, errors.New("CA 证书无效")
		}
	}
	if n.Certificate != "" || n.Key != "" {
		cert, e := tls.X509KeyPair([]byte(n.Certificate), []byte(n.Key))
		if e != nil {
			return nil, errors.New("请检查客户端证书与私钥")
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true, MaxResponseHeaderBytes: 16384}, nil
}
func (p *Panel) nodeList() []Object {
	result := []Object{}
	for _, n := range p.nodes {
		s := Object{"ID": n.ID, "Name": n.Name, "URL": n.URL, "Enabled": n.Enabled, "CA": n.CA, "Certificate": n.Certificate}
		if n.Certificate != "" {
			if cert, e := tls.X509KeyPair([]byte(n.Certificate), []byte(n.Key)); e == nil {
				s["Pin"] = hashText(string(cert.Certificate[0]))
			}
		}
		result = append(result, s)
	}
	return result
}
func (p *Panel) manageNode(w http.ResponseWriter, r *http.Request) error {
	if p.demo {
		return errors.New("演示模式无法连接远程服务器")
	}
	var f struct {
		Op    string
		Node  node
		Hours int
	}
	if decode(r, &f) != nil {
		return errors.New("节点格式无效")
	}
	n := f.Node
	idx := slices.IndexFunc(p.nodes, func(v node) bool { return n.ID == v.ID })
	if n.ID != "" && idx < 0 {
		return errors.New("节点不存在")
	}
	next := slices.Clone(p.nodes)
	switch f.Op {
	case "save":
		n.URL = strings.TrimRight(n.URL, "/")
		if idx >= 0 {
			prev := next[idx]
			if n.Token == "" {
				if n.URL != prev.URL || n.CA != prev.CA {
					return errors.New("修改地址或 CA 后请重新填写令牌")
				}
				n.Token = prev.Token
			}
			if n.Key == "" && n.Certificate == prev.Certificate {
				n.Key = prev.Key
			}
		}
		if _, e := n.transport(); e != nil {
			return e
		}
		if idx >= 0 {
			next[idx] = n
		} else {
			n.ID = secret(16)
			next = append(next, n)
		}
	case "remove", "toggle":
		if idx < 0 {
			return errors.New("请选择节点")
		}
		if f.Op == "remove" {
			next = slices.Delete(next, idx, idx+1)
		} else {
			next[idx].Enabled = n.Enabled
		}
	case "summary", "restart-panel", "restart", "start", "stop":
		if idx < 0 || !next[idx].Enabled {
			return errors.New("节点不存在或未启用")
		}
		n = next[idx]
		p.Unlock()
		defer p.Lock()
		tr, err := n.transport()
		if err != nil {
			return err
		}
		client := &http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		method, path, body := "GET", "summary?hours=24", ""
		if f.Hours == 1 {
			path = "summary?hours=1"
		} else if f.Hours == 168 {
			path = "summary?hours=168"
		}
		if f.Op != "summary" {
			method = "POST"
			path = "running"
			body = `{"Running":true}`
			if f.Op == "restart" || f.Op == "restart-panel" {
				path = f.Op
				body = "{}"
			} else if f.Op == "stop" {
				body = `{"Running":false}`
			}
		}
		req, e := http.NewRequestWithContext(r.Context(), method, n.URL+"/api/"+path, bytes.NewBufferString(body))
		if e != nil {
			return errors.New("节点地址无效")
		}
		req.Header.Set("Authorization", "Bearer "+n.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-SingUI", "1")
		resp, e := client.Do(req)
		if e != nil {
			return errors.New("节点连接失败，请检查地址、TLS 与服务状态")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return errors.New("节点未接受请求，请检查权限和服务状态 · " + resp.Status)
		}
		data, e := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if e != nil || !json.Valid(data) {
			return errors.New("节点响应格式无效")
		}
		send(w, Object{"Data": json.RawMessage(data), "Fingerprint": hashText(string(resp.TLS.PeerCertificates[0].Raw))})
		return nil
	default:
		return errors.New("节点操作无效")
	}
	if e := p.saveValue("nodes", next); e != nil {
		return e
	}
	p.nodes = next
	send(w, true)
	return nil
}
