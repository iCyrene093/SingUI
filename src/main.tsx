import { upgradeMarker } from "./PanelUpdate";
import { tr, english, switchLanguage } from "./i18n";
import {
  StrictMode,
  useState,
  useEffect,
  useLayoutEffect,
  useRef,
  useCallback,
  type FormEvent,
} from "react";
import { createRoot } from "react-dom/client";
import { version as panelVersion } from "../package.json";
import {
  LayoutDashboard,
  ArrowDownToLine,
  UsersRound,
  Rss,
  ArrowUpFromLine,
  Waypoints,
  Globe,
  Box,
  ScrollText,
  Settings,
  Search,
  Sun,
  Moon,
  PanelLeft,
  Bell,
  ChevronDown,
  ChevronRight,
  Plus,
  RefreshCw,
  Server,
  LogOut,
  Menu,
  Trash2,
  X,
  CheckCircle2,
  AlertCircle,
  Monitor,
  ArrowUpRight,
} from "lucide-react";
import {
  api,
  remoteMode,
  workspace,
  duration,
  newIn,
  newUser,
  validSeries,
  type State,
  type Config,
  type Dialog,
  type UI,
} from "./model";
import { Cards, Trend, Distribution } from "./charts";
import { Inbounds, Users, NetworkPage, Logs, System } from "./management";
import { Dialogs } from "./dialogs";
import "./style.css";
import { Nodes, Health } from "./Nodes";
import { pages } from "./model";
const icons = [
  LayoutDashboard,
  ArrowDownToLine,
  UsersRound,
  Rss,
  ArrowUpFromLine,
  Waypoints,
  Globe,
  Box,
  ScrollText,
  Settings,
  Server,
  Monitor,
];
const slugs = [
  "overview",
  "inbounds",
  "users",
  "subscriptions",
  "outbounds",
  "routing",
  "dns",
  "core",
  "logs",
  "settings",
  "nodes",
  "health",
];
const getPage = () => Math.max(0, slugs.indexOf(location.hash.slice(1)));
function Brand() {
  return (
    <div className="brand">
      <img src="./logo.svg" alt="" />
      SingUI
    </div>
  );
}
function Login({ refresh, notice }: { refresh: () => void; notice: string }) {
  const [error, set] = useState(""),
    [waiting, wait] = useState(false),
    [otp, challenge] = useState(false);
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    wait(true);
    try {
      const res = await api<{ RequiresOTP?: boolean }>(
        "login",
        Object.fromEntries(new FormData(e.currentTarget)),
      );
      if (res.RequiresOTP) {
        challenge(true);
        set("");
        return;
      }
      refresh();
    } catch (err) {
      set((err as Error).message);
    } finally {
      wait(false);
    }
  }
  return (
    <div className="login">
      <form className="card stack" onSubmit={submit}>
        <Brand />
        <div className="row between">
          <h2>{tr("登录管理面板")}</h2>
          <button type="button" className="link" onClick={switchLanguage}>
            {english ? "中文" : "English"}
          </button>
        </div>
        {notice && (
          <div className="loginNotice" role="status">
            <CheckCircle2 size={18} />
            {notice}
          </div>
        )}
        <label>
          {tr("用户名")}
          <input
            name="Username"
            autoComplete="username"
            required
            autoCapitalize="none"
            spellCheck={false}
            autoFocus
          />
        </label>
        <label>
          {tr("密码")}
          <input
            name="Password"
            type="password"
            autoComplete="current-password"
            required
          />
        </label>
        {otp && (
          <label>
            {tr("动态验证码或恢复码")}
            <input
              autoFocus
              name="Code"
              required
              autoComplete="one-time-code"
            />
          </label>
        )}
        {error && (
          <span className="danger" role="alert">
            {error}
          </span>
        )}
        <button disabled={waiting} className="btn primary">
          {tr("登录")}
        </button>
      </form>
    </div>
  );
}
// A metrics response omits Config. Validate its meter table against the
// exact configuration still on screen before replacing any live values.
function completeRemoteState(data: State, config: Config | null) {
  const meter = (id: string) => {
    const value = data.Usage?.[id];
    return (
      Number.isFinite(value?.Used) &&
      Number.isFinite(value?.Live) &&
      Number.isFinite(value?.Up)
    );
  };
  return (
    !!data.Remote &&
    Number.isInteger(data.Version) &&
    !!data.Metric &&
    [
      data.Metric.Time,
      data.Metric.CPU,
      data.Metric.Total,
      data.Metric.Memory,
      data.Metric.Up,
      data.Metric.Down,
    ].every(Number.isFinite) &&
    validSeries(data.Series) &&
    !!data.Usage &&
    !!config &&
    config.Version === data.Version &&
    Array.isArray(config.Inbounds) &&
    Array.isArray(config.Users) &&
    Array.isArray(config.Outbounds) &&
    Array.isArray(config.Rules) &&
    Array.isArray(config.DNS?.servers) &&
    config.Users.every((u) => Array.isArray(u?.Inbounds) && meter(u.ID)) &&
    config.Inbounds.every((i) => i && meter(i.ID))
  );
}

