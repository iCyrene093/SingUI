package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

type nodeStatus struct {
	Revision, Error, Scope, PanelVersion, CoreVersion, Fingerprint                   string
	Until, Checked, LastSuccess, CertificateFrom, CertificateUntil, Latency, Started int64
	Users, InboundCount                                                              int
	Metric                                                                           Metric
	Sample                                                                           sample
	History                                                                          []int64
	failures                                                                         int
	since                                                                            time.Time
}

func (n node) probe(ctx context.Context) (nodeStatus, error) {
	reply, err := n.request(ctx, "GET", "summary?compact=1", nil)
	if err != nil {
		return nodeStatus{}, err
	}
	// Older panels have no compact response or scope metadata.
	var data struct {
		Scope, PanelVersion, CoreVersion string
		Until, Started                   int64
		Users, InboundCount              int
		Metric                           Metric
		Sample                           sample
		Inbounds                         []struct{ Live int64 }
	}
	if json.Unmarshal(reply.Data, &data) != nil || data.CoreVersion == "" {
		return nodeStatus{}, errors.New("未收到有效的 SingUI 节点状态")
	}
	if data.PanelVersion == "" {
		data.InboundCount = len(data.Inbounds)
		for _, i := range data.Inbounds {
			data.Sample.Connections += i.Live
		}
	}
	return nodeStatus{Scope: data.Scope, Until: data.Until, PanelVersion: data.PanelVersion, CoreVersion: data.CoreVersion, Started: data.Started, Users: data.Users, InboundCount: data.InboundCount, Metric: data.Metric, Sample: data.Sample, Fingerprint: reply.Fingerprint, CertificateFrom: reply.CertificateFrom, CertificateUntil: reply.CertificateUntil, Latency: reply.Latency}, nil
}

// Only nodes with a known configuration grant are offered as shortcuts.
// All other nodes remain accessible through the fleet view.
func (p *Panel) workspaces() []Object {
	list := []Object{}
	for _, v := range p.nodes {
		s := p.fleet[v.ID]
		if v.Enabled && s.Revision == v.revision() && s.Scope == "config" && s.Error == "" && (s.Until == 0 || s.Until > time.Now().Unix()) {
			list = append(list, v.reference())
		}
	}
	return list
}

func (p *Panel) fleetView() map[string]nodeStatus {
	if p.fleet == nil {
		return map[string]nodeStatus{}
	}
	return p.fleet
}

func (p *Panel) checkNode(ctx context.Context, n node, scheduled bool) nodeStatus {
	current := func() bool {
		return slices.ContainsFunc(p.nodes, func(v node) bool { return v.ID == n.ID && v.Enabled && v.revision() == n.revision() })
	}
	stale := nodeStatus{Error: "节点已变更或请求已取消"}
	// A scheduled check may have waited for other nodes to complete.
	p.Lock()
	valid := current()
	p.Unlock()
	if !valid || ctx.Err() != nil {
		return stale
	}
	start := time.Now()
	s, err := n.probe(ctx)
	p.Lock()
	defer p.Unlock()
	if ctx.Err() != nil || !current() {
		return stale
	}
	if p.fleet == nil {
		p.fleet = make(map[string]nodeStatus)
	}
	prev := p.fleet[n.ID]
	if prev.since.After(start) {
		return prev
	}
	s.Revision, s.since, s.Checked = n.revision(), start, time.Now().Unix()
	if err != nil {
		s.Error, s.LastSuccess, s.failures = err.Error(), prev.LastSuccess, prev.failures
		if scheduled {
			s.failures++
			if s.failures == 2 {
				p.notify("节点连续两次连接失败 · " + n.Name)
			}
		}
	} else {
		s.LastSuccess = s.Checked
		if prev.failures >= 2 {
			p.notify("节点连接已恢复 · " + n.Name)
		}
	}
	s.History = append(prev.History, s.Latency)
	if len(s.History) > 60 {
		s.History = s.History[len(s.History)-60:]
	}
	p.fleet[n.ID] = s
	return s
}

