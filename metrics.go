package main

import (
	"fmt"
	"github.com/sagernet/sing-box/log"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"time"
)

type Metric struct {
	CPU, Memory, Total, Up, Down float64
	Time                         int64
}
type Point struct {
	Time     int64
	Up, Down float64
}
type Usage struct{ Used, Live, Up int64 }

func (p *Panel) system() {
	file, _ := os.ReadFile("/proc/stat")
	var user, nice, sys, idle, wait, irq, soft, steal float64
	fmt.Sscanf(string(file), "cpu %f %f %f %f %f %f %f %f", &user, &nice, &sys, &idle, &wait, &irq, &soft, &steal)
	total := user + nice + sys + idle + wait + irq + soft + steal
	if total > p.cpuTotal {
		p.metric.CPU = 100 * (1 - (idle+wait-p.idle)/(total-p.cpuTotal))
	}
	p.cpuTotal, p.idle = total, idle+wait
	file, _ = os.ReadFile("/proc/meminfo")
	var mem, free, avail float64
	fmt.Sscanf(string(file), "MemTotal: %f kB\nMemFree: %f kB\nMemAvailable: %f kB", &mem, &free, &avail)
	p.metric.Memory = (mem - avail) * 1024
	p.metric.Total = mem * 1024
}
func (p *Panel) collect() {
	now := time.Now()
	elapsed := now.Sub(p.last).Seconds()
	p.last = now
	p.metric.Time = now.Unix()
	var up, down int64
	inboundIDs := make(map[string]bool, len(p.cfg.Inbounds))
	for _, i := range p.cfg.Inbounds {
		inboundIDs[i.ID] = true
	}
	for id, m := range p.counts {
		u, d := m.up.Swap(0), m.down.Swap(0)
		p.usage[id] += u + d
		p.uploaded[id] += u
		p.record(id, u, d, m.live.Load(), now.Unix())
		if !inboundIDs[id] {
			continue
		}
		up += u
		down += d
	}
	if elapsed > 0 {
		p.metric.Up = float64(up) / elapsed
		p.metric.Down = float64(down) / elapsed
	}
	p.system()
	if p.demo {
		p.simulate()
	}
}
func (p *Panel) tick() {
	p.Lock()
	defer p.Unlock()
	p.checkProcess()
	p.collect()
	if err := p.rollover(time.Now()); err != nil {
		p.logs.WriteMessage(log.LevelError, err.Error())
	}
	if p.started != 0 && !maps.Equal(p.active, p.allowedSet()) {
		for _, u := range p.cfg.Users {
			if p.active[u.ID] && !u.allowed(p.usage[u.ID]) {
				p.notify("用户 " + u.Name + " 已到期或达到流量上限。")
			}
		}
		if err := p.reload(p.cfg, false); err != nil {
			p.notify("配额变更后内核停止，请检查配置。")
			p.stop()
			p.logs.WriteMessage(log.LevelError, "配额变更后内核已停止 · "+err.Error())
		} else {
			p.logs.WriteMessage(log.LevelWarn, "用户有效期或流量配额已更新")
		}
	}
	if p.demo {
		return
	}
	p.sumUp += p.metric.Up
	p.sumDown += p.metric.Down
	p.samples++
	if p.samples >= 30 {
		_, err := p.db.Exec("INSERT INTO series VALUES ($1,$2,$3) ON CONFLICT(t) DO UPDATE SET up=excluded.up,down=excluded.down", p.metric.Time, p.sumUp/float64(p.samples), p.sumDown/float64(p.samples))
		if err != nil {
			p.logs.WriteMessage(log.LevelError, err.Error())
		}
		p.db.Exec("DELETE FROM series WHERE t < $1", p.metric.Time-604800)
		s := p.sample()
		if _, err := p.db.Exec("INSERT INTO samples VALUES($1,$2,$3,$4,$5) ON CONFLICT(t) DO NOTHING", s.Time, s.CPU, s.Memory, s.Connections, s.Users); err != nil {
			p.logs.WriteMessage(log.LevelError, "保存系统指标失败")
		}
		p.db.Exec("DELETE FROM samples WHERE t < $1", s.Time-604800)
		p.sumUp, p.sumDown, p.samples = 0, 0, 0
	}
	if p.samples%5 == 0 {
		if err := p.flush(); err != nil {
			p.logs.WriteMessage(log.LevelError, err.Error())
		}
	}
}
func (p *Panel) history(hours int64) []Point {
	now := time.Now().Unix()
	if p.demo {
		return demoHistory(now, hours)
	}
	start := now - hours*3600
	rows, err := p.db.Query("SELECT MAX(t), AVG(up), AVG(down) FROM series WHERE t>$1 GROUP BY (t-$2)/$3 ORDER BY MAX(t)", start, start, hours*60)
	result := []Point{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var a Point
			if rows.Scan(&a.Time, &a.Up, &a.Down) == nil {
				result = append(result, a)
			}
		}
	}
	return append(result, Point{now, p.metric.Up, p.metric.Down})
}
func (p *Panel) status(hours int64) Object {
	online := map[string]int{}
	stats := map[string]Usage{}
	for _, u := range p.cfg.Users {
		m := p.meter(u.ID)
		if p.demo && m.live.Load() > 0 && len(u.Inbounds) > 0 {
			online[u.Inbounds[0]]++
		} else {
			m.mu.Lock()
			for id := range m.pairs {
				online[id]++
			}
			m.mu.Unlock()
		}
		stats[u.ID] = Usage{p.usage[u.ID], p.meter(u.ID).live.Load(), p.uploaded[u.ID]}
	}
	for _, i := range p.cfg.Inbounds {
		stats[i.ID] = Usage{p.usage[i.ID], p.meter(i.ID).live.Load(), p.uploaded[i.ID]}
	}
	for _, tag := range p.cfg.outTags() {
		id := "out:" + tag
		stats[id] = Usage{p.usage[id], p.meter(id).live.Load(), p.uploaded[id]}
	}
	return Object{"Online": online, "LastSeen": p.ledger.Last, "Telegram": p.bot.public(), "CoreVersion": p.version, "LegacyCore": before(p.version, 14), "External": p.binary != "", "Usage": stats, "Metric": p.metric, "Series": p.history(hours), "Started": p.started, "Demo": p.demo, "Version": p.cfg.Version, "Admin": p.admin}
}

