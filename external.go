package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sagernet/sing-box/daemon"
	sb "github.com/sagernet/sing-box/log"
	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/credentials/insecure"
)

type coreService interface {
	Start() error
	Close() error
}

var releaseVersion = regexp.MustCompile(`^sing-box version ([0-9]+\.[0-9]+\.[0-9]+)$`)

func binaryVersion(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.Env = coreEnv()
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(output), "\n")
	match := releaseVersion.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil {
		return "", errors.New("sing-box 正式版版本号无效")
	}
	return match[1], nil
}

// Config and the per-process RPC secret are supplied through stdin, never argv.
type externalCore struct {
	client           daemon.StartedServiceClient
	binary           string
	legacy           bool
	data             []byte
	address, token   string
	logs             *Journal
	tracker          tracker
	proc             *exec.Cmd
	cancel           context.CancelFunc
	exited, finished chan struct{}
}

func (p *Panel) prepareExternal(c Config, raw []byte) (*externalCore, error) {
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, e
	}
	defer l.Close()
	x := &externalCore{binary: p.binary, logs: &p.logs, address: l.Addr().String(), token: secret(32), tracker: p.makeTracker(c), exited: make(chan struct{}), finished: make(chan struct{})}
	x.legacy = before(p.version, 14)
	if x.legacy {
		x.data = raw
	} else {
		var services []Object
		if raw := cfg["services"]; raw != nil {
			if json.Unmarshal(raw, &services) != nil {
				return nil, errors.New("原生服务格式无效")
			}
			for _, s := range services {
				if s["type"] == "api" || s["tag"] == "singui-local" {
					return nil, errors.New("原配置的 API 服务与面板计量接口冲突，未覆盖原配置")
				}
			}
		}
		cfg["services"], _ = json.Marshal(append(services, Object{"type": "api", "tag": "singui-local", "listen": "127.0.0.1", "listen_port": l.Addr().(*net.TCPAddr).Port, "secret": x.token}))
		x.data, _ = json.Marshal(cfg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, x.binary, "check", "-c", "stdin")
	cmd.Stdin = bytes.NewReader(x.data)
	cmd.Env = coreEnv()
	out, e := cmd.CombinedOutput()
	if e != nil {
		return nil, fmt.Errorf("sing-box 校验失败 %w · %s", e, strings.ReplaceAll(string(out), x.token, "***"))
	}
	return x, nil
}
func coreEnv() []string {
	return []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "NO_COLOR=1"}
}

type processLog struct {
	j      *Journal
	secret string
}

func (w processLog) Write(b []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		level := sb.LevelInfo
		if strings.Contains(line, "ERROR") || strings.Contains(line, "FATAL") {
			level = sb.LevelError
		} else if strings.Contains(line, "WARN") {
			level = sb.LevelWarn
		}
		w.j.WriteMessage(level, strings.ReplaceAll(line, w.secret, "***"))
	}
	return len(b), nil
}
func (x *externalCore) Start() error {
	ctx, cancel := context.WithCancel(context.Background())
	x.cancel = cancel
	cmd := exec.Command(x.binary, "run", "-c", "stdin")
	cmd.Env = coreEnv()
	cmd.Stdin = bytes.NewReader(x.data)
	cmd.Stdout = processLog{x.logs, x.token}
	cmd.Stderr = cmd.Stdout
	// Linux delivers Pdeathsig on termination of the creating thread.
	// Keep that thread alive until the child exits, including on reconfiguration.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	launched := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		e := cmd.Start()
		launched <- e
		if e == nil {
			cmd.Wait()
		}
		close(x.exited)
		cancel()
	}()
	if err := <-launched; err != nil {
		return err
	}
	x.proc = cmd
	if x.legacy {
		go func() { <-x.exited; close(x.finished) }()
		select {
		case <-x.exited:
			return errors.New("sing-box 启动失败，请检查监听地址和权限")
		case <-time.After(800 * time.Millisecond):
			return nil
		}
	}
	ready := make(chan error, 1)
	go func() { defer close(x.finished); x.subscribe(ctx, ready) }()
	var err error
	select {
	case err = <-ready:
	case <-ctx.Done():
		err = errors.New("sing-box 提前退出，请查看日志")
	case <-time.After(10 * time.Second):
		err = errors.New("等待 sing-box 启动超时")
	}
	if err != nil {
		x.Close()
	}
	return err
}
func (x *externalCore) Close() error {
	if x.proc == nil {
		return nil
	}
	x.proc.Process.Signal(syscall.SIGTERM)
	select {
	case <-x.exited:
	case <-time.After(3 * time.Second):
		x.proc.Process.Kill()
		<-x.exited
	}
	x.cancel()
	<-x.finished
	return nil
}

type connectionUsage struct {
	leave          func()
	u, i, o        *counter
	sent, received int64
}

