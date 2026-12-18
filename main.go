package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	sb "github.com/sagernet/sing-box/log"
	"golang.org/x/crypto/bcrypt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed dist
var assets embed.FS

var adminName = regexp.MustCompile(`^[\p{L}0-9][\p{L}0-9._-]{2,31}$`)

type Panel struct {
	relaunch    chan struct{}
	channels    channels
	sending     chan struct{}
	nodes       []node
	fleet       map[string]nodeStatus
	nodeVersion string
	security
	operations
	tlsDefaults inboundDefaults
	sync.Mutex
	db                             *sql.DB
	demo, managed                  bool
	clientKeyFile                  string
	admin                          string
	hash                           []byte
	sessions                       map[string]time.Time
	attempts                       map[string][]time.Time
	checking                       int
	nextCleanup                    time.Time
	logs                           Journal
	core                           coreService
	binary, version, prefix        string
	retry                          time.Time
	bot                            botService
	cfg                            Config
	counts                         map[string]*counter
	usage, uploaded                map[string]int64
	active                         map[string]bool
	started                        int64
	last                           time.Time
	metric                         Metric
	cpuTotal, idle, sumUp, sumDown float64
	samples                        int
	historyCache                   map[int64]seriesWindow
}

func (p *Panel) flush() error { return p.writeLedger(nil) }
func (p *Panel) writeLedger(config *Config) error {
	data, _ := json.Marshal(p.usage)
	up, _ := json.Marshal(p.uploaded)
	ops, _ := json.Marshal(p.ledger)
	if config != nil {
		raw, err := json.Marshal(config)
		if err != nil {
			return err
		}
		_, err = p.db.Exec("INSERT INTO kv VALUES('usage',$1),('uploaded',$2),('ledger',$3),('config',$4)"+upsert, data, up, ops, raw)
		return err
	}
	_, err := p.db.Exec("INSERT INTO kv VALUES('usage',$1),('uploaded',$2),('ledger',$3)"+upsert, data, up, ops)
	return err
}
func initPanel(path string, demo bool) (*Panel, error) { return newPanel(path, demo, "", "", "") }
func newPanel(path string, demo bool, binary, prefix, domain string, seed ...string) (*Panel, error) {
	if !validPrefix(prefix) {
		return nil, errors.New("无效的面板子目录")
	}
	version := "1.14.9"
	if demo {
		binary = ""
	}
	if binary != "" {
		var err error
		version, err = binaryVersion(binary)
		if err != nil {
			return nil, err
		}
	}
	if demo {
		path = ":memory:"
	}
	db, err := openStore(path, false)
	if err != nil {
		return nil, err
	}
	initialized := false
	defer func() {
		if !initialized {
			db.Close()
		}
	}()
	p := &Panel{binary: binary, version: version, prefix: prefix, db: db, demo: demo, managed: !demo && installed(), admin: "admin", sessions: map[string]time.Time{}, attempts: map[string][]time.Time{}, cfg: initial(), counts: map[string]*counter{}, usage: map[string]int64{}, uploaded: map[string]int64{}}
	if domain != "" {
		p.cfg.Host = domain
	}
	imported, firstRun := false, false
	if demo {
		p.seed()
	} else {
		// Databases created before administrator renaming have no username row.
		err = db.QueryRow("SELECT v FROM kv WHERE k='username'").Scan(&p.admin)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if !adminName.MatchString(p.admin) {
			return nil, errors.New("管理员用户名无效")
		}
		err = db.QueryRow("SELECT v FROM kv WHERE k='password'").Scan(&p.hash)
		if err == sql.ErrNoRows {
			pass := os.Getenv("SINGUI_PASSWORD")
			if pass == "" {
				pass = secret(18)
				fmt.Println("SingUI /", p.admin, "初始密码（仅显示一次）", pass)
			}
			if len(pass) < 12 || len(pass) > 72 {
				return nil, errors.New("初始密码需为 12 至 72 字节")
			}
			p.hash, err = bcrypt.GenerateFromPassword([]byte(pass), 12)
			if err == nil {
				_, err = db.Exec("INSERT INTO kv VALUES('password',$1)", p.hash)
			}
		}
		if err != nil {
			return nil, err
		}
		for k, dst := range p.storedFields() {
			var raw []byte
			err = db.QueryRow("SELECT v FROM kv WHERE k=$1", k).Scan(&raw)
			if err == sql.ErrNoRows {
				if k == "config" {
					firstRun = true
				}
				if k == "config" && len(seed) > 0 && seed[0] != "" {
					p.cfg, err = readSeed(seed[0])
					if err != nil {
						return nil, err
					}
					imported = true
				}
				continue
			}
			if err != nil {
				return nil, err
			}
			if err = json.Unmarshal(raw, dst); err != nil {
				return nil, err
			}
		}
	}
	p.ensureLedger()
	if err = p.cfg.prepare(); err != nil {
		return nil, err
	}
	if err = p.rollover(time.Now()); err != nil {
		return nil, err
	}
	if err = p.loadBot(); err != nil {
		return nil, err
	}
	// The initial host is panel state even if the core cannot start yet.
	// A seed, in contrast, must only be committed after a successful import.
	if firstRun && !imported {
		if err = p.saveValue("config", p.cfg); err != nil {
			return nil, err
		}
	}
	if err = p.reload(p.cfg, imported); err != nil {
		if imported {
			return nil, err
		}
		p.logs.WriteMessage(sb.LevelError, err.Error())
		log.Print(err)
	}
	if demo && p.started > 0 {
		p.started -= 1256060
	}
	p.logs.WriteMessage(sb.LevelInfo, "SingUI 面板已启动")
	p.collect()
	initialized = true
	return p, nil
}
func (p *Panel) cleanupAuth(now time.Time) {
	if now.Before(p.nextCleanup) {
		return
	}
	p.nextCleanup = now.Add(time.Minute)
	for ip, attempts := range p.attempts {
		if len(attempts) == 0 || now.Sub(attempts[len(attempts)-1]) > time.Minute {
			delete(p.attempts, ip)
		}
	}
	for id, until := range p.sessions {
		if !now.Before(until) {
			delete(p.sessions, id)
		}
	}
	if !now.Before(p.PendingUntil) {
		p.Pending, p.PendingUntil = factor{}, time.Time{}
	}
}

