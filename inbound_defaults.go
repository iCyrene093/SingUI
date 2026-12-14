package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"strings"
	"syscall"
)

type portError string

func (e portError) Error() string { return string(e) }

type portSuggestion struct {
	Port     int
	Occupied bool
}

// Only the authenticated editor gets the active panel paths, never key material.
// Preserve the live symlink paths rather than resolving a single rotation.
type inboundDefaults struct {
	Domain, Cert, Key string
	TCP, UDP, Dual    portSuggestion
}

func (c Config) nativePorts() map[int]bool {
	ports := make(map[int]bool)
	if c.Native != nil {
		for _, in := range c.Native.Inbounds {
			switch port := in["listen_port"].(type) {
			case float64:
				ports[int(port)] = true
			case int:
				ports[port] = true
			}
		}
	}
	return ports
}

func (p *Panel) inboundDefaults() inboundDefaults {
	d := p.tlsDefaults
	// Config.prepare reserves numeric ports even for inactive inbounds.
	reserved := p.cfg.nativePorts()
	for _, in := range p.cfg.Inbounds {
		reserved[in.Port] = true
	}
	if p.demo {
		// The demo never binds host ports.
		d.Domain, d.Cert, d.Key = "panel.example.org", "/etc/singui/tls/cert.pem", "/etc/singui/tls/key.pem"
		d.TCP = portSuggestion{Port: 443, Occupied: reserved[443]}
		if d.TCP.Occupied {
			d.TCP.Port = 0
			for n := 0; n < 16; n++ {
				if port := 10000 + rand.IntN(50000); !reserved[port] {
					d.TCP.Port = port
					break
				}
			}
		}
		d.UDP, d.Dual = d.TCP, d.TCP
		return d
	}
	d.TCP = suggestPort("tcp", reserved)
	d.UDP = suggestPort("udp", reserved)
	d.Dual = d.TCP
	if d.UDP.Port != d.TCP.Port {
		d.Dual = suggestPort("dual", reserved)
	}
	return d
}

func (i Inbound) network() string {
	if i.Type == "direct" {
		return i.Network
	}
	return networkFor(i.Type)
}
func networkFor(protocol string) string {
	switch protocol {
	case "tuic", "hysteria2":
		return "udp"
	case "shadowsocks":
		return "dual"
	default:
		return "tcp"
	}
}

// Check locally with the same service identity as the core. Never leave a
// test listener open. Port zero asks the OS for a free ephemeral port.
func bindPort(network string, ip net.IP, port int) (int, error) {
	if network != "udp" {
		l, err := net.ListenTCP("tcp", &net.TCPAddr{IP: ip, Port: port})
		if err != nil {
			return 0, err
		}
		defer l.Close()
		port = l.Addr().(*net.TCPAddr).Port
	}
	if network != "tcp" {
		s, err := net.ListenUDP("udp", &net.UDPAddr{IP: ip, Port: port})
		if err != nil {
			return 0, err
		}
		defer s.Close()
		port = s.LocalAddr().(*net.UDPAddr).Port
	}
	return port, nil
}

func suggestPort(network string, reserved map[int]bool) portSuggestion {
	occupied := reserved[443]
	if !occupied {
		if port, err := bindPort(network, net.IPv6unspecified, 443); err == nil {
			return portSuggestion{Port: port}
		} else {
			occupied = errors.Is(err, syscall.EADDRINUSE)
		}
	}
	for n := 0; n < 16; n++ {
		if port, err := bindPort(network, net.IPv6unspecified, 0); err == nil && !reserved[port] && port != 443 {
			return portSuggestion{Port: port, Occupied: occupied}
		}
	}
	return portSuggestion{}
}

// An enabled inbound has no listener until at least one user is active.
func boundInbounds(users []User, active func(User) bool) map[string]bool {
	bound := make(map[string]bool)
	for _, u := range users {
		if active(u) {
			for _, id := range u.Inbounds {
				bound[id] = true
			}
		}
	}
	return bound
}

// Recheck at save time, before stopping the running core. A suggestion cannot
// reserve a port while the form is open. Retained listeners belong to us.
func (p *Panel) checkInboundPorts(c Config) error {
	old := make(map[int]Inbound, len(p.cfg.Inbounds))
	for _, in := range p.cfg.Inbounds {
		old[in.Port] = in
	}
	active := boundInbounds(p.cfg.Users, func(u User) bool { return p.active[u.ID] })
	next := boundInbounds(c.Users, func(u User) bool { return u.allowed(p.usage[u.ID]) })
	native := c.nativePorts()
	for _, in := range c.Inbounds {
		prev, exists := old[in.Port]
		owned := exists && prev.Enabled && p.started != 0 && (prev.Type == "direct" || active[prev.ID])
		activating := c.Running && in.Enabled && (in.Type == "direct" || next[in.ID]) && !owned
		if prev == in && !activating {
			continue
		}
		if prev.ID == in.ID && prev.Listen == in.Listen && prev.Enabled && !in.Enabled {
			continue
		}
		if native[in.Port] {
			return portError(fmt.Sprintf("端口 %d 已被原生入站占用，请更换端口。", in.Port))
		}
		if p.demo {
			continue
		}
		ip := net.ParseIP(in.Listen)
		netw, prevNetwork := in.network(), prev.network()
		sameAddress := prev.Listen == in.Listen || net.ParseIP(prev.Listen).IsUnspecified() || ip.IsUnspecified()
		for _, network := range []string{"tcp", "udp"} {
			if netw != "dual" && network != netw {
				continue
			}
			if owned && sameAddress && (prevNetwork == "dual" || prevNetwork == network) {
				continue
			}
			if _, err := bindPort(network, ip, in.Port); err != nil {
				if errors.Is(err, syscall.EADDRINUSE) {
					return portError(fmt.Sprintf("%s 端口 %d 已被占用，请更换端口。", strings.ToUpper(network), in.Port))
				}
				return portError(fmt.Sprintf("无法监听 %s 端口 %d，请检查监听地址和端口权限。", strings.ToUpper(network), in.Port))
			}
		}
	}
	return nil
}
