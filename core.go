package main

import (
	"bytes"
	"context"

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

type counter struct {
	sources
	up, down, live atomic.Int64
}
type tracker struct {
	// SS2022 ChaCha20 has a single PSK and emits no username in connection metadata.
	singleUsers map[string]string
	outs        map[string]*counter
	limits      map[string]int
	users       map[string]*counter
	ins         map[string]*counter
}

func (t *tracker) userName(inbound, user string) string {
	if user == "" {
		return t.singleUsers[inbound]
	}
	return user
}

func (t *tracker) open(m adapter.InboundContext, o adapter.Outbound) ([]*atomic.Int64, []*atomic.Int64, func()) {
	name := t.userName(m.Inbound, m.User)
	u, i := t.users[name], t.ins[m.Inbound]
	if i == nil {
		return nil, nil, func() {}
	}
	leave := func() {}
	up, down := []*atomic.Int64{&i.up}, []*atomic.Int64{&i.down}
	if u != nil {
		var ok bool
		leave, ok = u.join(m.Source.Addr.String(), t.limits[name], m.Inbound)
		if !ok {
			return nil, nil, nil
		}
		up = append(up, &u.up)
		down = append(down, &u.down)
		u.live.Add(1)
	}
	var out *counter
	if o != nil {
		out = t.outs[o.Tag()]
	}
	if out != nil {
		out.live.Add(1)
		up = append(up, &out.up)
		down = append(down, &out.down)
	}
	i.live.Add(1)
	return up, down, sync.OnceFunc(func() {
		leave()
		if out != nil {
			out.live.Add(-1)
		}
		if u != nil {
			u.live.Add(-1)
		}
		i.live.Add(-1)
	})
}

type tracked struct {
	N.ExtendedConn
	done func()
}

// Keep the core's buffer sizing and protocol overhead visible through our
// accounting wrappers, including the extra space required by SS2022 replies.
func (c *tracked) Upstream() any { return c.ExtendedConn }
func (c *tracked) Close() error  { c.done(); return c.ExtendedConn.Close() }

type packet struct {
	N.PacketConn
	done func()
}

func (c *packet) Upstream() any { return c.PacketConn }
func (c *packet) Close() error  { c.done(); return c.PacketConn.Close() }
func (t *tracker) RoutedConnection(_ context.Context, c net.Conn, m adapter.InboundContext, _ adapter.Rule, o adapter.Outbound) net.Conn {
	u, d, finish := t.open(m, o)
	if finish == nil {
		c.Close()
		return c
	}
	return &tracked{bufio.NewInt64CounterConn(c, u, d), finish}
}
func (t *tracker) RoutedPacketConnection(_ context.Context, c N.PacketConn, m adapter.InboundContext, _ adapter.Rule, o adapter.Outbound) N.PacketConn {
	u, d, finish := t.open(m, o)
	if finish == nil {
		c.Close()
		return c
	}
	return &packet{bufio.NewInt64CounterPacketConn(c, u, nil, d, nil), finish}
}
func (t *tracker) RoutedFlow(context.Context, adapter.InboundContext, adapter.Rule, adapter.Outbound) tun.FlowTracker {
	return nil
}

func (p *Panel) build(c Config) (coreService, error) {
	return p.buildActive(c, c.allowedSet(p.usage))
}

func (p *Panel) buildActive(c Config, active map[string]bool) (coreService, error) {
	data, err := c.renderActiveFor(active, p.version)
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
func (c Config) singleUserBindings() map[string]string {
	bindings := map[string]string{}
	for _, i := range c.Inbounds {
		if i.ssSingle() {
			bindings[i.ID] = ""
		}
	}
	if len(bindings) != 0 {
		for _, u := range c.Users {
			for _, id := range u.Inbounds {
				if _, single := bindings[id]; single {
					bindings[id] = u.Name
				}
			}
		}
	}
	return bindings
}

func (p *Panel) makeTracker(c Config) tracker {
	t := tracker{outs: map[string]*counter{}, limits: map[string]int{}, users: map[string]*counter{}, ins: map[string]*counter{}, singleUsers: c.singleUserBindings()}
	for _, tag := range c.outTags() {
		t.outs[tag] = p.meter("out:" + tag)
	}
	for _, i := range c.Inbounds {
		t.ins[i.ID] = p.meter(i.ID)
	}
	for _, u := range c.Users {
		t.limits[u.Name] = u.MaxIPs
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
	// The core and the quota monitor must use the very same eligibility
	// snapshot, including when validation crosses UTC midnight.
	compiled := c.allowedSet(p.usage)
	b, err := p.buildActive(c, compiled)
	if err != nil {
		return err
	}
	previouslyRunning := p.started != 0
	p.stop()
	err = p.start(b, c)
	if err == nil && persist {
		err = p.storePeriods(c, time.Now(), true)
	}
	if err != nil {
		p.stop()
		if !previouslyRunning {
			return err
		}
		restored := p.allowedSet()
		prev, e := p.buildActive(p.cfg, restored)
		if e == nil {
			e = p.start(prev, p.cfg)
		}
		if e != nil {
			return fmt.Errorf("应用失败 %v，恢复失败 %v", err, e)
		}
		p.active = restored
		return fmt.Errorf("已回滚到原配置 · %w", err)
	}
	p.cfg = c
	p.active = compiled
	return nil
}
func (p *Panel) accessChanged() bool {
	if len(p.active) != len(p.cfg.Users) {
		return true
	}
	today := time.Now().UTC().Format(time.DateOnly)
	for _, u := range p.cfg.Users {
		if p.active[u.ID] != u.allowedOn(p.usage[u.ID], today) {
			return true
		}
	}
	return false
}

func (p *Panel) allowedSet() map[string]bool { return p.cfg.allowedSet(p.usage) }
func (c Config) allowedSet(usage map[string]int64) map[string]bool {
	today := time.Now().UTC().Format(time.DateOnly)
	m := make(map[string]bool, len(c.Users))
	for _, u := range c.Users {
		m[u.ID] = u.allowedOn(usage[u.ID], today)
	}
	return m
}

// Keep existing connections when only panel metadata changes.
func (p *Panel) apply(c Config) error {
	if !c.Running || (p.started != 0 && p.active != nil) {
		compiled := c.allowedSet(p.usage)
		previous := p.active
		if !c.Running {
			// Stopping the current service needs no new listeners or core.
			previous = p.allowedSet()
		}
		old, oldErr := p.cfg.renderActiveFor(previous, p.version)
		next, err := c.renderActiveFor(compiled, p.version)
		if err != nil {
			return err
		}
		userIDs := func(cfg Config) map[string]string {
			ids := map[string]string{}
			for _, u := range cfg.Users {
				ids[u.Name] = fmt.Sprintf("%s:%d", u.ID, u.MaxIPs)
			}
			return ids
		}
		if oldErr == nil && bytes.Equal(old, next) && maps.Equal(userIDs(c), userIDs(p.cfg)) &&
			maps.Equal(c.singleUserBindings(), p.cfg.singleUserBindings()) {
			if err = p.storePeriods(c, time.Now(), true); err != nil {
				return err
			}
			if !c.Running {
				p.stop()
			}
			p.cfg = c
			p.active = compiled
			return nil
		}
	}
	return p.reload(c, true)
}
