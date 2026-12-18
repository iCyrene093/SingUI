package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/sagernet/sing-box/log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

type Host struct {
	Name, Inbound, Address, SNI, Group string
	Port                               int
	Enabled                            bool
}
type Subscription struct {
	Title, Mode, URL string
	Interval         int
	Clash            *ClashConfig `json:",omitempty"`
}

func (c Config) outTags() []string {
	tags := []string{"direct"}
	for _, o := range c.Outbounds {
		tags = append(tags, str(o, "tag"))
	}
	return tags
}
func (c Config) validateExtras() error {
	if err := c.Reset.validate(); err != nil {
		return err
	}
	for _, t := range c.Targets {
		if !hostOK(t) {
			return errors.New("候选握手域名无效")
		}
	}
	names := map[string]bool{}
	for _, g := range c.Groups {
		if strings.TrimSpace(g) == "" || names[g] || len(g) > 100 {
			return errors.New("分组名称为空、重复或过长")
		}
		names[g] = true
	}
	for j := range c.Users {
		u := &c.Users[j]
		if u.MaxIPs < 0 || u.MaxIPs > 1000 || u.MaxDevices < 0 || u.MaxDevices > 1000 || u.Reset.validate() != nil {
			return errors.New("请检查重置周期或设备上限")
		}
		for _, g := range u.Groups {
			if !names[g] {
				return fmt.Errorf("未找到分组 %s", g)
			}
		}
		if err := u.prepareLinks(); err != nil {
			return err
		}
	}
	listeners := make(map[string]bool, len(c.Inbounds))
	aliases := make(map[string]bool, len(c.Inbounds)+len(c.Hosts))
	for _, i := range c.Inbounds {
		listeners[i.ID] = i.Type != "direct"
		aliases[i.Name] = true
	}
	for _, h := range c.Hosts {
		if !listeners[h.Inbound] || !hostOK(h.Address) || h.SNI != "" && !hostOK(h.SNI) || h.Port < 0 || h.Port > 65535 || h.Group != "" && !names[h.Group] || strings.TrimSpace(h.Name) == "" || aliases[h.Name] {
			return errors.New("请检查订阅主机、分组和名称，名称不能重复")
		}
		aliases[h.Name] = true
	}
	s := c.Subscription
	if !slices.Contains([]string{"", "selector", "urltest"}, s.Mode) || strings.ContainsAny(s.Title, "\r\n") || s.Interval < 0 || s.Interval > 720 {
		return errors.New("请检查订阅设置")
	}
	if s.URL != "" {
		a, e := url.Parse(s.URL)
		if e != nil || a.Scheme != "https" || a.Hostname() == "" || a.User != nil || !validURLPort(a) {
			return errors.New("测速地址应使用 HTTPS")
		}
	}
	return s.Clash.validate()
}

type device struct {
	ID, Client string
	Seen       int64
	Blocked    bool
}
type dayUsage struct {
	Day      int64
	Up, Down int64
}
type ledger struct {
	Period  map[string]string
	Last    map[string]int64
	Days    map[string][]dayUsage
	Devices map[string][]device
}
type operations struct{ ledger ledger }

// Snapshots from earlier releases may omit a ledger field or encode it as null.
func (p *Panel) ensureLedger() {
	if p.usage == nil {
		p.usage = make(map[string]int64)
	}
	if p.uploaded == nil {
		p.uploaded = make(map[string]int64)
	}
	if p.ledger.Period == nil {
		p.ledger.Period = make(map[string]string)
	}
	if p.ledger.Last == nil {
		p.ledger.Last = make(map[string]int64)
	}
	if p.ledger.Days == nil {
		p.ledger.Days = make(map[string][]dayUsage)
	}
	if p.ledger.Devices == nil {
		p.ledger.Devices = make(map[string][]device)
	}
}
func (p *Panel) record(id string, up, down, live, now int64) {
	if up+down == 0 && live == 0 {
		return
	}
	p.ledger.Last[id] = now
	if up+down == 0 {
		return
	}
	day := now / 86400
	days := p.ledger.Days[id]
	if len(days) == 0 || days[len(days)-1].Day != day {
		for len(days) > 0 && (days[0].Day <= day-31 || len(days) >= 31) {
			days = days[1:]
		}
		days = append(days, dayUsage{Day: day})
	}
	last := &days[len(days)-1]
	last.Up += up
	last.Down += down
	p.ledger.Days[id] = days
}
func (p *Panel) rollover(now time.Time) error { return p.storePeriods(p.cfg, now, false) }
func (p *Panel) storePeriods(c Config, now time.Time, persist bool) error {
	next, reset := c.periods(now, p.ledger.Period)
	if !persist && maps.Equal(next, p.ledger.Period) {
		return nil
	}
	var config *Config
	if persist {
		config = &c
	}
	old := p.ledger.Period
	p.ledger.Period = next
	if err := p.setTraffic(reset, 0, 0, config); err != nil {
		p.ledger.Period = old
		return err
	}
	return nil
}
func (p *Panel) resetUsage(r *http.Request) error {
	var f struct {
		ID       string
		IDs      []string
		Up, Down int64
	}
	if decode(r, &f) != nil || f.Up < 0 || f.Down < 0 || f.Up > 1<<61 || f.Down > 1<<61 {
		return errors.New("流量参数无效")
	}
	if f.ID != "" {
		f.IDs = append(f.IDs, f.ID)
	}
	if len(f.IDs) == 0 {
		return errors.New("请选择重置对象")
	}
	known := map[string]bool{}
	for _, u := range p.cfg.Users {
		known[u.ID] = true
	}
	for _, i := range p.cfg.Inbounds {
		known[i.ID] = true
	}
	for _, o := range p.cfg.outTags() {
		known["out:"+o] = true
	}
	for _, id := range f.IDs {
		if !known[id] {
			return errors.New("对象不存在或重复")
		}
		delete(known, id)
	}
	return p.setTraffic(f.IDs, f.Up, f.Down, nil)
}
func (p *Panel) setTraffic(ids []string, up, down int64, config *Config) error {
	type previous struct{ used, up int64 }
	saved := map[string]previous{}
	for _, id := range ids {
		m := p.meter(id)
		a, b := m.up.Swap(0), m.down.Swap(0)
		p.record(id, a, b, m.live.Load(), time.Now().Unix())
		saved[id] = previous{p.usage[id] + a + b, p.uploaded[id] + a}
		p.uploaded[id] = up
		p.usage[id] = up + down
	}
	if err := p.writeLedger(config); err != nil {
		for id, v := range saved {
			p.usage[id] = v.used
			p.uploaded[id] = v.up
		}
		return err
	}
	if len(ids) > 0 {
		p.logs.WriteMessage(log.LevelInfo, fmt.Sprintf("已更新 %d 项流量统计", len(ids)))
	}
	return nil
}

