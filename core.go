package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"sync"
	"sync/atomic"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/bufio"
	sj "github.com/sagernet/sing/common/json"
	N "github.com/sagernet/sing/common/network"
)

type Entry struct {
	Time           int64
	Level, Message string
}
type Journal struct {
	sync.Mutex
	lines []Entry
}

func (j *Journal) WriteMessage(l log.Level, s string) {
	j.Lock()
	defer j.Unlock()
	if len(j.lines) >= 500 {
		j.lines = j.lines[1:]
	}
	j.lines = append(j.lines, Entry{time.Now().Unix(), log.FormatLevel(l), s})
}
func (j *Journal) read() []Entry { j.Lock(); defer j.Unlock(); return append([]Entry{}, j.lines...) }

type counter struct{ up, down, live atomic.Int64 }
type tracker struct {
	users map[string]*counter
	ins   map[string]*counter
}

func (t *tracker) open(m adapter.InboundContext) ([]*atomic.Int64, []*atomic.Int64, func()) {
	u, i := t.users[m.User], t.ins[m.Inbound]
	if u == nil || i == nil {
		return nil, nil, func() {}
	}
	u.live.Add(1)
	i.live.Add(1)
	return []*atomic.Int64{&u.up, &i.up}, []*atomic.Int64{&u.down, &i.down}, sync.OnceFunc(func() { u.live.Add(-1); i.live.Add(-1) })
}

type tracked struct {
	N.ExtendedConn
	done func()
}

func (c *tracked) Close() error { c.done(); return c.ExtendedConn.Close() }

type packet struct {
	N.PacketConn
	done func()
}

func (c *packet) Close() error { c.done(); return c.PacketConn.Close() }
func (t *tracker) RoutedConnection(_ context.Context, c net.Conn, m adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) net.Conn {
	u, d, finish := t.open(m)
	return &tracked{bufio.NewInt64CounterConn(c, u, d), finish}
}
func (t *tracker) RoutedPacketConnection(_ context.Context, c N.PacketConn, m adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) N.PacketConn {
	u, d, finish := t.open(m)
	return &packet{bufio.NewInt64CounterPacketConn(c, u, nil, d, nil), finish}
}
func (t *tracker) RoutedFlow(context.Context, adapter.InboundContext, adapter.Rule, adapter.Outbound) tun.FlowTracker {
	return nil
}

func (p *Panel) build(c Config) (coreService, error) {
	data, err := c.renderFor(p.usage, p.version)
	if err != nil {
		return nil, err
	}
	if p.binary != "" {
		return p.prepareExternal(c, data)
	}
	ctx := coreContext()
	opts, err := sj.UnmarshalExtendedContext[option.Options](ctx, data)
	if err != nil || p.demo {
		return nil, err
	}
	b, err := box.New(box.Options{Context: ctx, Options: opts, PlatformLogWriter: &p.logs})
	if err != nil {
		return nil, err
	}
	t := p.makeTracker(c)
	b.Router().AppendTracker(&t)
	return b, nil
}
func (p *Panel) makeTracker(c Config) tracker {
	t := tracker{map[string]*counter{}, map[string]*counter{}}
	for _, i := range c.Inbounds {
		t.ins[i.ID] = p.meter(i.ID)
	}
	for _, u := range c.Users {
		t.users[u.Name] = p.meter(u.ID)
	}
	return t
}
func (p *Panel) meter(id string) *counter {
	if p.counts[id] == nil {
		p.counts[id] = new(counter)
	}
	return p.counts[id]
}
func (p *Panel) stop() {
	if p.core != nil {
		p.core.Close()
		p.core = nil
	}
	p.started = 0
}
func (p *Panel) start(b coreService, c Config) error {
	if !c.Running {
		if b != nil {
			b.Close()
		}
		return nil
	}
	if b != nil {
		if err := b.Start(); err != nil {
			return err
		}
	}
	p.core = b
	p.started = time.Now().Unix()
	return nil
}
func (p *Panel) reload(c Config, persist bool) error {
	b, err := p.build(c)
	if err != nil {
		return err
	}
	previouslyRunning := p.started != 0
	p.stop()
	err = p.start(b, c)
	if err == nil && persist {
		data, _ := json.Marshal(c)
		_, err = p.db.Exec("INSERT OR REPLACE INTO kv VALUES('config',?)", data)
	}
	if err != nil {
		p.stop()
		if !previouslyRunning {
			return err
		}
		prev, e := p.build(p.cfg)
		if e == nil {
			e = p.start(prev, p.cfg)
		}
		if e != nil {
			return fmt.Errorf("应用失败 %v，恢复失败 %v", err, e)
		}
		return fmt.Errorf("已回滚到原配置 · %w", err)
	}
	p.cfg = c
	p.active = p.allowedSet()
	return nil
}
func (p *Panel) allowedSet() map[string]bool {
	m := map[string]bool{}
	for _, u := range p.cfg.Users {
		m[u.ID] = u.allowed(p.usage[u.ID])
	}
	return m
}

// Keep existing connections when only panel metadata changes.
func (p *Panel) apply(c Config) error {
	if c.Running == (p.started != 0) && maps.Equal(p.active, p.allowedSet()) {
		old, _ := p.cfg.renderFor(p.usage, p.version)
		next, err := c.renderFor(p.usage, p.version)
		if err != nil {
			return err
		}
		userIDs := func(cfg Config) map[string]string {
			ids := map[string]string{}
			for _, u := range cfg.Users {
				ids[u.Name] = u.ID
			}
			return ids
		}
		if bytes.Equal(old, next) && maps.Equal(userIDs(c), userIDs(p.cfg)) {
			data, _ := json.Marshal(c)
			if _, err = p.db.Exec("INSERT OR REPLACE INTO kv VALUES('config',?)", data); err != nil {
				return err
			}
			p.cfg = c
			p.active = p.allowedSet()
			return nil
		}
	}
	return p.reload(c, true)
}
