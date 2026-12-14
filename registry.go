package main

import (
	"context"
	_ "github.com/mattn/go-sqlite3"
	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport"
	"github.com/sagernet/sing-box/dns/transport/local"
	"github.com/sagernet/sing-box/protocol/anytls"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/group"
	"github.com/sagernet/sing-box/protocol/http"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/mixed"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/socks"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/tuic"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"
)

func coreContext() context.Context {
	i, o, d := inbound.NewRegistry(), outbound.NewRegistry(), dns.NewTransportRegistry()
	vless.RegisterInbound(i)
	vless.RegisterOutbound(o)
	vmess.RegisterInbound(i)
	vmess.RegisterOutbound(o)
	shadowsocks.RegisterInbound(i)
	shadowsocks.RegisterOutbound(o)
	trojan.RegisterInbound(i)
	trojan.RegisterOutbound(o)
	anytls.RegisterInbound(i)
	anytls.RegisterOutbound(o)
	socks.RegisterInbound(i)
	socks.RegisterOutbound(o)
	http.RegisterInbound(i)
	http.RegisterOutbound(o)
	mixed.RegisterInbound(i)

	tuic.RegisterInbound(i)
	tuic.RegisterOutbound(o)
	hysteria2.RegisterInbound(i)
	hysteria2.RegisterOutbound(o)
	direct.RegisterInbound(i)
	direct.RegisterOutbound(o)
	group.RegisterSelector(o)
	group.RegisterURLTest(o)
	transport.RegisterTCP(d)
	transport.RegisterUDP(d)
	transport.RegisterTLS(d)
	transport.RegisterHTTPS(d)
	local.RegisterTransport(d)
	return box.Context(context.Background(), i, o, endpoint.NewRegistry(), d, service.NewRegistry(), certificate.NewRegistry())
}