type sources struct {
	mu      sync.Mutex
	pairs   map[string]int
	active  map[string]int
	history map[string]int64
}

func (s *sources) join(addr string, limit int, inbound string) (func(), bool) {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	if ip := net.ParseIP(addr); ip != nil {
		addr = ip.String()
	} else {
		return func() {}, limit == 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil {
		s.active = map[string]int{}
		s.pairs = map[string]int{}
		s.history = map[string]int64{}
	}
	if limit > 0 && s.active[addr] == 0 && len(s.active) >= limit {
		return func() {}, false
	}
	s.active[addr]++
	s.pairs[inbound]++
	if _, seen := s.history[addr]; !seen && len(s.history) >= 100 {
		var oldest string
		for k, v := range s.history {
			if oldest == "" || v < s.history[oldest] {
				oldest = k
			}
		}
		delete(s.history, oldest)
	}
	s.history[addr] = time.Now().Unix()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.active[addr]--
		s.pairs[inbound]--
		if s.pairs[inbound] <= 0 {
			delete(s.pairs, inbound)
		}
		if s.active[addr] <= 0 {
			delete(s.active, addr)
		}
	}, true
}
func (p *Panel) activity(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !slices.ContainsFunc(p.cfg.Users, func(u User) bool { return u.ID == id }) {
		http.NotFound(w, r)
		return
	}
	s := &p.meter(id).sources
	s.mu.Lock()
	history, active := maps.Clone(s.history), maps.Clone(s.active)
	s.mu.Unlock()
	send(w, Object{"History": history, "Active": active, "Days": p.ledger.Days[id], "Devices": p.ledger.Devices[id], "Last": p.ledger.Last[id]})
}
func (p *Panel) manageAccess(action string, r *http.Request) error {
	var f struct{ ID, Device, Op string }
	if decode(r, &f) != nil || !slices.ContainsFunc(p.cfg.Users, func(u User) bool { return u.ID == f.ID }) {
		return errors.New("用户不存在")
	}
	if action == "clear-ips" {
		s := &p.meter(f.ID).sources
		s.mu.Lock()
		clear(s.history)
		s.mu.Unlock()
		return nil
	}
	old := p.ledger.Devices[f.ID]
	list := slices.Clone(old)
	for j, d := range list {
		if d.ID == f.Device {
			switch f.Op {
			case "remove":
				list = slices.Delete(list, j, j+1)
			case "block":
				list[j].Blocked = true
			case "allow":
				list[j].Blocked = false
			default:
				return errors.New("操作无效")
			}
			p.ledger.Devices[f.ID] = list
			if err := p.flush(); err != nil {
				p.ledger.Devices[f.ID] = old
				return err
			}
			return nil
		}
	}
	return errors.New("设备不存在")
}
func (p *Panel) acceptDevice(w http.ResponseWriter, r *http.Request, u User) bool {
	status := strings.HasSuffix(r.URL.Path, "/hwid-status")
	if u.MaxDevices == 0 {
		if status {
			send(w, Object{"Limit": 0})
			return false
		}
		return true
	}
	raw := strings.TrimSpace(r.Header.Get("X-HWID"))
	if raw == "" || len(raw) > 512 {
		http.Error(w, "需要支持 X-HWID 的客户端", 403)
		return false
	}
	sum := sha256.Sum256([]byte(u.ID + "\x00" + raw))
	key := hex.EncodeToString(sum[:16])
	devices := p.ledger.Devices[u.ID]
	index := slices.IndexFunc(devices, func(d device) bool { return d.ID == key })
	if status {
		send(w, Object{"Limit": u.MaxDevices, "Registered": index >= 0, "Blocked": index >= 0 && devices[index].Blocked})
		return false
	}
	if index < 0 && len(devices) >= u.MaxDevices || index >= 0 && (devices[index].Blocked || index >= u.MaxDevices) {
		http.Error(w, "设备未获授权或名额已满", 403)
		return false
	}
	now := time.Now().Unix()
	if r.Method == http.MethodHead {
		return true
	}
	if index >= 0 {
		devices[index].Seen = now
		return true
	}
	client := []rune(r.UserAgent())
	d := device{key, string(client[:min(100, len(client))]), now, false}
	p.ledger.Devices[u.ID] = append(devices, d)
	if p.flush() != nil {
		p.ledger.Devices[u.ID] = devices
		http.Error(w, "设备登记失败", 500)
		return false
	}
	return true
}
