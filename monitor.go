package main

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/websocket"
)

type sample struct {
	Time               int64
	CPU, Memory        float64
	Connections, Users int64
}

func (p *Panel) sample() sample {
	m := p.metric
	s := sample{Time: m.Time, CPU: m.CPU, Memory: 100 * m.Memory / max(m.Total, 1)}
	for _, i := range p.cfg.Inbounds {
		s.Connections += p.meter(i.ID).live.Load()
	}
	for _, u := range p.cfg.Users {
		if p.meter(u.ID).live.Load() > 0 {
			s.Users++
		}
	}
	return s
}
func (p *Panel) health(hours int64) Object {
	hist := []sample{}
	// The live sample owns the last timestamp, including after a clock correction.
	now := p.sample()
	if p.demo {
		return Object{"Samples": []sample{now}, "Platform": "linux / amd64", "CPUs": 4}
	}
	start := now.Time - hours*3600
	rows, err := p.db.Query("SELECT MAX(t),AVG(cpu),AVG(mem),MAX(conns),MAX(users) FROM samples WHERE t>$1 AND t<$2 GROUP BY (t-$1)/$3 ORDER BY MAX(t)", start, now.Time, hours*60)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var s sample
			if rows.Scan(&s.Time, &s.CPU, &s.Memory, &s.Connections, &s.Users) == nil {
				hist = append(hist, s)
			}
		}
	}
	data := Object{"Samples": append(hist, now), "Platform": runtime.GOOS + " / " + runtime.GOARCH, "CPUs": runtime.NumCPU()}
	interfaces, _ := net.Interfaces()
	var networks []Object
	for _, iface := range interfaces {
		addrs, _ := iface.Addrs()
		var list []string
		for _, a := range addrs {
			list = append(list, a.String())
		}
		networks = append(networks, Object{"Name": iface.Name, "Addresses": list, "MTU": iface.MTU, "Up": iface.Flags&net.FlagUp != 0})
	}
	data["Networks"] = networks
	if raw, e := os.ReadFile(p.tlsDefaults.Cert); e == nil {
		if b, _ := pem.Decode(raw); b != nil {
			if c, e := x509.ParseCertificate(b.Bytes); e == nil {
				names := c.DNSNames
				for _, addr := range c.IPAddresses {
					names = append(names, addr.String())
				}
				data["Certificate"] = Object{"Names": names, "Until": c.NotAfter.Unix(), "Fingerprint": hashText(string(c.Raw)), "Issuer": c.Issuer.CommonName}
			}
		}
	}
	var disk syscall.Statfs_t
	if syscall.Statfs("/", &disk) == nil {
		data["Disk"] = uint64(disk.Bsize) * disk.Blocks
		data["Free"] = uint64(disk.Bsize) * disk.Bavail
	}
	_, err = os.Stat("/run/fail2ban/fail2ban.sock")
	data["Fail2banSocket"] = err == nil
	return data
}
func (p *Panel) stream(w http.ResponseWriter, r *http.Request) {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || !strings.EqualFold(origin.Host, r.Host) || origin.Scheme != "https" && origin.Scheme != "http" || r.TLS != nil && origin.Scheme != "https" {
		http.Error(w, "来源无效", 403)
		return
	}
	p.Lock()
	ok := p.auth(r)
	p.Unlock()
	if !ok {
		http.Error(w, "请先登录", 401)
		return
	}
	websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			p.Lock()
			if !p.auth(r) {
				p.Unlock()
				return
			}
			msg := Object{"Metric": p.metric, "Sample": p.sample(), "Version": p.cfg.Version, "Started": p.started}
			p.Unlock()
			ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if websocket.JSON.Send(ws, msg) != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
			}
		}
	}).ServeHTTP(w, r)
}