function App() {
  const [s, set] = useState<State | null>(null),
    [login, auth] = useState<string | null>(null),
    [page, navigate] = useState(getPage),
    [hours, setHours] = useState(24),
    [dark, theme] = useState(() => localStorage.singtheme !== "light"),
    [collapsed, fold] = useState(false),
    [mobile, drawer] = useState(false),
    [popup, pop] = useState(""),
    [dialog, open] = useState<Dialog | null>(null),
    [msg, notify] = useState(""),
    [busy, lock] = useState(false),
    [refreshing, spin] = useState(false),
    [offline, fail] = useState("");
  const tid = useRef<number>(0),
    request = useRef<AbortController | null>(null),
    loadedConfig = useRef<Config | null>(null),
    nodesVersion = useRef<string | undefined>(undefined),
    working = useRef(false);
  const toast = (str: string) => {
    notify(str);
    clearTimeout(tid.current);
    tid.current = window.setTimeout(() => notify(""), 3400);
  };
  const load = useCallback(
    async (full = true) => {
      if (!full && request.current) return;
      request.current?.abort();
      const controller = new AbortController();
      const { signal } = controller;
      request.current = controller;
      try {
        full = full || !loadedConfig.current;
        let data = await api<State>(
          (full ? "state" : "metrics") + "?hours=" + hours,
          undefined,
          signal,
        );
        if (
          !full &&
          (loadedConfig.current?.Version !== data.Version ||
            nodesVersion.current !== data.NodeVersion)
        ) {
          full = true;
          data = await api<State>("state?hours=" + hours, undefined, signal);
        }
        if (signal.aborted) return;
        if (
          remoteMode &&
          !completeRemoteState(data, full ? data.Config : loadedConfig.current)
        )
          throw Error("受管面板状态不完整，请检查节点版本");
        if (full) loadedConfig.current = data.Config;
        nodesVersion.current = data.NodeVersion;
        set((prev) => ({ ...prev, ...data }));
        fail("");
        auth(null);
      } catch (e) {
        if (!signal.aborted) fail((e as Error).message || "连接失败");
      } finally {
        if (request.current === controller) request.current = null;
      }
    },
    [hours],
  );
  const signOut = useCallback((message = "") => {
    request.current?.abort();
    request.current = null;
    loadedConfig.current = null;
    set(null);
    auth(message);
    open(null);
    pop("");
    drawer(false);
    notify("");
  }, []);
  useEffect(() => {
    const unauthorized = () => {
      const requested = Number(sessionStorage.getItem(upgradeMarker));
      sessionStorage.removeItem(upgradeMarker);
      if (!remoteMode && Date.now() - requested < 900000) location.reload();
      else signOut();
    };
    const change = () => {
      navigate(getPage());
      window.scrollTo(0, 0);
      drawer(false);
      open(null);
      pop("");
    };
    const keys = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        open({ kind: "search" });
      }
      if (e.key === "Escape") {
        pop("");
        drawer(false);
      }
    };
    const close = () => pop("");
    window.addEventListener("unauthorized", unauthorized);
    window.addEventListener("hashchange", change);
    window.addEventListener("keydown", keys);
    window.addEventListener("click", close);
    return () => {
      window.removeEventListener("unauthorized", unauthorized);
      window.removeEventListener("hashchange", change);
      window.removeEventListener("keydown", keys);
      window.removeEventListener("click", close);
    };
  }, []);
  useEffect(() => {
    if (login !== null) return;
    load();
    const refresh = () => {
      if (!document.hidden && !working.current) load(false);
    };
    const t = setInterval(refresh, 5000);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      document.removeEventListener("visibilitychange", refresh);
      clearInterval(t);
      request.current?.abort();
      request.current = null;
    };
  }, [load, login]);
  useLayoutEffect(() => {
    document.documentElement.dataset.theme = dark ? "dark" : "light";
    document
      .querySelector('meta[name="theme-color"]')
      ?.setAttribute("content", dark ? "#0b0e14" : "#f5f7fb");
  }, [dark]);
  useEffect(() => {
    document.title =
      tr(pages[page]) + (s?.Remote ? " · " + s.Remote.Name : "") + " · SingUI";
  }, [page, s?.Remote?.Name]);
  function go(name: string) {
    if (remoteMode && name === "节点管理") {
      location.assign("./#nodes");
      return;
    }
    location.hash = slugs[pages.indexOf(name)];
    drawer(false);
    open(null);
    pop("");
  }
  async function action(url: string, body: unknown = {}, text = "操作成功") {
    if (working.current) return;
    working.current = true;
    lock(true);
    try {
      await api(url, body);
      if (url === "username" || url === "logout") {
        signOut(url === "username" ? text : "");
        return;
      }
      await load();
      open(null);
      toast(text);
    } catch (e) {
      if (
        dialog &&
        (url === "apply" || url === "username" || url === "password")
      )
        throw e;
      toast("错误 · " + (e as Error).message);
    } finally {
      working.current = false;
      lock(false);
    }
  }
  const apply = (c: Config, text = "配置已保存") => action("apply", c, text);
  if (login !== null)
    return <Login notice={login} refresh={() => auth(null)} />;
  if (!s)
    return (
      <div className="login">
        <div className="stack">
          <Brand />
          {remoteMode && (
            <a className="link" href="./#nodes">
              返回节点管理
            </a>
          )}
          {offline && <span className="danger">{offline}</span>}
          {offline ? (
            <button className="btn" onClick={() => load()}>
              连接失败，重新连接
            </button>
          ) : (
            <RefreshCw className="spin" />
          )}
        </div>
      </div>
    );
  const ui: UI = { s, go, open, apply, action, toast, busy },
    c = s.Config;
  const trigger = (key: string) => (e: React.MouseEvent) => {
    e.stopPropagation();
    pop(popup === key ? "" : key);
  };
  function create() {
    if (page === 8)
      return open({
        kind: "confirm",
        title: "清空日志？",
        message: "将删除内存中的所有日志。",
        run: () => action("clear"),
      });
    if (page <= 1) {
      return open({ kind: "in", item: newIn() });
    }
    if (page <= 3) return open({ kind: "user", item: newUser() });
    if (page === 5)
      return open({
        kind: "rule",
        item: {
          Field: "domain_suffix",
          Value: "",
          Enabled: true,
          Target: "direct",
        },
      });
    open({
      kind: page === 4 ? "out" : "dns",
      item:
        page === 4
          ? { tag: "", type: "socks", server: "", server_port: 1080 }
          : { tag: "", type: "udp", server: "", server_port: 53 },
    });
  }
  return (
    <div
      className={
        "app " +
        (collapsed ? "collapsed " : "") +
        (mobile ? "mobileOpen" : "") +
        (busy ? " pending" : "")
      }
    >
      {mobile && <div className="shade" onClick={() => drawer(false)} />}
      <aside>
        <a href="#overview" onClick={() => go(pages[0])}>
          <Brand />
        </a>
        <nav>
          {["工作空间", "网络配置", "系统管理"].map((name, j) => (
            <div key={j} className="group">
              <small>{tr(name)}</small>
              {pages.map((p, i) => {
                const Icon = icons[i];
                return (
                  (i < 4 || i === 10 || i === 11 ? 0 : i < 7 ? 1 : 2) === j && (
                    <a
                      href={
                        remoteMode && i === 10 ? "./#nodes" : "#" + slugs[i]
                      }
                      key={p}
                      title={tr(p)}
                      aria-current={page === i ? "page" : undefined}
                      className={page === i ? "active" : ""}
                      onClick={() => drawer(false)}
                    >
                      <Icon size={19} />
                      <span>{tr(p)}</span>
                    </a>
                  )
                );
              })}
            </div>
          ))}
        </nav>
        <div className="sidefoot">
          <button
            className="core"
            title={tr("核心管理")}
            onClick={() => go("核心管理")}
          >
            <div className="row">
              <Box size={19} />
              <b>sing-box</b>
              <ChevronRight size={15} />
            </div>
            <div className="row">
              <i className={"dot " + (s.Started ? "" : "off")} />v
              {s.CoreVersion}
            </div>
            <svg viewBox="0 0 200 55" preserveAspectRatio="none">
              {Array.from({ length: 17 }, (_, i) => (
                <path
                  key={i}
                  d={
                    "M-2 " +
                    (22 + i * 2.3) +
                    " Q50 " +
                    (53 - i * 1.2) +
                    " 99 " +
                    (31 + i * 0.45) +
                    " T205 " +
                    (4 + i * 3.4)
                  }
                  fill="none"
                  stroke="#589aff"
                  opacity=".33"
                  strokeWidth=".75"
                />
              ))}
            </svg>
          </button>
          <small>
            SingUI{" "}
            {s.PanelVersion
              ? "v" + s.PanelVersion
              : !s.Remote
                ? "v" + panelVersion.replace("-alpha", "alpha")
                : ""}{" "}
            {s.Demo && <span>{tr("演示模式")}</span>}
          </small>
        </div>
      </aside>
      <main>
        <header>
          <button
            className="icon desktop"
            title="切换侧栏"
            onClick={() => fold(!collapsed)}
          >
            <PanelLeft />
          </button>
          <button
            className="icon mobile"
            title="菜单"
            onClick={() => drawer(true)}
          >
            <Menu />
          </button>
          <div className="divider" />
          <div className="relative">
            <button className="row server" onClick={trigger("server")}>
              <Server size={17} />
              {s.Remote?.Name || c.Name}
              <ChevronDown size={14} />
            </button>
            {popup === "server" && (
              <div className="dropdown left nodePicker">
                <b>{c.Host}</b>
                {s.Remote && (
                  <a href="./#overview">
                    <Server />
                    {tr("返回本机")}
                  </a>
                )}
                {s.Workspaces?.filter(
                  (n) => n.Enabled && n.ID !== s.Remote?.ID,
                ).map((n) => (
                  <a key={n.ID} href={workspace(n)} title={n.URL}>
                    <Server />
                    {n.Name}
                  </a>
                ))}
                <button onClick={() => go("节点管理")}>
                  <Server />
                  {tr("节点管理")}
                </button>
                <button onClick={() => go("核心管理")}>
                  <Monitor />
                  {tr("查看内核")}
                </button>
                <button onClick={() => go("面板设置")}>
                  <Settings />
                  {tr("服务器设置")}
                </button>
              </div>
            )}
          </div>
          <div className="spacer" />
          <button className="quick" onClick={() => open({ kind: "search" })}>
            <Search size={16} />
            <span>{tr("快速搜索")}</span>
            <kbd>{/Mac/.test(navigator.platform) ? "⌘" : "Ctrl"} K</kbd>
          </button>
          <button
            className="icon"
            title={tr("切换主题")}
            aria-label={dark ? "切换到浅色模式" : "切换到暗色模式"}
            onClick={() => {
              localStorage.singtheme = dark ? "light" : "dark";
              theme(!dark);
            }}
          >
            {dark ? <Sun /> : <Moon />}
          </button>
          <button
            title="通知"
            className="icon relative"
            onClick={() => open({ kind: "notifications" })}
          >
            <Bell />
            {(offline || !s.Started || !sessionStorage.read) && (
              <i className="notice" />
            )}
          </button>
          <div className="divider" />
          <div className="relative">
            <button
              className="row profile"
              onClick={trigger("admin")}
              aria-label={`管理员 ${s.Admin}`}
              title={s.Admin}
            >
              <span className="avatar">
                {Array.from(s.Admin)[0]?.toUpperCase()}
              </span>
              <b>{s.Admin}</b>
              <ChevronDown size={14} />
            </button>
            {popup === "admin" && (
              <div className="dropdown">
                <button onClick={switchLanguage}>
                  {english ? "简体中文" : "English"}
                </button>
                <button onClick={() => go("面板设置")}>
                  <Settings />
                  {tr("面板设置")}
                </button>
                <a
                  href="https://sing-box.sagernet.org/zh/"
                  target="_blank"
                  rel="noreferrer"
                >
                  <ArrowUpRight />
                  {tr("sing-box 文档")}
                </a>
                {!s.Demo && (
                  <button onClick={() => action("logout")}>
                    <LogOut />
                    {tr("退出登录")}
                  </button>
                )}
              </div>
            )}
          </div>
        </header>
        {s.LegacyCore && (
          <div className="card pad" role="status">
            sing-box {s.CoreVersion} 兼容模式 ·
            此版本不支持连接计量、在线统计或流量配额，用户到期管理仍然有效。
          </div>
        )}
        <div className="content">
          {s.Remote && (
            <div className="row flexline remoteBar">
              <Server size={17} />
              <strong>
                {tr("远程管理")} · {s.Remote.Name}
              </strong>
              <span>{s.Remote.URL}</span>
              <div className="spacer" />
              <a className="link" href="./#nodes">
                {tr("返回节点管理")}
              </a>
            </div>
          )}
          {offline && <div className="warning">{offline} · 正在重试…</div>}
          <div className="title row">
            <h1>{tr(pages[page])}</h1>
            {page === 0 && (
              <>
                <span className={"status " + (s.Started ? "" : "stopped")}>
                  <i className={"dot " + (s.Started ? "" : "off")} />
                  {tr(s.Started ? "运行正常" : "已停止")}
                </span>
                {s.Started > 0 && (
                  <span className="uptime">
                    {tr("已运行")} {duration(s.Started)}
                  </span>
                )}
              </>
            )}
            <div className="spacer" />
            <button
              title={tr("刷新")}
              aria-label={tr("刷新")}
              className="btn refresh"
              onClick={async () => {
                spin(true);
                await load();
                setTimeout(() => spin(false), 550);
              }}
            >
              <RefreshCw className={refreshing ? "spin" : ""} />
            </button>
            {(page < 7 || page === 8) && (
              <button
                className={"btn " + (page === 8 ? "" : "primary")}
                onClick={create}
              >
                {page === 8 ? <Trash2 /> : <Plus />}
                {
                  [
                    "新建入站",
                    "新建入站",
                    "添加用户",
                    "添加用户",
                    "新建出站",
                    "新建规则",
                    "添加 DNS",
                    "",
                    "清空日志",
                  ].map(tr)[page]
                }
              </button>
            )}
          </div>
          {page === 0 && (
            <>
              <Cards s={s} />
              <div className="charts">
                <Trend s={s} hours={hours} setHours={setHours} />
                <Distribution s={s} />
              </div>
            </>
          )}
          {page <= 1 ? (
            <Inbounds ui={ui} key={page} home={page === 0} />
          ) : page <= 3 ? (
            <Users ui={ui} sub={page === 3} key={page} />
          ) : page <= 6 ? (
            <NetworkPage ui={ui} page={pages[page]} />
          ) : page === 8 ? (
            <Logs ui={ui} />
          ) : page === 10 ? (
            remoteMode ? (
              <a className="link" href="./#nodes">
                返回节点管理
              </a>
            ) : (
              <Nodes ui={ui} reload={load} />
            )
          ) : page === 11 ? (
            <Health ui={ui} />
          ) : (
            <System ui={ui} key={page + "-" + c.Version} core={page === 7} />
          )}
        </div>
      </main>
      {dialog && (
        <Dialogs ui={ui} d={dialog} key={dialog.kind + dialog.item?.ID} />
      )}
      {msg && (
        <div role="status" className="toast" onClick={() => notify("")}>
          {msg.startsWith("错误") ? <AlertCircle /> : <CheckCircle2 />}
          {msg}
          <X size={15} />
        </div>
      )}
    </div>
  );
}
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);

if (
  "serviceWorker" in navigator &&
  window.isSecureContext &&
  document.querySelector('link[rel="manifest"]')
) {
  navigator.serviceWorker.register("./sw.js", { scope: "./" }).catch(() => {});
}