// Polling is independent of open browser tabs. Never hold the panel lock
// during a network operation, or let one slow endpoint stall the entire fleet.
func (p *Panel) watchNodes(ctx context.Context) {
	if p.demo {
		return
	}
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		p.Lock()
		pending := slices.Clone(p.nodes)
		p.Unlock()
		var workers sync.WaitGroup
		slots := make(chan struct{}, 6)
		for _, n := range pending {
			if !n.Enabled {
				continue
			}
			select {
			case <-ctx.Done():
				workers.Wait()
				return
			case slots <- struct{}{}:
			}
			workers.Go(func() {
				defer func() { <-slots }()
				p.checkNode(ctx, n, true)
			})
		}
		workers.Wait()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

// A workspace is bound to an exact node revision for the whole page lifetime.
// Browser sessions are authenticated here. The target authenticates the grant.
func (p *Panel) remoteAPI(w http.ResponseWriter, r *http.Request) {
	action, id := r.PathValue("action"), r.PathValue("id")
	if nodePermission(r.Method, action) == "" || r.Header.Get("Authorization") != "" || (r.Method == "POST" && r.Header.Get("X-SingUI") != "1") {
		http.Error(w, "操作不在远程管理范围内", 403)
		return
	}
	// Validate the session and revision after the complete body has arrived.
	var body []byte
	if r.Method == "POST" {
		var e error
		body, e = io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if e != nil || !json.Valid(body) {
			http.Error(w, "请求数据无效或过大", 400)
			return
		}
	}
	p.Lock()
	if p.demo || !p.auth(r) {
		p.Unlock()
		http.Error(w, "请先登录", 401)
		return
	}
	var n node
	var others []Object
	if action == "state" || action == "metrics" {
		others = p.workspaces()
	}
	for _, v := range p.nodes {
		if v.Enabled && v.ID == id && v.revision() == r.PathValue("revision") {
			n = v
		}
	}
	admin := p.admin
	p.Unlock()
	if n.ID == "" {
		http.Error(w, "节点已修改、停用或移除，请从节点管理重新进入", 409)
		return
	}
	q := url.Values{}
	for _, k := range []string{"hours", "id", "format"} {
		if v := r.URL.Query().Get(k); v != "" {
			q.Set(k, v)
		}
	}
	if action == "share" && q.Get("format") != "raw" && q.Get("format") != "singbox" && q.Get("format") != "clash" {
		http.Error(w, "分享格式无效", 400)
		return
	}
	reply, err := n.request(r.Context(), r.Method, action+"?"+q.Encode(), body)
	if err != nil && r.Method == "GET" && (action == "panel-check" || action == "panel-update") && (reply.status == 401 || reply.status == 404) {
		// Older panels have no update endpoints. Check their reported version
		// on the manager, without pretending they can install anything.
		summary, e := n.request(r.Context(), "GET", "summary?compact=1", nil)
		var v struct{ PanelVersion string }
		if e == nil && json.Unmarshal(summary.Data, &v) == nil && newer("0.2.1alpha", v.PanelVersion) {
			panelUpdateAPI(w, r, action, v.PanelVersion, false)
			return
		}
	}
	if err != nil {
		status := http.StatusBadGateway
		switch reply.status {
		case 400, 409, 422:
			status = reply.status
		case 401, 403:
			status = 403
		}
		http.Error(w, err.Error(), status)
		return
	}
	if action == "share" && q.Get("format") == "raw" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(reply.Data)
		return
	}
	if !json.Valid(reply.Data) {
		http.Error(w, "节点响应格式无效", 502)
		return
	}
	if action == "state" || action == "metrics" {
		var data map[string]json.RawMessage
		if json.Unmarshal(reply.Data, &data) != nil || data["Version"] == nil || data["Metric"] == nil || (action == "state" && data["Config"] == nil) {
			http.Error(w, "节点状态格式无效", 502)
			return
		}
		// Remote JSON must never supply manager identity or the node switcher.
		safe := Object{"Admin": admin, "Demo": false, "Remote": n.reference(), "Workspaces": others}
		for _, k := range []string{"PanelVersion", "Online", "LastSeen", "CoreVersion", "LegacyCore", "External", "Usage", "Metric", "Series", "Started", "Version"} {
			if v := data[k]; v != nil {
				safe[k] = v
			}
		}
		if action == "state" {
			safe["Config"] = data["Config"]
			safe["SkippedLinks"] = data["SkippedLinks"]
		}
		send(w, safe)
		return
	}
	send(w, reply.Data)
}

// Return just the selectable listeners. A multi-node creation form never needs
// to download each server's existing credentials or private keys.
func (p *Panel) userTargets() Object {
	list := []Object{}
	// Paused accounts also reserve the single-user listener.
	bound := boundInbounds(p.cfg.Users, func(User) bool { return true })
	for _, i := range p.cfg.Inbounds {
		if i.Enabled && i.Type != "direct" && !(i.ssSingle() && bound[i.ID]) {
			list = append(list, Object{"ID": i.ID, "Name": i.Name, "Type": i.Type, "Port": i.Port})
		}
	}
	return Object{"Version": p.cfg.Version, "Inbounds": list, "Legacy": before(p.version, 14)}
}

func (p *Panel) withNewUser(r *http.Request) (Config, error) {
	var f struct {
		Name, Expiry, Inbound string
		Quota                 float64
		Version               int
	}
	var c Config
	if decode(r, &f) != nil || strings.TrimSpace(f.Name) == "" {
		return c, errors.New("请填写用户名并选择入站")
	}
	// Let the common apply handler return its standard conflict response.
	if f.Version != p.cfg.Version {
		return Config{Version: f.Version}, nil
	}
	if !slices.ContainsFunc(p.cfg.Inbounds, func(i Inbound) bool { return i.ID == f.Inbound && i.Enabled && i.Type != "direct" }) {
		return c, errors.New("入站不可用")
	}
	if f.Quota > 0 && before(p.version, 14) {
		return c, errors.New("旧版内核无法执行流量配额")
	}
	if f.Expiry != "" && f.Expiry < time.Now().UTC().Format("2006-01-02") {
		return c, errors.New("到期日已过")
	}
	// prepare may normalize nested fields, so work on a detached copy.
	raw, e := json.Marshal(p.cfg)
	if e != nil || json.Unmarshal(raw, &c) != nil {
		return c, errors.New("无法复制现有配置")
	}
	c.Users = append(c.Users, User{ID: secret(16), Name: strings.TrimSpace(f.Name), Quota: f.Quota, Expiry: f.Expiry, Enabled: true, Inbounds: []string{f.Inbound}})
	return c, nil
}
