import { Telegram } from "./Telegram";
import { useState, useEffect, type ReactNode } from "react";
import {
  Search,
  ChevronRight,
  ArrowUp,
  ArrowDown,
  ArrowRight,
  Ellipsis,
  Trash2,
  PencilLine,
  RotateCcw,
  UserPlus,
  Copy,
  Inbox,
  QrCode,
  Download,
  FileJson,
  Send,
  Shield,
  Zap,
  Hexagon,
  Boxes,
  Network,
  Globe,
  Code2,
  Play,
  Square,
  RefreshCw,
  KeyRound,
  Upload,
  Check,
  UsersRound,
} from "lucide-react";
import {
  api,
  available,
  bytes,
  duration,
  names,
  matches,
  label,
  download,
  newIn,
  newUser,
  type User,
  type Inbound,
  type UI,
  type Entry,
} from "./model";

export function Toggle({
  on,
  click,
  label,
}: {
  on: boolean;
  click: () => void;
  label: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      onClick={click}
      className={"toggle " + (on ? "on" : "")}
    >
      <span />
    </button>
  );
}
export function Empty({ children }: { children: ReactNode }) {
  return (
    <div className="empty">
      <Inbox size={32} />
      {children}
    </div>
  );
}
export function SearchBox({
  value,
  set,
  placeholder,
}: {
  value: string;
  set: (v: string) => void;
  placeholder: string;
}) {
  return (
    <label className="fieldSearch">
      <Search size={17} />
      <input
        placeholder={placeholder}
        value={value}
        onChange={(e) => set(e.target.value)}
      />
    </label>
  );
}
export function InIcon({ type }: { type: string }) {
  const Icon =
    (
      {
        vless: Shield,
        hysteria2: Zap,
        trojan: Hexagon,
        shadowsocks: Send,
        vmess: Boxes,
      } as Record<string, typeof Shield>
    )[type] || Network;
  return (
    <span className={"tile " + type}>
      <Icon size={18} />
    </span>
  );
}
export function Inbounds({ ui, home = false }: { ui: UI; home?: boolean }) {
  const { open, apply, s, go } = ui,
    c = s.Config;
  const [q, set] = useState(""),
    [filter, by] = useState(""),
    [menu, show] = useState("");
  useEffect(() => {
    const clear = () => show("");
    window.addEventListener("click", clear);
    return () => window.removeEventListener("click", clear);
  }, []);
  const rows = home
    ? c.Inbounds.slice(0, 5)
    : c.Inbounds.filter(
        (i) =>
          matches(q, i.Name, i.Type, i.Port, i.Host) &&
          (!filter || i.Type === filter),
      );
  function update(i: Inbound) {
    return apply({
      ...c,
      Inbounds: c.Inbounds.map((v) => (v.ID === i.ID ? i : v)),
    });
  }
  function remove(i: Inbound) {
    const users = c.Users.map((u) => ({
      ...u,
      Inbounds: u.Inbounds.filter((id) => id !== i.ID),
    })).filter((u) => u.Inbounds.length);
    open({
      kind: "confirm",
      title: "删除 " + i.Name + "？",
      message:
        "将解除关联，并删除仅绑定此入站的 " +
        (c.Users.length - users.length) +
        " 个用户。此操作无法撤销。",
      run: () =>
        apply({
          ...c,
          Users: users,
          Inbounds: c.Inbounds.filter((v) => v.ID !== i.ID),
        }),
    });
  }
  return (
    <section className="card tablecard">
      {home ? (
        <div className="row between tablehead">
          <h2>入站列表</h2>
          <button className="link" onClick={() => go("入站管理")}>
            查看全部
            <ArrowRight size={15} />
          </button>
        </div>
      ) : (
        <div className="row tools">
          <SearchBox value={q} set={set} placeholder="搜索名称、协议或端口" />
          <select value={filter} onChange={(e) => by(e.target.value)}>
            <option value="">全部协议</option>
            {Object.entries(names).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </select>
          <small>共 {rows.length} 条</small>
        </div>
      )}
      <div className="scroll">
        <table>
          <thead>
            <tr>
              {[
                "入站名称",
                "协议",
                "端口",
                "在线用户",
                "已用流量",
                "启用",
                "操作",
              ].map((k) => (
                <th key={k}>{k}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((i) => {
              const users = c.Users.filter((u) => u.Inbounds.includes(i.ID));
              const edit = () => open({ kind: "in", item: i });
              return (
                <tr key={i.ID}>
                  <td>
                    <button className="row name" onClick={edit}>
                      <InIcon type={i.Type} />
                      {i.Name}
                    </button>
                  </td>
                  <td>
                    <span className={"badge " + i.Type}>{names[i.Type]}</span>
                  </td>
                  <td>{i.Port}</td>
                  <td>
                    <button
                      onClick={() => open({ kind: "members", item: i })}
                      className="row usercount"
                    >
                      <i
                        className={
                          "dot " +
                          (users.some((u) => s.Usage[u.ID].Live) ? "" : "off")
                        }
                      />
                      {users.filter((u) => s.Usage[u.ID].Live).length}
                      <span>/ {users.length}</span>
                    </button>
                  </td>
                  <td
                    title={
                      "上传 " +
                      bytes(s.Usage[i.ID].Up) +
                      " · 下载 " +
                      bytes(s.Usage[i.ID].Used - s.Usage[i.ID].Up)
                    }
                  >
                    {bytes(s.Usage[i.ID].Used, 1)}
                  </td>
                  <td>
                    <Toggle
                      label={"启用 " + i.Name}
                      on={i.Enabled}
                      click={() => update({ ...i, Enabled: !i.Enabled })}
                    />
                  </td>
                  <td>
                    <div className="row operations">
                      {!home && (
                        <button title="编辑" onClick={edit}>
                          <PencilLine size={16} />
                        </button>
                      )}
                      <button
                        title="更多操作"
                        aria-label={i.Name + " 更多操作"}
                        onClick={(e) => {
                          e.stopPropagation();
                          const b = e.currentTarget.getBoundingClientRect();
                          const popup = document.getElementById("inmenu")!;
                          popup.style.top =
                            Math.min(b.bottom + 4, innerHeight - 254) + "px";
                          popup.style.right =
                            Math.max(8, innerWidth - b.right) + "px";
                          show(menu === i.ID ? "" : i.ID);
                        }}
                      >
                        <Ellipsis size={20} />
                      </button>
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {!rows.length && (
        <Empty>
          {c.Inbounds.length ? "未找到匹配的入站" : "暂无入站，请新建入站"}
        </Empty>
      )}
      <div className="dropdown" id="inmenu" hidden={!menu}>
        {rows
          .filter((i) => i.ID === menu)
          .map((i) => (
            <div key={i.ID}>
              <button onClick={() => open({ kind: "in", item: i })}>
                <PencilLine />
                编辑入站
              </button>
              <button
                onClick={() => open({ kind: "user", item: newUser(i.ID) })}
              >
                <UserPlus />
                添加用户
              </button>
              <button onClick={() => open({ kind: "members", item: i })}>
                <UsersRound />
                管理用户
              </button>
              <button
                onClick={() =>
                  open({
                    kind: "in",
                    item: {
                      ...i,
                      ID: newIn().ID,
                      Name: i.Name + "-副本",
                      Private: "",
                      ShortID: "",
                      Port: 0,
                    },
                  })
                }
              >
                <Copy />
                复制入站
              </button>
              <button onClick={() => reset(ui, i)}>
                <RotateCcw />
                重置流量
              </button>
              <button className="danger" onClick={() => remove(i)}>
                <Trash2 />
                删除入站
              </button>
            </div>
          ))}
      </div>
    </section>
  );
}
function reset(ui: UI, item: Inbound | User) {
  ui.open({
    kind: "confirm",
    title: "重置流量？",
    message: "将清零 " + item.Name + " 的累计流量，其他统计不受影响。",
    run: () => ui.action("reset", { ID: item.ID }),
  });
}
export function Users({ ui, sub }: { ui: UI; sub: boolean }) {
  const { s, open, apply } = ui,
    c = s.Config;
  const [q, set] = useState(""),
    [filter, by] = useState("");
  const [page, turn] = useState(0),
    [status, choose] = useState("");
  const rows = c.Users.filter(
    (u) =>
      matches(q, u.Name, u.UUID) &&
      (!filter || u.Inbounds.includes(filter)) &&
      (!status || available(u, s) === status),
  );
  const count = Math.ceil(rows.length / 12),
    current = Math.max(0, Math.min(page, count - 1));
  useEffect(() => turn(0), [q, filter, status]);
  const update = (u: User) =>
    apply({ ...c, Users: c.Users.map((v) => (v.ID === u.ID ? u : v)) });
  return (
    <section className="card tablecard">
      <div className="row tools">
        <SearchBox value={q} set={set} placeholder="搜索用户名或 UUID" />
        <select value={filter} onChange={(e) => by(e.target.value)}>
          <option value="">全部入站</option>
          {c.Inbounds.map((i) => (
            <option key={i.ID} value={i.ID}>
              {i.Name}
            </option>
          ))}
        </select>
        <select
          aria-label="用户状态"
          value={status}
          onChange={(e) => choose(e.target.value)}
        >
          <option value="">全部状态</option>
          {["在线", "离线", "已停用", "已过期", "已超额"].map((v) => (
            <option key={v}>{v}</option>
          ))}
        </select>
        <small>共 {rows.length} 人</small>
      </div>
      <div className="scroll">
        <table>
          <thead>
            <tr>
              <th>用户名</th>
              <th>关联入站</th>
              <th>状态</th>
              <th>流量 / 配额</th>
              <th>到期时间</th>
              {!sub && <th>启用</th>}
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {rows.slice(current * 12, current * 12 + 12).map((u) => {
              const status = available(u, s);
              return (
                <tr key={u.ID}>
                  <td>
                    <button
                      className="name"
                      onClick={() =>
                        open({ kind: sub ? "share" : "user", item: u })
                      }
                    >
                      {u.Name}
                    </button>
                  </td>
                  <td>
                    {c.Inbounds.filter((i) => u.Inbounds.includes(i.ID))
                      .map((i) => i.Name)
                      .join("、")}
                  </td>
                  <td>
                    <span
                      className={
                        "badge " +
                        (status === "在线"
                          ? "good"
                          : status === "离线"
                            ? "neutral"
                            : "warn")
                      }
                    >
                      {status}
                    </span>
                  </td>
                  <td
                    title={
                      "上传 " +
                      bytes(s.Usage[u.ID].Up) +
                      " · 下载 " +
                      bytes(s.Usage[u.ID].Used - s.Usage[u.ID].Up)
                    }
                  >
                    {bytes(s.Usage[u.ID].Used, 1)}{" "}
                    <small>/ {u.Quota ? u.Quota + " GB" : "不限"}</small>
                  </td>
                  <td>{u.Expiry || "长期有效"}</td>
                  {!sub && (
                    <td>
                      <Toggle
                        label={"启用 " + u.Name}
                        on={u.Enabled}
                        click={() => update({ ...u, Enabled: !u.Enabled })}
                      />
                    </td>
                  )}
                  <td>
                    <div className="row operations">
                      <button
                        title="订阅与分享"
                        onClick={() => open({ kind: "share", item: u })}
                      >
                        <QrCode />
                        {sub && "订阅链接"}
                      </button>
                      {sub ? (
                        <button
                          title="重置订阅地址"
                          onClick={() =>
                            open({
                              kind: "confirm",
                              title: "重置订阅地址？",
                              message:
                                "旧订阅地址将立即失效，已下载的节点凭据不变。",
                              run: () => update({ ...u, Token: "" }),
                            })
                          }
                        >
                          <RefreshCw />
                        </button>
                      ) : (
                        <>
                          <button
                            title="编辑"
                            onClick={() => open({ kind: "user", item: u })}
                          >
                            <PencilLine />
                          </button>
                          <button title="重置流量" onClick={() => reset(ui, u)}>
                            <RotateCcw />
                          </button>
                          <button
                            title="删除"
                            onClick={() =>
                              open({
                                kind: "confirm",
                                title: "删除用户 " + u.Name + "？",
                                message: "该用户将无法连接，订阅链接失效。",
                                run: () =>
                                  apply({
                                    ...c,
                                    Users: c.Users.filter((v) => v.ID !== u.ID),
                                  }),
                              })
                            }
                          >
                            <Trash2 />
                          </button>
                        </>
                      )}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {!rows.length && (
        <Empty>{c.Users.length ? "未找到匹配的用户" : "暂无用户"}</Empty>
      )}
      {count > 1 && (
        <div className="row pager">
          <button
            className="btn"
            disabled={!current}
            onClick={() => turn(current - 1)}
          >
            上一页
          </button>
          <small>
            {current + 1} / {count}
          </small>
          <button
            className="btn"
            disabled={current + 1 >= count}
            onClick={() => turn(current + 1)}
          >
            下一页
          </button>
        </div>
      )}
    </section>
  );
}
export function NetworkPage({ ui, page }: { ui: UI; page: string }) {
  const { s, open, apply } = ui,
    c = s.Config;
  const dns = page === "DNS 设置",
    rules = page === "路由规则",
    kind = dns ? "dns" : rules ? "rule" : "out";
  const servers = dns
    ? c.DNS.servers
    : [{ tag: "direct", type: "direct", server: "本机直连" }, ...c.Outbounds];
  function move(a: number, b: number) {
    const r = [...c.Rules];
    [r[a], r[b]] = [r[b], r[a]];
    return apply({ ...c, Rules: r });
  }
  function remove(n: number) {
    const next = rules
      ? { ...c, Rules: c.Rules.filter((_, j) => j !== n) }
      : dns
        ? {
            ...c,
            DNS: { ...c.DNS, servers: servers.filter((_, j) => j !== n) },
          }
        : { ...c, Outbounds: c.Outbounds.filter((_, j) => j !== n) };
    open({
      kind: "confirm",
      title: "确认删除？",
      message: "请先解除其他配置对此项的引用。",
      run: () => apply(next),
    });
  }
  return (
    <section className="card tablecard">
      <div className="row tools">
        <h2>{rules ? "匹配顺序" : dns ? "DNS 服务器" : "出站列表"}</h2>
        <div className="spacer" />
        {rules ? (
          <small>按顺序匹配，首条命中生效</small>
        ) : (
          <>
            <span>默认{dns ? "解析" : "出站"}</span>
            <select
              value={dns ? c.DNS.final : c.Final}
              onChange={(e) =>
                apply(
                  dns
                    ? { ...c, DNS: { ...c.DNS, final: e.target.value } }
                    : { ...c, Final: e.target.value },
                )
              }
            >
              {servers.map((o) => (
                <option key={o.tag}>{o.tag}</option>
              ))}
            </select>
          </>
        )}
      </div>
      {rules
        ? c.Rules.map((r, j) => (
            <div className="listrow" key={j}>
              <small>{j + 1}</small>
              <div className="grow">
                <b>{label[r.Field]}</b>
                <small>{r.Value}</small>
              </div>
              <ArrowRight size={16} />
              <div className="grow">{r.Target}</div>
              <div className="operations row">
                <Toggle
                  on={r.Enabled}
                  label="启用规则"
                  click={() =>
                    apply({
                      ...c,
                      Rules: c.Rules.map((a, k) =>
                        k === j ? { ...a, Enabled: !a.Enabled } : a,
                      ),
                    })
                  }
                />
                <button
                  title="上移"
                  disabled={!j}
                  onClick={() => move(j, j - 1)}
                >
                  <ArrowUp />
                </button>
                <button
                  title="下移"
                  disabled={j === c.Rules.length - 1}
                  onClick={() => move(j, j + 1)}
                >
                  <ArrowDown />
                </button>
                <button
                  title="编辑"
                  onClick={() => open({ kind, item: r, index: j })}
                >
                  <PencilLine />
                </button>
                <button title="删除" onClick={() => remove(j)}>
                  <Trash2 />
                </button>
              </div>
            </div>
          ))
        : servers.map((o, j) => (
            <div className="listrow" key={o.tag}>
              <span className="tile">
                <Globe size={19} />
              </span>
              <div className="grow">
                <b>{o.tag}</b>
                <small>
                  {o.server ||
                    (typeof o.address === "string" ? o.address : o.type)}
                  {o.server_port ? ":" + o.server_port : ""}
                </small>
              </div>
              <span className="badge">
                {o.type?.toUpperCase() || "旧版 DNS"}
              </span>
              <div className="operations row">
                {(dns || j !== 0) && (
                  <>
                    <button
                      title="编辑"
                      onClick={() =>
                        open({ kind, item: o, index: dns ? j : j - 1 })
                      }
                    >
                      <PencilLine />
                    </button>
                    <button
                      title="删除"
                      onClick={() => remove(dns ? j : j - 1)}
                    >
                      <Trash2 />
                    </button>
                  </>
                )}
              </div>
            </div>
          ))}
      {rules && !c.Rules.length && <Empty>暂无规则，流量将使用默认出站</Empty>}
      {dns && (
        <div className="listrow">
          <button
            className="btn"
            onClick={() => open({ kind: "dnsRaw", item: c.DNS })}
          >
            <Code2 />
            编辑完整 DNS 配置
          </button>
        </div>
      )}
    </section>
  );
}
export function Logs({ ui }: { ui: UI }) {
  const [list, put] = useState<Entry[]>([]),
    [q, set] = useState(""),
    [level, choose] = useState("");
  useEffect(() => {
    api<Entry[]>("logs")
      .then((v) => put(v.reverse()))
      .catch((e) => ui.toast(e.message));
  }, [ui.s.Metric.Time, ui.busy]);
  const rows = list.filter(
    (l) => (!level || l.Level === level) && matches(q, l.Message),
  );
  return (
    <section className="card tablecard">
      <div className="tools row">
        <SearchBox value={q} set={set} placeholder="搜索日志" />
        <select value={level} onChange={(e) => choose(e.target.value)}>
          <option value="">全部级别</option>
          {["debug", "info", "warn", "error"].map((s) => (
            <option key={s}>{s}</option>
          ))}
        </select>
        <div className="spacer" />
        <button
          className="btn"
          onClick={() => download("singui-logs.json", rows)}
        >
          <Download />
          导出
        </button>
      </div>
      {rows.map((l, i) => (
        <div key={i} className="log">
          <small>{new Date(l.Time * 1000).toLocaleString("zh-CN")}</small>
          <span className={"badge " + l.Level}>{l.Level}</span>
          <code>{l.Message}</code>
        </div>
      ))}
      {!rows.length && <Empty>暂无匹配日志</Empty>}
    </section>
  );
}
export function System({ ui, core }: { ui: UI; core: boolean }) {
  const { s, open, apply, action, toast } = ui,
    c = s.Config;
  const [data, set] = useState(c),
    [raw, put] = useState("");
  useEffect(() => {
    if (core)
      api("config")
        .then((v) => put(JSON.stringify(v, null, 2)))
        .catch((e) => toast(e.message));
  }, [core, c.Version]);
  const restore = async (file: File) => {
    try {
      const b = JSON.parse(await file.text());
      if (b.SingUI !== 1 || !b.Config?.Inbounds) throw Error("无效的配置备份");
      open({
        kind: "confirm",
        title: "恢复配置备份？",
        message:
          "当前配置将被覆盖，包含 " +
          b.Config.Inbounds.length +
          " 个入站、" +
          b.Config.Users.length +
          " 个用户。",
        run: () => apply({ ...b.Config, Version: c.Version }),
      });
    } catch (e) {
      toast(String(e));
    }
  };
  if (core)
    return (
      <div className="stack">
        <section className="card pad">
          <div className="row wrap">
            <span className="tile">
              <Boxes size={20} />
            </span>
            <div className="grow">
              <h2>sing-box {s.CoreVersion}</h2>
              <small>
                {s.Started ? "已运行 " + duration(s.Started) : "已停止"} ·
                {s.External ? "官方独立内核" : "内置内核"}
              </small>
            </div>
            <button
              className="btn"
              onClick={() =>
                open({
                  kind: "confirm",
                  title: "重启内核？",
                  message: "现有连接将暂时断开。",
                  run: () => action("restart"),
                })
              }
            >
              <RefreshCw />
              重启
            </button>
            <button
              className="btn"
              onClick={() =>
                open({
                  kind: "confirm",
                  title: s.Started ? "停止内核？" : "启动内核？",
                  message: s.Started
                    ? "所有入站将停止服务，管理面板保持运行。"
                    : "将根据当前配置启动内核。",
                  run: () => apply({ ...c, Running: !s.Started }),
                })
              }
            >
              {s.Started ? (
                <>
                  <Square />
                  停止
                </>
              ) : (
                <>
                  <Play />
                  启动
                </>
              )}
            </button>
          </div>
        </section>
        <section className="card pad stack">
          <div className="row between">
            <h2>内核配置</h2>
            <button
              className="btn"
              onClick={() => download("config.json", raw)}
            >
              <Download />
              下载配置
            </button>
          </div>
          {c.Native && (
            <small>
              已导入本机配置。另有 {c.Native.Inbounds?.length ?? 0} 个原生入站和{" "}
              {c.Native.Rules?.length ?? 0}{" "}
              条优先匹配的原生规则按原样运行，面板配额仅对托管用户生效。修改原文件不会同步到面板。
            </small>
          )}
          <small>
            此文件包含敏感凭据。面板托管的入站没有有效用户时会停止监听。
          </small>
          <pre>{raw}</pre>
        </section>
      </div>
    );
  return (
    <div className="stack">
      <form
        className="card pad stack"
        onSubmit={(e) => {
          e.preventDefault();
          apply(data);
        }}
      >
        <h2>基础设置</h2>
        <div className="fields">
          {(["Name", "Host", "BaseURL"] as const).map((k, i) => (
            <label key={k}>
              {["服务器名称", "节点域名或 IP", "订阅服务地址"][i]}
              <input
                type={i === 2 ? "url" : "text"}
                placeholder={i === 2 ? "留空使用当前面板地址" : ""}
                required={i !== 2}
                value={data[k]}
                onChange={(e) => set({ ...data, [k]: e.target.value })}
              />
            </label>
          ))}
          <label>
            内核日志级别
            <select
              value={data.Level}
              onChange={(e) => set({ ...data, Level: e.target.value })}
            >
              {["debug", "info", "warn", "error"].map((l) => (
                <option key={l}>{l}</option>
              ))}
            </select>
          </label>
        </div>
        <button className="btn primary self" disabled={ui.busy}>
          <Check />
          保存设置
        </button>
      </form>
      <Telegram ui={ui} key={s.Telegram.Version} />
      <section className="card pad row wrap accountSecurity">
        <KeyRound />
        <div className="grow">
          <h2>账户安全</h2>
          <small>
            {s.Demo ? (
              "演示模式已禁用账户修改"
            ) : (
              <>
                管理员用户名 · <b>{s.Admin}</b>
              </>
            )}
          </small>
        </div>
        <div className="row accountActions">
          <button
            className="btn"
            disabled={s.Demo || ui.busy}
            onClick={() => open({ kind: "username" })}
          >
            修改用户名
            <ChevronRight />
          </button>
          <button
            className="btn"
            disabled={s.Demo || ui.busy}
            onClick={() => open({ kind: "password" })}
          >
            修改密码
            <ChevronRight />
          </button>
        </div>
      </section>
      <section className="card pad row wrap">
        <FileJson />
        <div className="grow">
          <h2>配置备份</h2>
          <small>包含用户凭据，不含管理员账户、证书文件和流量记录。</small>
        </div>
        <label className="btn">
          <Upload />
          恢复
          <input
            hidden
            type="file"
            accept=".json"
            onChange={(e) => {
              if (e.target.files?.[0]) restore(e.target.files[0]);
              e.target.value = "";
            }}
          />
        </label>
        <button
          className="btn"
          onClick={() =>
            download("SingUI-backup.json", { SingUI: 1, Config: c })
          }
        >
          <Download />
          备份
        </button>
      </section>
    </div>
  );
}
