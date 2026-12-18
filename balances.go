package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/urltest"
	"github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/protocol/group"
	"google.golang.org/protobuf/types/known/emptypb"
)

type groupView struct {
	Tag, Selected string
	Items         map[string]int32
}

func (p *Panel) balance(w http.ResponseWriter, r *http.Request) error {
	var f struct{ Op, Tag, Member string }
	if decode(r, &f) != nil || (f.Op != "select" && f.Op != "test" && f.Op != "list") {
		return errors.New("出站操作无效")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	result := []groupView{}
	switch x := p.core.(type) {
	case *externalCore:
		if x.legacy || x.client == nil {
			return errors.New("此操作需要 sing-box 1.14 以上的计量接口")
		}
		client := x.client
		p.Unlock()
		defer p.Lock()
		switch f.Op {
		case "select":
			if _, e := client.SelectOutbound(ctx, &daemon.SelectOutboundRequest{GroupTag: f.Tag, OutboundTag: f.Member}); e != nil {
				return errors.New("切换出站失败")
			}
		case "test":
			if _, e := client.URLTest(ctx, &daemon.URLTestRequest{OutboundTag: f.Tag}); e != nil {
				return errors.New("测速启动失败")
			}
		case "list":
		default:
			return errors.New("出站操作无效")
		}
		stream, e := client.SubscribeGroups(ctx, &emptypb.Empty{})
		if e != nil {
			return errors.New("获取策略组失败")
		}
		groups, e := stream.Recv()
		if e != nil {
			return errors.New("获取策略组失败")
		}
		for _, g := range groups.Group {
			a := groupView{g.Tag, g.Selected, map[string]int32{}}
			for _, m := range g.Items {
				a.Items[m.Tag] = m.UrlTestDelay
			}
			result = append(result, a)
		}
	case *box.Box:
		manager := x.Outbound()
		if f.Op == "select" {
			out, _ := manager.Outbound(f.Tag)
			g, ok := out.(*group.Selector)
			if !ok || !g.SelectOutbound(f.Member) {
				return errors.New("切换出站失败")
			}
		}
		for _, o := range p.cfg.Outbounds {
			tag := str(o, "tag")
			out, _ := manager.Outbound(tag)
			g, ok := out.(adapter.OutboundGroup)
			if !ok {
				continue
			}
			a := groupView{tag, "", map[string]int32{}}
			if selected := g.Selected("tcp"); selected != nil {
				a.Selected = selected.Tag()
			}
			for _, m := range g.All() {
				a.Items[m] = 0
			}
			result = append(result, a)
		}
		if f.Op == "test" {
			out, ok := manager.Outbound(f.Tag)
			if !ok {
				return errors.New("出站不存在")
			}
			p.Unlock()
			defer p.Lock()
			var err error
			if g, ok := out.(*group.URLTest); ok {
				var delays map[string]uint16
				delays, err = g.URLTest(ctx)
				for _, g := range result {
					if g.Tag == f.Tag {
						for k, v := range delays {
							g.Items[k] = int32(v)
						}
					}
				}
			} else {
				var ms uint16
				ms, err = urltest.URLTest(ctx, "", out)
				if err == nil {
					send(w, Object{"Groups": result, "Delay": ms})
					return nil
				}
			}
			if err != nil {
				return errors.New("测速未成功")
			}
		}
	default:
		return errors.New("请先启动真实内核")
	}
	send(w, Object{"Groups": result})
	return nil
}
