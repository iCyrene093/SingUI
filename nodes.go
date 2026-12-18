package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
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
	Revision, Group, Notes                     string
	Enabled                                    bool
}

// Initial records written before revisions existed have a stable first revision.
func (n node) revision() string {
	if n.Revision == "" {
		return n.ID
	}
	return n.Revision
}

// Only return the certificate blocks, even for a combined PEM file.
func certificates(src string) string {
	var dst bytes.Buffer
	data := []byte(src)
	for {
		b, rest := pem.Decode(data)
		if b == nil {
			break
		}
		if b.Type == "CERTIFICATE" {
			pem.Encode(&dst, &pem.Block{Type: b.Type, Bytes: b.Bytes})
		}
		data = rest
	}
	return dst.String()
}

func (n node) transport() (*http.Transport, error) {
	u, err := url.Parse(n.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || !hostOK(u.Hostname()) || !validURLPort(u) ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(n.URL, "#") || u.RawPath != "" || !validPrefix(u.Path) ||
		!strings.HasPrefix(n.Token, "sui_") || strings.TrimSpace(n.Name) == "" || len(n.Name) > 160 || len(n.Group) > 96 ||
		len(n.Notes) > 1024 || len(n.URL) > 512 || len(n.Token) > 256 ||
		len(n.CA)+len(n.Certificate)+len(n.Key) > 256<<10 {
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

func (n node) reference() Object {
	return Object{"ID": n.ID, "Name": n.Name, "Group": n.Group, "URL": n.URL, "Enabled": n.Enabled, "Revision": n.revision()}
}

func (p *Panel) nodeList() []Object {
	result := []Object{}
	for _, n := range p.nodes {
		s := n.reference()
		s["Notes"], s["CA"], s["Certificate"] = n.Notes, certificates(n.CA), certificates(n.Certificate)
		if n.Certificate != "" {
			if cert, _ := pem.Decode([]byte(s["Certificate"].(string))); cert != nil {
				s["Pin"] = hashText(string(cert.Bytes))
			}
		}
		result = append(result, s)
	}
	return result
}

// Each call is directed only to the saved HTTPS endpoint. Never forward browser
// headers, cookies or redirects, even to another path on the same server.
type nodeReply struct {
	Data                                       json.RawMessage
	Fingerprint                                string
	CertificateFrom, CertificateUntil, Latency int64
	status                                     int
}

func (n node) request(ctx context.Context, method, path string, body []byte) (nodeReply, error) {
	var out nodeReply
	tr, err := n.transport()
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, method, n.URL+"/api/"+path, bytes.NewReader(body))
	if err != nil {
		return out, errors.New("节点地址无效")
	}
	req.Header.Set("Authorization", "Bearer "+n.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-SingUI", "1")
	timeout := 12 * time.Second
	if method == "POST" {
		timeout = 45 * time.Second
	}
	client := &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := time.Now()
	resp, e := client.Do(req)
	if e != nil {
		return out, errors.New("节点连接失败，请检查地址、TLS 与服务状态")
	}
	defer resp.Body.Close()
	cert := resp.TLS.PeerCertificates[0]
	out.status = resp.StatusCode
	out.CertificateFrom = cert.NotBefore.Unix()
	out.CertificateUntil = cert.NotAfter.Unix()
	out.Fingerprint = hashText(string(cert.Raw))
	switch resp.StatusCode {
	case 200:
	case 401, 403:
		return out, errors.New("节点拒绝访问，请检查令牌权限、有效期和客户端证书")
	case 400, 409, 422:
		// A validation error may contain a useful field-specific explanation.
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		if len(msg) > 0 && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
			return out, errors.New(strings.ReplaceAll(strings.TrimSpace(string(msg)), n.Token, "***"))
		}
		return out, errors.New("节点拒绝操作，请检查配置")
	default:
		return out, errors.New("节点请求失败 · " + http.StatusText(resp.StatusCode))
	}
	limit := int64(12 << 20)
	if strings.HasPrefix(path, "summary") {
		limit = 2 << 20
	}
	out.Data, e = io.ReadAll(io.LimitReader(resp.Body, limit+1))
	out.Latency = max(1, time.Since(start).Milliseconds())
	if e != nil || int64(len(out.Data)) > limit {
		return out, errors.New("节点响应不完整或过大")
	}
	if !strings.HasPrefix(path, "share?") && !json.Valid(out.Data) {
		return out, errors.New("节点响应格式无效")
	}
	return out, nil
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
	if idx >= 0 && n.Revision != p.nodes[idx].revision() && !(f.Op == "summary" && n.Revision == "") {
		return errors.New("节点已变更，请刷新后重试")
	}
	next := p.nodes
	switch f.Op {
	case "test", "save":
		if len(n.CA)+len(n.Certificate)+len(n.Key) > 256<<10 {
			return errors.New("证书文件过大")
		}
		n.URL = strings.TrimRight(strings.TrimSpace(n.URL), "/")
		n.Name, n.Group, n.Token = strings.TrimSpace(n.Name), strings.TrimSpace(n.Group), strings.TrimSpace(n.Token)
		if n.CA != "" {
			if n.CA = certificates(n.CA); n.CA == "" {
				return errors.New("CA 证书无效")
			}
		}
		if n.Certificate != "" {
			if n.Certificate = certificates(n.Certificate); n.Certificate == "" {
				return errors.New("客户端证书无效")
			}
		}
		if idx >= 0 {
			prev := next[idx]
			if n.Token == "" {
				if n.URL != prev.URL || n.CA != certificates(prev.CA) {
					return errors.New("修改地址或 CA 后请重新填写令牌")
				}
				n.Token = prev.Token
			}
			if n.Key == "" && n.Certificate == certificates(prev.Certificate) {
				n.Key = prev.Key
			}
		}
		if _, e := n.transport(); e != nil {
			return e
		}
		if f.Op == "test" {
			p.Unlock()
			defer p.Lock()
			s, err := n.probe(r.Context())
			if err != nil {
				return err
			}
			send(w, s)
			return nil
		}
		if slices.ContainsFunc(next, func(v node) bool { return v.ID != n.ID && strings.EqualFold(v.URL, n.URL) }) {
			return errors.New("此面板地址已添加")
		}
		next = slices.Clone(next)
		n.Revision = secret(12)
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
		next = slices.Clone(next)
		if f.Op == "remove" {
			next = slices.Delete(next, idx, idx+1)
		} else {
			next[idx].Enabled = n.Enabled
			next[idx].Revision = secret(12)
		}
	case "summary", "probe", "restart-panel", "restart", "start", "stop":
		if idx < 0 || !next[idx].Enabled {
			return errors.New("节点不存在或未启用")
		}
		n = next[idx]
		p.Unlock()
		defer p.Lock()
		if f.Op == "probe" {
			status := p.checkNode(r.Context(), n, false)
			send(w, status)
			return nil
		}
		method, path, body := "GET", "summary?hours=24", ""
		if f.Hours == 1 {
			path = "summary?hours=1"
		} else if f.Hours == 168 {
			path = "summary?hours=168"
		}
		if f.Op != "summary" {
			method, path, body = "POST", "running", `{"Running":true}`
			if f.Op == "restart" || f.Op == "restart-panel" {
				path = f.Op
				body = "{}"
			} else if f.Op == "stop" {
				body = `{"Running":false}`
			}
		}
		reply, err := n.request(r.Context(), method, path, []byte(body))
		if err != nil {
			return err
		}
		send(w, reply)
		return nil
	default:
		return errors.New("节点操作无效")
	}
	if e := p.saveValue("nodes", next); e != nil {
		return e
	}
	p.nodes = next
	p.nodeVersion = secret(12)
	delete(p.fleet, n.ID)
	send(w, true)
	return nil
}