func (a *connectionUsage) charge(sent, received int64) {
	for _, m := range []*counter{a.u, a.i, a.o} {
		if m != nil {
			m.up.Add(max(0, sent-a.sent))
			m.down.Add(max(0, received-a.received))
		}
	}
	a.sent = max(a.sent, sent)
	a.received = max(a.received, received)
}
func (a *connectionUsage) live(delta int64) {
	if a.o != nil {
		a.o.live.Add(delta)
	}
	if delta < 0 && a.leave != nil {
		a.leave()
	}
	if a.u != nil {
		a.u.live.Add(delta)
	}
	if a.i != nil {
		a.i.live.Add(delta)
	}
}
func (x *externalCore) subscribe(ctx context.Context, ready chan<- error) {
	conn, err := grpc.NewClient("passthrough:///"+x.address,
		grpc.WithNoProxy(), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(daemon.NewClientAuthUnaryInterceptor(x.token)),
		grpc.WithStreamInterceptor(daemon.NewClientAuthStreamInterceptor(x.token)),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(32<<20)),
		grpc.WithConnectParams(grpc.ConnectParams{Backoff: backoff.Config{BaseDelay: 50 * time.Millisecond, Multiplier: 1.5, Jitter: 0.1, MaxDelay: 500 * time.Millisecond}, MinConnectTimeout: time.Second}))
	if err != nil {
		ready <- err
		return
	}
	defer conn.Close()
	client := daemon.NewStartedServiceClient(conn)
	x.client = client
	// The API listener starts after all configured inbound listeners.
	stream, err := client.SubscribeConnections(ctx, &daemon.SubscribeConnectionsRequest{Interval: int64(500 * time.Millisecond)}, grpc.WaitForReady(true))
	if err != nil {
		ready <- err
		return
	}
	usage := map[string]*connectionUsage{}
	defer func() {
		for _, a := range usage {
			a.live(-1)
		}
	}()
	var once sync.Once
	for {
		batch, err := stream.Recv()
		if err != nil {
			once.Do(func() { ready <- err })
			if ctx.Err() == nil {
				x.logs.WriteMessage(sb.LevelWarn, "内核计量连接已断开")
			}
			return
		}
		for _, event := range batch.Events {
			a := usage[event.Id]
			meta := event.Connection
			switch event.Type {
			case daemon.ConnectionEventType_CONNECTION_EVENT_NEW:
				if meta == nil || a != nil {
					continue
				}
				name := x.tracker.userName(meta.Inbound, meta.User)
				a = &connectionUsage{i: x.tracker.ins[meta.Inbound], o: x.tracker.outs[meta.Outbound]}
				// Native inbounds can use the same account names independently.
				if a.i != nil {
					a.u = x.tracker.users[name]
				}
				a.charge(meta.UplinkTotal, meta.DownlinkTotal)
				if meta.ClosedAt == 0 {
					if a.u != nil && a.i != nil {
						var ok bool
						a.leave, ok = a.u.join(meta.Source, x.tracker.limits[name], meta.Inbound)
						if !ok {
							end, stop := context.WithTimeout(ctx, 2*time.Second)
							_, e := client.CloseConnection(end, &daemon.CloseConnectionRequest{Id: event.Id})
							stop()
							if e != nil {
								x.logs.WriteMessage(sb.LevelWarn, "超限连接关闭失败")
							}
						}
					}
					a.live(1)
					usage[event.Id] = a
				}
			case daemon.ConnectionEventType_CONNECTION_EVENT_UPDATE:
				if a != nil {
					a.charge(a.sent+event.UplinkDelta, a.received+event.DownlinkDelta)
				}
			case daemon.ConnectionEventType_CONNECTION_EVENT_CLOSED:
				if a == nil {
					continue
				}
				if meta != nil {
					a.charge(meta.UplinkTotal, meta.DownlinkTotal)
				}
				a.live(-1)
				delete(usage, event.Id)
			}
		}
		once.Do(func() { ready <- nil })
	}
}

// If accounting is lost, stop forwarding before attempting recovery.
func (p *Panel) checkProcess() {
	if x, ok := p.core.(*externalCore); ok {
		select {
		case <-x.finished:
			p.stop()
			p.logs.WriteMessage(sb.LevelError, "外部内核或计量服务退出")
			p.notify("外部内核或计量服务退出，正在尝试恢复。")
		default:
			return
		}
	}
	if p.binary != "" && p.core == nil && p.cfg.Running && time.Now().After(p.retry) {
		p.retry = time.Now().Add(time.Minute)
		if err := p.reload(p.cfg, false); err != nil {
			p.logs.WriteMessage(sb.LevelError, err.Error())
		} else {
			p.notify("外部内核已恢复运行。")
		}
	}
}