func (p *Panel) auth(r *http.Request) bool {
	if p.demo {
		return true
	}
	cookie, err := r.Cookie("singui")
	return err == nil && time.Now().Before(p.sessions[cookie.Value])
}
func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func decode[T any](r *http.Request, dst *T) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	// Decode through the pointer so that an explicit null is distinguishable
	// from a legitimate object containing zero-valued fields.
	if err := d.Decode(&dst); err != nil {
		return err
	}
	if _, err := d.Token(); dst == nil || err != io.EOF {
		return errors.New("请提交单个 JSON 对象")
	}
	return nil
}
func (p *Panel) account(w http.ResponseWriter, r *http.Request, action string) {
	var data struct {
		Username, Password, New, Code, Op string
		Grant                             grant
	}
	if err := decode(r, &data); err != nil {
		http.Error(w, "账号信息格式无效", 400)
		return
	}
	if p.demo {
		http.Error(w, "演示模式无法更改账户", 400)
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	now := time.Now()
	recent := p.attempts[ip]
	for len(recent) > 0 && now.Sub(recent[0]) > time.Minute {
		recent = recent[1:]
	}
	if len(recent) >= 6 || p.checking >= 4 {
		http.Error(w, "尝试过于频繁，请稍后重试", 429)
		return
	}
	p.attempts[ip] = append(recent, now)
	if len(data.Password) > 72 {
		http.Error(w, "账号或密码不正确", 400)
		return
	}
	hash, admin := p.hash, p.admin
	p.checking++
	p.Unlock()
	err := bcrypt.CompareHashAndPassword(hash, []byte(data.Password))
	var replacement []byte
	var hashErr error
	if err == nil && data.Username == admin && action == "password" && len(data.New) >= 12 && len(data.New) <= 72 {
		replacement, hashErr = bcrypt.GenerateFromPassword([]byte(data.New), 12)
	}
	p.Lock()
	p.checking--
	// A logout or credential change may have completed during bcrypt.
	if action != "login" && !p.auth(r) {
		http.Error(w, "请先登录", 401)
		return
	}
	if err != nil || !bytes.Equal(hash, p.hash) || admin != p.admin || data.Username != admin {
		http.Error(w, "账号或密码不正确", 400)
		return
	}
	if action == "password" && (len(data.New) < 12 || len(data.New) > 72) {
		http.Error(w, "新密码需为 12 至 72 字节", 400)
		return
	}
	if hashErr != nil {
		http.Error(w, "密码更新失败", 500)
		return
	}
	if !p.secondFactor(w, action, data.Code) {
		return
	}
	delete(p.attempts, ip)
	if action == "token" {
		if err := p.tokenChange(w, data.Grant, data.Op); err != nil {
			http.Error(w, err.Error(), 400)
		}
		return
	}
	if action == "username" {
		if !adminName.MatchString(data.New) {
			http.Error(w, "用户名需为 3 至 32 个字符，以字母或数字开头，可包含点、下划线和短横线", 400)
			return
		}
		if data.New == p.admin {
			http.Error(w, "新用户名与当前用户名相同", 400)
			return
		}
		if _, err := p.db.Exec("INSERT INTO kv VALUES('username',$1)"+upsert, data.New); err != nil {
			http.Error(w, "用户名保存失败，请稍后重试", 500)
			return
		}
		p.admin = data.New
		p.Pending, p.PendingUntil = factor{}, time.Time{}
		clear(p.sessions)
		p.expireCookie(w, r)
		p.logs.WriteMessage(sb.LevelInfo, "管理员用户名已修改，所有会话已退出")
		send(w, true)
		return
	}
	if action == "password" {
		if _, e := p.db.Exec("UPDATE kv SET v=$1 WHERE k='password'", replacement); e != nil {
			http.Error(w, "密码保存失败，请稍后重试", 500)
			return
		}
		p.hash = replacement
		p.Pending, p.PendingUntil = factor{}, time.Time{}
		p.sessions = map[string]time.Time{}
	}
	sid := secret(32)
	now = time.Now()
	p.sessions[sid] = now.Add(12 * time.Hour)
	http.SetCookie(w, &http.Cookie{Name: "singui", Value: sid, Path: p.prefix + "/", HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode})
	p.logs.WriteMessage(sb.LevelInfo, "管理员已登录")
	send(w, true)
}
func (p *Panel) expireCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "singui", MaxAge: -1, Path: p.prefix + "/", HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode})
}
func (p *Panel) api(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if e != nil {
			http.Error(w, "请求体过大或不完整", 400)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	p.Lock()
	defer p.Unlock()
	action := r.PathValue("action")
	if action == "mcp" && r.Method == "POST" {
		if r.Header.Get("Authorization") == "" || !p.authorized(r, action) {
			http.Error(w, "Bearer token required", 401)
			return
		}
		p.mcp(w, r)
		return
	}
	if r.Method == "POST" && r.Header.Get("X-SingUI") != "1" {
		http.Error(w, "非法请求", 403)
		return
	}
	if p.clientKeyFile == "" && action == "login" && r.Method == "POST" {
		p.account(w, r, action)
		return
	}
	if !p.authorized(r, action) {
		http.Error(w, "请先登录", 401)
		return
	}
	if action == "panel-update" || action == "panel-check" {
		if p.demo {
			http.Error(w, "演示模式不支持在线更新", 403)
			return
		}
		p.Unlock()
		defer p.Lock()
		panelUpdateAPI(w, r, action, panelVersion, p.managed)
		return
	}
	if r.Method == "GET" {
		hours, _ := strconv.ParseInt(r.URL.Query().Get("hours"), 10, 64)
		if hours != 1 && hours != 168 {
			hours = 24
		}
		switch action {
		case "share":
			p.writeSubscription(w, r, true)
		case "defaults":
			defaults := initial()
			defaults.Version = p.cfg.Version
			defaults.Name = p.cfg.Name
			defaults.Host = p.cfg.Host
			defaults.Running = p.cfg.Running
			send(w, defaults)
		case "schema":
			send(w, apiSpec())
		case "health":
			send(w, p.health(hours))
		case "summary":
			send(w, p.nodeSummary(r, hours))
		case "user-targets":
			send(w, p.userTargets())
		case "fleet":
			send(w, p.fleetView())
		case "backup":
			if p.demo {
				http.Error(w, "演示模式无法导出数据库", 400)
				return
			}
			if p.flush() != nil {
				http.Error(w, "统计写入失败", 500)
				return
			}
			snap, e := snapshotDB(p.db)
			if e != nil {
				http.Error(w, "备份失败", 500)
				return
			}
			p.Unlock()
			defer p.Lock()
			w.Header().Set("Content-Disposition", "attachment; filename=singui-backup.json")
			send(w, snap)
		case "state", "metrics":
			s := p.status(hours)
			s["PanelVersion"] = panelVersion
			local := r.Header.Get("Authorization") == ""
			if local {
				s["Admin"] = p.admin
				s["Telegram"] = p.bot.public()
				s["Workspaces"] = p.workspaces()
				s["NodeVersion"] = p.nodeVersion
			}
			if action == "state" {
				s["Config"] = p.cfg
				s["SkippedLinks"] = p.cfg.skippedLinks()
				if local {
					s["TwoFactor"] = p.Factor.Key != ""
					s["Channels"] = p.channels.public()
					s["Nodes"] = p.nodeList()
					s["Tokens"] = p.grants()
				}
			}
			// Config is replaced as a unit. All mutable metrics have been copied.
			p.Unlock()
			defer p.Lock()
			send(w, s)
		case "inbound-defaults":
			d := p.inboundDefaults()
			if d.Domain == "" && d.Cert != "" && r.TLS != nil && hostOK(r.TLS.ServerName) {
				d.Domain = r.TLS.ServerName
			}
			send(w, d)
		case "activity":
			p.activity(w, r)
		case "logs":
			p.Unlock()
			defer p.Lock()
			send(w, p.logs.read())
		case "config":
			cfg, version := p.cfg, p.version
			active := cfg.allowedSet(p.usage)
			p.Unlock()
			defer p.Lock()
			data, e := cfg.renderActiveFor(active, version)
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			send(w, json.RawMessage(data))
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != "POST" {
		http.Error(w, "方法无效", 405)
		return
	}
	var err error
	switch action {
	case "parse-links":
		p.Unlock()
		defer p.Lock()
		previewLinks(w, r)
		return
	case "device", "clear-ips":
		err = p.manageAccess(action, r)
	case "balance":
		err = p.balance(w, r)
		if err == nil {
			return
		}
	case "route-test", "import-native":
		err = p.preview(w, r, action)
		if err == nil {
			return
		}
	case "source":
		err = p.readSource(w, r)
		if err == nil {
			return
		}
	case "node":
		err = p.manageNode(w, r)
		if err == nil {
			return
		}
	case "tgbackup":
		err = p.telegramBackup(w, r)
		if err == nil {
			return
		}
	case "channels":
		var v channels
		if decode(r, &v) != nil {
			err = errors.New("通知设置格式错误")
		} else {
			err = p.saveChannels(v)
		}
	case "channel-test":
		c := p.channels
		if p.demo || (!c.Mail && !c.Wechat && !c.Discord) {
			err = errors.New("请先启用并保存通知渠道")
		} else {
			p.Unlock()
			err = c.deliver("SingUI · 测试通知")
			p.Lock()
		}
	case "telegram":
		var config botSettings
		if decode(r, &config) != nil {
			err = errors.New("机器人配置格式无效")
		} else {
			err = p.saveBot(config)
		}
	case "tgtest":
		if p.bot.out == nil {
			err = errors.New("请先启用机器人")
		} else {
			p.sendBot("测试通知\n" + p.summary())
		}
	case "logout":
		if c, e := r.Cookie("singui"); e == nil {
			delete(p.sessions, c.Value)
		}
		p.expireCookie(w, r)
	case "password", "username", "enroll", "enable-otp", "disable-otp", "token":
		p.account(w, r, action)
		return
	case "apply", "create-user":
		var c Config
		if action == "create-user" {
			c, err = p.withNewUser(r)
		} else {
			err = decode(r, &c)
		}
		if err == nil {
			if c.Version != p.cfg.Version {
				http.Error(w, "配置已在其他窗口更改，请刷新后重试", 409)
				return
			}
			if err = c.prepare(); err == nil {
				err = c.validateLinkChanges(p.cfg)
			}
			if err == nil {
				err = p.checkInboundPorts(c)
			}
			if _, invalid := err.(portError); invalid {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
			if err == nil {
				c.Version++
				wasRunning := p.started != 0
				err = p.apply(c)
				if err == nil {
					if wasRunning != c.Running {
						p.notify("面板已将内核设为" + onOff(c.Running))
					} else {
						p.notify(fmt.Sprintf("面板配置已更新 · 版本 %d", c.Version))
					}
					p.logs.WriteMessage(sb.LevelInfo, fmt.Sprintf("已应用第 %d 版配置", c.Version))
				}
			}
		}
	case "running":
		var f struct{ Running *bool }
		if decode(r, &f) != nil || f.Running == nil {
			err = errors.New("请指定运行状态")
		} else {
			c := p.cfg
			c.Running = *f.Running
			c.Version++
			err = p.apply(c)
		}
	case "restart-panel":
		if p.demo || p.relaunch == nil {
			err = errors.New("当前运行模式不能重启面板")
		} else if err = p.flush(); err == nil {
			select {
			case p.relaunch <- struct{}{}:
			default:
			}
		}
	case "restart":
		c := p.cfg
		c.Running = true
		c.Version++
		err = p.reload(c, true)
		if err == nil {
			p.notify("面板已重启内核")
		}
	case "clear":
		p.logs.Lock()
		p.logs.lines = nil
		p.logs.Unlock()
	case "reset":
		err = p.resetUsage(r)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		p.logs.WriteMessage(sb.LevelError, err.Error())
		if action == "apply" || action == "create-user" || action == "restart" {
			p.notify("内核配置操作失败，请查看日志。")
		}
		http.Error(w, err.Error(), 400)
		return
	}
	send(w, true)
}
func (p *Panel) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/{action}", p.api)
	if p.clientKeyFile == "" {
		mux.HandleFunc("/api/remote/{id}/{revision}/{action}", p.remoteAPI)
		mux.HandleFunc("GET /ws", p.stream)
		dir, _ := fs.Sub(assets, "dist")
		mux.Handle("/", http.FileServerFS(dir))
	}
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		p.Lock()
		defer p.Unlock()
		if p.started == 0 && p.cfg.Running {
			http.Error(w, "not ready", 503)
			return
		}
		fmt.Fprintln(w, "ready")
	})
	mux.HandleFunc("GET /sub/{token}", p.sub)
	mux.HandleFunc("GET /sub/{token}/hwid-status", p.sub)
	var routed http.Handler = mux
	if p.prefix != "" {
		root := http.NewServeMux()
		root.Handle(p.prefix+"/", http.StripPrefix(p.prefix, mux))
		routed = root
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		if strings.HasPrefix(r.URL.Path, p.prefix+"/api/") || strings.HasPrefix(r.URL.Path, p.prefix+"/sub/") {
			// Do not block accounting or configuration changes on a slow reader.
			buf := &response{header: w.Header(), code: 200}
			routed.ServeHTTP(buf, r)
			w.WriteHeader(buf.code)
			buf.WriteTo(w)
			return
		}
		routed.ServeHTTP(w, r)
	})
}
func main() {
	addr := flag.String("listen", "127.0.0.1:3000", "HTTP listen address")
	path := flag.String("db", "singui.db", "SQLite database path or env:postgres")
	demo := flag.Bool("demo", false, "isolated simulation; no authentication, listeners or persistent data")
	binary := flag.String("core", "", "official sing-box executable")
	prefix := flag.String("base-path", "", "panel path, e.g. /private")
	cert := flag.String("tls-cert", "", "panel full chain")
	key := flag.String("tls-key", "", "panel private key")
	checkTLS := flag.Bool("check-tls", false, "verify the server certificate and key for -domain without starting services")
	domain := flag.String("domain", "", "initial node host")
	ipAccount := flag.String("issue-ip-cert", "", "issue a short-lived certificate for -domain using this ACME account key file")
	email := flag.String("acme-email", "", "optional ACME account contact")
	clientFile := flag.String("client-only", "", "HTTPS subnode mode with a management key digest file")
	convert := flag.Bool("import-config", false, "convert native sing-box files to a first-run configuration on stdout")
	dir := flag.String("core-directory", "", "original working directory of the imported core")
	seed := flag.String("seed", "", "initial configuration, used only when the database has no configuration")
	check := flag.Bool("check-core", false, "validate a core and optional initial configuration without starting services")
	export := flag.Bool("export-config", false, "export standalone configuration from the stopped database")
	backup := flag.String("backup", "", "export database to a new file")
	restore := flag.String("restore", "", "import backup into an empty database")
	updater := flag.Bool("update-service", false, "serve local requests to install verified SingUI releases")
	showVersion := flag.Bool("panel-version", false, "print the SingUI version")
	flag.Parse()
	syscall.Umask(0077)
	if *showVersion {
		fmt.Println(panelVersion)
		return
	}
	if *updater {
		log.Fatal(runUpdater())
	}
	if *backup != "" || *restore != "" {
		file := *backup
		if file == "" {
			file = *restore
		} else if *restore != "" {
			log.Fatal("请只选择一项操作")
		}
		if err := transferDB(*path, file, *backup != ""); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *ipAccount != "" {
		if err := issueIPCertificate(letsEncryptDirectory, ":80", *domain, *ipAccount, *email, *cert, *key); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *checkTLS {
		leaf, err := verifyPanelCertificate(*domain, *cert, *key)
		if err != nil {
			log.Fatal(err)
		}
		exact := 0
		if net.ParseIP(*domain) != nil {
			exact = 1 // IP verification requires an exact IP SAN.
		}
		for _, name := range leaf.DNSNames {
			if strings.EqualFold(name, *domain) {
				exact = 1
				break
			}
		}
		fmt.Println(exact, leaf.NotAfter.Unix())
		return
	}
	if *convert {
		raw, err := readNative(flag.Args())
		if err != nil {
			log.Fatal(err)
		}
		if *dir != "" {
			nativePaths(raw, *dir)
		}
		c, err := importNative(raw, *domain)
		if err != nil {
			log.Fatal(err)
		}
		if err = json.NewEncoder(os.Stdout).Encode(c); err != nil {
			log.Fatal(err)
		}
		fmt.Fprintf(os.Stderr, "已读取 %d 个面板入站、%d 名用户，原样保留 %d 个原生入站、%d 条原生路由规则。\n", len(c.Inbounds), len(c.Users), len(c.Native.Inbounds), len(c.Native.Rules))
		return
	}
	if *check || *export {
		version, err := binaryVersion(*binary)
		if err != nil {
			log.Fatal(err)
		}
		if *export {
			if err = exportConfig(*path, version); err != nil {
				log.Fatal(err)
			}
			return
		}
		c := initial()
		if *seed != "" {
			var err error
			if c, err = readSeed(*seed); err != nil {
				log.Fatal(err)
			}
		}
		p := &Panel{binary: *binary, version: version, counts: map[string]*counter{}}
		if _, err := p.build(c); err != nil {
			log.Fatal("内核无法加载此配置，请检查版本、配置格式及文件访问权限")
		}
		return
	}
	server := http.Server{Addr: *addr, ReadTimeout: 15 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: time.Minute}
	if *cert != "" || *key != "" {
		get, err := certificateLoader(*cert, *key)
		if err != nil {
			log.Fatal(err)
		}
		server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: get, ClientAuth: tls.RequestClientCert}
	}
	if *clientFile != "" {
		if *demo || server.TLSConfig == nil {
			log.Fatal("子节点需要 HTTPS 且不支持演示模式")
		}
		if _, err := readNodeKey(*clientFile); err != nil {
			log.Fatal(err)
		}
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	p, err := newPanel(*path, *demo, *binary, *prefix, *domain, *seed)
	if err != nil {
		log.Fatal(err)
	}
	if server.TLSConfig != nil {
		p.tlsDefaults.Domain = *domain
		p.tlsDefaults.Cert, err = filepath.Abs(*cert)
		if err != nil {
			log.Fatal(err)
		}
		p.tlsDefaults.Key, err = filepath.Abs(*key)
		if err != nil {
			log.Fatal(err)
		}
	}
	if *clientFile != "" {
		p.clientKeyFile = *clientFile
	} else {
		p.Lock()
		p.startBot()
		p.Unlock()
	}
	p.relaunch = make(chan struct{}, 1)
	server.Handler = p.handler()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		log.Printf("SingUI %s demo=%t", listener.Addr(), *demo)
		var e error
		if server.TLSConfig != nil {
			e = server.ServeTLS(listener, "", "")
		} else {
			e = server.Serve(listener)
		}
		if e != nil && e != http.ErrServerClosed {
			log.Print(e)
			cancel()
		}
	}()
	if p.clientKeyFile == "" {
		go p.watchNodes(ctx)
	}
	restart := false
	ticker := time.NewTicker(2 * time.Second)
	for {
		select {
		case <-p.relaunch:
			restart = true
			cancel()
		case <-ticker.C:
			p.tick()
		case <-ctx.Done():
			shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
			server.Shutdown(shutdown)
			done()
			p.Lock()
			if p.bot.cancel != nil {
				p.bot.cancel()
			}
			p.stop()
			p.collect()
			if err := p.flush(); err != nil {
				log.Print(err)
			}
			p.db.Close()
			p.Unlock()
			if restart {
				log.Fatal(syscall.Exec("/proc/self/exe", os.Args, os.Environ()))
			}
			return
		}
	}
}

type response struct {
	bytes.Buffer
	header http.Header
	code   int
}

func (w *response) Header() http.Header  { return w.header }
func (w *response) WriteHeader(code int) { w.code = code }