func (p *Panel) seed() {
	c := initial()
	c.Name = "主服务器"
	c.Host = "demo.example.com"
	ns := []string{"VLESS-Reality", "Hysteria2", "Trojan-TLS", "Shadowsocks", "VMess-WS"}
	ts := []string{"vless", "hysteria2", "trojan", "shadowsocks", "vmess"}
	for j, name := range ns {
		id := fmt.Sprintf("in-%d", j)
		i := Inbound{ID: id, Name: name, Type: ts[j], Listen: "::", Port: []int{443, 8443, 2053, 8388, 2087}[j], Transport: "tcp", Security: "tls", Cert: "/etc/singui/tls.crt", Key: "/etc/singui/tls.key", SNI: c.Host, Enabled: true, Method: "aes-256-gcm"}
		if j == 0 {
			i.Security = "reality"
			i.Vision = true
		}
		if j == 3 {
			i.Security = "none"
		}
		if j == 4 {
			i.Transport = "ws"
			i.Path = "/ws"
			i.Enabled = false
		}
		c.Inbounds = append(c.Inbounds, i)
		used := int64([]float64{524.6, 326.4, 218.7, 200.1, 0}[j] * (1 << 30))
		p.usage[id] = used
		n := []int{24, 18, 12, 8, 6}[j]
		for k := 0; k < n; k++ {
			uid := fmt.Sprintf("user-%d-%d", j, k)
			c.Users = append(c.Users, User{ID: uid, Name: fmt.Sprintf("%s-%02d", []string{"alex", "luna", "kai", "nora", "ryan"}[j], k+1), Inbounds: []string{id}, Enabled: true, Quota: 100})
			p.usage[uid] = used / int64(n)
			p.uploaded[uid] = p.usage[uid] / 4
		}
	}
	c.DNS = Object{"servers": []Object{{"tag": "cloudflare", "type": "udp", "server": "1.1.1.1"}, {"tag": "system", "type": "local"}}, "final": "cloudflare"}
	c.Rules = []Rule{{"ip_is_private", "true", "reject", true}, {"domain_suffix", "example.org", "direct", true}}
	p.cfg = c
}
func (p *Panel) simulate() {
	now := float64(time.Now().Unix()) / 60
	p.metric.CPU = 18 + math.Sin(now)*3 + rand.Float64()*2
	p.metric.Total = 8 << 30
	p.metric.Memory = (3.4 + .08*math.Sin(now)) * (1 << 30)
	p.metric.Up = (4.2 + .4*math.Sin(now*4) + rand.Float64()) * (1 << 20)
	p.metric.Down = (12 + math.Sin(now*3) + rand.Float64()) * (1 << 20)
	if p.started == 0 {
		p.metric.Up = 0
		p.metric.Down = 0
	}
	for _, i := range p.cfg.Inbounds {
		p.meter(i.ID).live.Store(0)
	}
	for j, u := range p.cfg.Users {
		n := int64(0)
		if p.started != 0 && u.allowed(p.usage[u.ID]) && j%3 != 0 {
			for _, i := range p.cfg.Inbounds {
				if i.Enabled && len(u.Inbounds) > 0 && u.Inbounds[0] == i.ID {
					n = int64(21 + j%22)
					p.meter(i.ID).live.Add(n)
				}
			}
		}
		p.meter(u.ID).live.Store(n)
	}
}
func demoHistory(now, hours int64) []Point {
	r := rand.New(rand.NewPCG(uint64(hours), 907))
	points := []Point{}
	a, b := []float64{5, 7, 6, 11, 8, 10, 6, 7, 5, 8, 14, 9, 11, 8, 7, 10, 8, 15, 12, 10, 13}, []float64{2, 3, 2, 4, 3, 5, 2, 3, 2, 5, 6, 4, 5, 3, 2, 4, 3, 6, 4, 3, 5}
	for j := 0; j <= 100; j++ {
		value := func(s []float64) float64 {
			k := j / 5
			return (s[k] + (s[min(k+1, 20)]-s[k])*float64(j%5)/5) * (0.82 + 0.34*r.Float64()) * (1 << 20)
		}
		points = append(points, Point{now - hours*36*int64(100-j), value(b), value(a)})
	}
	return points
}
