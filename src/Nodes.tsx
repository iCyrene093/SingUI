import { PanelUpdate } from "./PanelUpdate";
import { Provision, eachNode } from "./Provision";
import { tr } from "./i18n";
import { usePoll } from "./usePoll";
import { useState, useEffect, useRef } from "react";
import {
  type UI,
  type Remote,
  type Point,
  type State,
  api,
  bytes,
  matches,
  remoteMode,
  validSeries,
  workspace,
} from "./model";
import {
  Server,
  RefreshCw,
  Plus,
  ArrowUpRight,
  Globe,
  Activity,
  Users,
  Network,
  ArrowRight,
  Pencil,
  Search,
  X,
  CircleCheck,
} from "lucide-react";
type Sample = {
  Time: number;
  CPU: number;
  Memory: number;
  Users: number;
  Connections: number;
};
type Stats = {
  Samples: Sample[];
  Platform: string;
  CPUs: number;
  Networks?: { Name: string; MTU: number; Up: boolean; Addresses: string[] }[];
  Certificate?: {
    Names: string[];
    Issuer: string;
    Fingerprint: string;
    Until: number;
  };
  Disk: number;
  Free: number;
  Fail2banSocket: boolean;
};
type Summary = {
  Report: string;
  CoreVersion: string;
  Series: Point[];
  Started: number;
  Users: number;
  Inbounds: {
    Name: string;
    Type: string;
    Port: number;
    Live: number;
    Used: number;
    Enabled: boolean;
  }[];
};
const initial: Remote = {
  Group: "",
  Notes: "",
  Revision: "",
  Name: "",
  URL: "",
  ID: "",
  Enabled: true,
  CA: "",
  Certificate: "",
};
function Range({ hours, set }: { hours: number; set: (h: number) => void }) {
  return (
    <div className="segments">
      {[1, 24, 168].map((v, j) => (
        <button
          key={v}
          className={v === hours ? "selected" : ""}
          onClick={() => set(v)}
        >
          {["1 小时", "24 小时", "7 天"][j]}
        </button>
      ))}
    </div>
  );
}
function Plot({
  values,
  name,
  format,
}: {
  values: number[];
  name: string;
  format: (n: number) => string;
}) {
  const max = values.reduce((peak, v) => Math.max(peak, v), 1);
  return (
    <div className="stack curveBox">
      <div className="row between">
        <strong>{name}</strong>
        <span>{format(values[values.length - 1] || 0)}</span>
      </div>
      {values.length > 1 ? (
        <svg viewBox="0 0 380 64" preserveAspectRatio="none">
          <polyline
            fill="none"
            stroke="var(--blue)"
            strokeWidth="2"
            vectorEffect="non-scaling-stroke"
            points={values
              .map(
                (n, i) =>
                  (i * 380) / (values.length - 1) + "," + (62 - (n * 59) / max),
              )
              .join(" ")}
          />
        </svg>
      ) : (
        <small>等待采样…</small>
      )}
    </div>
  );
}
export function Health({ ui }: { ui: UI }) {
  const [stats, update] = useState<Stats>(),
    [hours, set] = useState(24),
    [live, add] = useState<Sample[]>([]);
  usePoll<Stats>(
    "health?hours=" + hours,
    remoteMode ? 10000 : 60000,
    (data) => {
      if (
        !Array.isArray(data?.Samples) ||
        !data.Samples.every(
          (s) =>
            s &&
            [s.Time, s.Memory, s.CPU, s.Connections, s.Users].every(
              Number.isFinite,
            ),
        ) ||
        (data.Networks != null &&
          (!Array.isArray(data.Networks) ||
            data.Networks.some(
              (n) => !n || (n.Addresses != null && !Array.isArray(n.Addresses)),
            ))) ||
        (data.Certificate?.Names != null &&
          !Array.isArray(data.Certificate.Names))
      ) {
        throw Error("节点资源数据不完整");
      }
      update(data);
    },
    ui.toast,
  );
  useEffect(() => {
    if (remoteMode || !document.querySelector('link[rel="manifest"]')) return;
    const url = new URL("./ws", location.href);
    url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
    let ws: WebSocket;
    let timer = 0,
      retry = 1000;
    function connect() {
      ws = new WebSocket(url);
      ws.onmessage = (e) => {
        const sample: Sample = JSON.parse(e.data).Sample;
        retry = 1000;
        add((prev) =>
          (prev.at(-1)?.Time ?? 0) < sample.Time
            ? [...prev.slice(-29), sample]
            : prev,
        );
      };
      ws.onclose = () => {
        timer = window.setTimeout(connect, retry);
        retry = Math.min(30000, retry * 2);
      };
    }
    connect();
    return () => {
      clearTimeout(timer);
      ws.onclose = null;
      ws.close();
    };
  }, []);
  const history = stats?.Samples || [],
    last = history.at(-1)?.Time || 0;
  const points = [...history, ...live.filter((s) => s.Time > last)];
  const cert = stats?.Certificate;
  return (
    <div className="stack">
      <section className="card pad stack">
        <div className="row between flexline">
          <h2>{tr("资源历史")}</h2>
          <Range hours={hours} set={set} />
        </div>
        <div className="fields">
          {(["CPU", "Memory", "Connections", "Users"] as const).map((k, i) => (
            <Plot
              key={k}
              name={["处理器", "内存", "活跃连接", "在线用户"][i]}
              values={points.map((s) => s[k])}
              format={(n) => (i < 2 ? n.toFixed(1) + "%" : String(n))}
            />
          ))}
        </div>
        <small>
          {stats?.Platform} · {stats?.CPUs} 核{" "}
          {stats?.Disk
            ? " · 根分区剩余 " + bytes(stats.Free) + " / " + bytes(stats.Disk)
            : ""}
        </small>
        {!ui.s.Demo && (
          <small>
            {stats?.Fail2banSocket
              ? "检测到 Fail2ban 套接字"
              : "未检测到默认 Fail2ban 套接字"}
          </small>
        )}
      </section>
      <section className="card pad stack">
        <h2>{tr("网络接口")}</h2>
        {stats?.Networks?.map((v) => (
          <div className="row flexline" key={v.Name}>
            <b>{v.Name}</b>
            <span className="badge">{v.Up ? "UP" : "DOWN"}</span>
            <small>MTU {v.MTU}</small>
            <span>{v.Addresses?.join(" · ")}</span>
          </div>
        ))}
        {ui.s.Demo && <small>演示模式隐藏本机网络信息。</small>}
      </section>
      <section className="card pad stack">
        <h2>{tr("面板证书")}</h2>
        {cert ? (
          <>
            <b>{cert.Names?.join(" · ")}</b>
            <span>
              {cert.Issuer} · 到期于{" "}
              {new Date(cert.Until * 1000).toLocaleString()}
            </span>
            <code>SHA-256 {cert.Fingerprint}</code>
          </>
        ) : (
          <small>未配置本机面板证书</small>
        )}
      </section>
    </div>
  );
}

type Status = {
  Revision: string;
  Error: string;
  Scope: string;
  PanelVersion: string;
  CoreVersion: string;
  Fingerprint: string;
  Checked: number;
  LastSuccess: number;
  Latency: number;
  CertificateFrom?: number;
  CertificateUntil: number;
  Until: number;
  Started: number;
  Users: number;
  InboundCount: number;
  Metric: State["Metric"];
  Sample: Sample;
  History: number[];
};
type Fleet = Record<string, Status>;
const date = (t: number) => new Date(t * 1000).toLocaleDateString();
const stamp = (t: number) => new Date(t * 1000).toLocaleString();
const scope = (v: string) =>
  tr(
    (
      { config: "配置", operate: "运维", monitor: "仅监控" } as Record<
        string,
        string
      >
    )[v] || "旧版节点",
  );
const refNode = ({ ID, Revision }: Remote) => ({ ID, Revision });
const configured = (v: Status) => !v.Scope || v.Scope === "config";
function certificateDue(s: Status) {
  // A new short-lived IP certificate expires in less than a week.
  const lifetime = s.CertificateUntil - (s.CertificateFrom || 0);
  const lead = lifetime > 0 && lifetime <= 7 * 86400 ? 86400 : 7 * 86400;
  return (
    s.CertificateUntil > 0 && s.CertificateUntil < Date.now() / 1000 + lead
  );
}
function CertificateInfo({ status: s }: { status: Status }) {
  return (
    <div className="nodeCert">
      <span className={certificateDue(s) ? "danger" : ""}>
        TLS · {date(s.CertificateUntil)} 到期
      </span>
      {s.Until === 0 && s.Scope && <span>API Key · {tr("长期有效")}</span>}
      {s.Until > 0 && (
        <span
          className={s.Until < Date.now() / 1000 + 7 * 86400 ? "danger" : ""}
        >
          令牌 · {date(s.Until)} 到期
        </span>
      )}
      <code>SHA-256 · {s.Fingerprint}</code>
    </div>
  );
}

function NodeEditor({
  node,
  groups,
  close,
  saved,
}: {
  node: Remote;
  groups: string[];
  close: () => void;
  saved: () => Promise<void>;
}) {
  const [form, edit] = useState(node),
    [busy, setBusy] = useState(""),
    [verified, show] = useState<Status>(),
    [error, fail] = useState("");
  function field(k: keyof Remote, value: string) {
    edit({ ...form, [k]: value });
    show(undefined);
    fail("");
  }
  async function submit(Op: string) {
    if (busy) return;
    const { Pin, ...Node } = form;
    setBusy(Op);
    fail("");
    show(undefined);
    try {
      if (Op === "test") show(await api<Status>("node", { Op, Node }));
      else {
        await api("node", { Op, Node });
        await saved();
      }
    } catch (e) {
      fail((e as Error).message);
    } finally {
      setBusy("");
    }
  }
  return (
    <form
      className="card pad stack"
      onSubmit={(e) => {
        e.preventDefault();
        submit("save");
      }}
    >
      <div className="row between">
        <h2>{tr(node.ID ? "编辑节点" : "添加节点")}</h2>
        <button
          className="icon"
          type="button"
          disabled={!!busy}
          onClick={close}
          aria-label="关闭"
        >
          <X />
        </button>
      </div>
      <small>
        在受管 SingUI 的「面板设置」创建 API
        令牌。仅监控可查看状态，运维可启停内核，配置权限可管理入站、用户与网络设置。
      </small>
      <div className="fields">
        {(["Name", "Group", "URL", "Token", "Notes"] as const).map((k, j) => (
          <label key={k} className={k === "Notes" ? "full" : ""}>
            {tr(
              [
                "节点名称",
                "分组",
                "HTTPS 面板地址（含子目录）",
                "API 令牌",
                "备注",
              ][j],
            )}
            <input
              autoFocus={k === "Name"}
              type={k === "Token" ? "password" : k === "URL" ? "url" : "text"}
              disabled={!!busy}
              autoComplete="off"
              list={k === "Group" ? "nodeGroups" : undefined}
              placeholder={
                [
                  "例如 新加坡 01",
                  "可选",
                  "https://example.org:8443/panel",
                  node.ID ? "留空保留原值" : "sui_…",
                  "可选",
                ][j]
              }
              required={
                k === "Name" || k === "URL" || (k === "Token" && !node.ID)
              }
              value={form[k] || ""}
              onChange={(e) => field(k, e.target.value)}
            />
          </label>
        ))}
        <small className="full hint">
          {tr(
            "支持域名或 IP 证书。请粘贴完整 HTTPS 地址，IPv6 地址需加方括号。",
          )}
        </small>
        <datalist id="nodeGroups">
          {groups.map((g) => (
            <option key={g}>{g}</option>
          ))}
        </datalist>
      </div>
      <details>
        <summary>自定义 CA 与双向 TLS</summary>
        <div className="stack extra">
          {(["CA", "Certificate", "Key"] as const).map((k, j) => (
            <label key={k}>
              {["服务器 CA", "客户端证书", "客户端私钥"][j]} · PEM
              <textarea
                value={form[k] || ""}
                disabled={!!busy}
                onChange={(e) => field(k, e.target.value)}
                placeholder={
                  k === "Key" && node.Pin ? "证书不变时留空保留私钥" : ""
                }
              />
            </label>
          ))}
          {form.Pin && form.Certificate === node.Certificate && (
            <code>客户端指纹 {form.Pin}</code>
          )}
        </div>
      </details>
      {verified && (
        <div className="nodeVerified">
          <div className="row flexline">
            <CircleCheck size={17} />
            {tr("连接成功")} · {verified.Latency} ms · {scope(verified.Scope)} ·
            sing-box {verified.CoreVersion}
          </div>
          <CertificateInfo status={verified} />
        </div>
      )}
      {error && (
        <span className="danger" role="alert">
          {error}
        </span>
      )}
      <div className="row flexline">
        <button
          type="button"
          className="btn"
          disabled={!!busy}
          onClick={() => submit("test")}
        >
          <Activity className={busy === "test" ? "spin" : ""} />
          {tr("测试连接")}
        </button>
        <div className="spacer" />
        <button type="button" className="btn" disabled={!!busy} onClick={close}>
          {tr("取消")}
        </button>
        <button className="btn primary" disabled={!!busy}>
          {tr("保存节点")}
        </button>
      </div>
    </form>
  );
}

function NodeDetail({ node, status }: { node: Remote; status: Status }) {
  const [hours, set] = useState(24),
    [data, show] = useState<Summary>(),
    [error, fail] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    api<{ Data: Summary }>(
      "node",
      {
        Op: "summary",
        Node: refNode(node),
        Hours: hours,
      },
      signal,
    )
      .then(({ Data: d }) => {
        if (
          !validSeries(d?.Series) ||
          !Array.isArray(d?.Inbounds) ||
          d.Inbounds.some(
            (i) => !i || typeof i.Name !== "string" || !Number.isFinite(i.Used),
          )
        )
          throw Error("节点数据无效");
        if (!signal.aborted) {
          show(d);
          fail("");
        }
      })
      .catch((e) => {
        if (!signal.aborted) fail(e.message);
      });
    return () => controller.abort();
  }, [node.ID, node.Revision, hours, status.Checked]);
  return (
    <div className="nodeDetail stack">
      <div className="row between flexline">
        <strong>入站与流量</strong>
        <Range hours={hours} set={set} />
      </div>
      {error ? (
        <span className="danger">{error}</span>
      ) : data ? (
        <>
          <div className="fields">
            {(["Up", "Down"] as const).map((key, j) => (
              <Plot
                key={key}
                name={tr(j ? "下载" : "上传")}
                values={data.Series.map((a) => a[key])}
                format={(n) => bytes(n) + "/s"}
              />
            ))}
          </div>
          {data.Inbounds.map((i) => (
            <div key={i.Port} className="row flexline">
              <b>{i.Name}</b>
              <span className="badge">
                {i.Type} · {i.Port}
              </span>
              <div className="spacer" />
              <small>
                {i.Enabled ? i.Live + " 个连接" : "已停用"} · {bytes(i.Used)}
              </small>
            </div>
          ))}
          <small style={{ whiteSpace: "pre-line" }}>{data.Report}</small>
        </>
      ) : (
        <small>正在读取…</small>
      )}
      <div className="row flexline">
        <strong>最近 {status.History.length} 次检查</strong>
        <div className="probeBars">
          {status.History.map((ms, i) => (
            <i
              key={i}
              className={ms ? "" : "miss"}
              title={ms ? ms + " ms" : "连接失败"}
            />
          ))}
        </div>
        <small>{stamp(status.Checked)}</small>
      </div>
      <CertificateInfo status={status} />
    </div>
  );
}

const operations = {
  probe: "检查连接",
  start: "启动内核",
  stop: "停止内核",
  restart: "重启内核",
  "restart-panel": "重启面板",
};
type Op = keyof typeof operations;
export function Nodes({ ui, reload }: { ui: UI; reload: () => Promise<void> }) {
  const list = ui.s.Nodes || [];
  const [item, edit] = useState<Remote | null>(null),
    [provision, assign] = useState<Remote[]>([]),
    [fleet, update] = useState<Fleet>({}),
    [group, filter] = useState(""),
    [query, search] = useState(""),
    [health, limit] = useState(""),
    [checked, select] = useState<string[]>([]),
    [results, report] = useState<Record<string, string>>({}),
    [running, operate] = useState(false),
    [expanded, expand] = useState("");
  const generation = useRef(0),
    active = useRef(false);
  const groups = [...new Set(list.map((n) => n.Group).filter(Boolean))].sort();
  const all = list.filter((n) => n.Enabled);
  const status = (n: Remote): Status | undefined =>
    n.Enabled && fleet[n.ID]?.Revision === n.Revision ? fleet[n.ID] : undefined;
  const label = (n: Remote) =>
    !n.Enabled
      ? "已停用"
      : !status(n)
        ? "等待检查"
        : status(n)?.Error
          ? "连接失败"
          : status(n)?.Started
            ? "运行中"
            : "已停止";
  const filtered = list.filter(
    (n) =>
      (!group || group === n.Group) &&
      (!health || health === label(n)) &&
      matches(query, n.Name, n.Group, n.URL, n.Notes),
  );
  const enabled = filtered.filter((n) => n.Enabled);
  const targets = enabled.filter((n) => checked.includes(n.Revision));
  const online = all.map(status).filter((s): s is Status => !!s && !s.Error);
  const sum = (get: (s: Status) => number) =>
    online.reduce((a, s) => a + get(s), 0);
  const key = list.map((n) => n.Revision).join(",");
  useEffect(() => {
    if (!all.length) return;
    const seq = ++generation.current;
    const refresh = async (initial: boolean) => {
      try {
        const v = await api<Fleet>("fleet");
        if (generation.current !== seq || active.current) return;
        update(v);
        if (initial)
          await eachNode(
            all.filter((n) => v[n.ID]?.Revision !== n.Revision),
            async (n) => {
              if (generation.current !== seq) return;
              try {
                await probe(n);
              } catch (e) {
                if (generation.current === seq) ui.toast((e as Error).message);
              }
            },
          );
      } catch (e) {
        if (generation.current === seq) ui.toast((e as Error).message);
      }
    };
    refresh(true);
    const timer = setInterval(() => {
      if (!document.hidden && !active.current) refresh(false);
    }, 10000);
    return () => {
      generation.current++;
      clearInterval(timer);
    };
  }, [key]);
  async function probe(n: Remote) {
    const v = await api<Status>("node", { Op: "probe", Node: refNode(n) });
    if (!v.Revision) throw Error(v.Error || "节点已变更");
    update((old) =>
      old[n.ID]?.Checked > v.Checked ? old : { ...old, [n.ID]: v },
    );
    return v;
  }
  function run(Op: Op, nodes: Remote[]) {
    const execute = async () => {
      if (active.current) return;
      active.current = true;
      operate(true);
      ui.open(null);
      report(Object.fromEntries(nodes.map((n) => [n.ID, "等待执行"])));
      let failures = 0;
      await eachNode(nodes, async (n) => {
        const show = (v: string) => report((old) => ({ ...old, [n.ID]: v }));
        show("执行中…");
        try {
          if (Op !== "probe") await api("node", { Op, Node: refNode(n) });
          if (Op !== "restart-panel") {
            const s = await probe(n);
            if (s.Error) throw Error(s.Error);
          }
          show(tr(operations[Op]) + " · " + tr("成功"));
        } catch (e) {
          failures++;
          show("失败 · " + (e as Error).message);
        }
      });
      active.current = false;
      operate(false);
      ui.toast(
        operations[Op] +
          " · " +
          (nodes.length - failures) +
          " 成功" +
          (failures ? " · " + failures + " 失败" : ""),
      );
    };
    if (Op === "probe") {
      execute();
      return;
    }
    ui.open({
      kind: "confirm",
      title: operations[Op] + "？",
      message:
        "将操作 " +
        nodes.length +
        " 台节点 · " +
        nodes.map((n) => n.Name + " (" + n.URL + ")").join("、"),
      run: execute,
    });
  }
  function editor(n: Remote) {
    edit(n);
    window.scrollTo({ top: 0, behavior: "smooth" });
  }
  const clearFilters = () => {
    filter("");
    search("");
    limit("");
    select([]);
  };
  return (
    <div className="stack fleet">
      {provision.length > 0 && (
        <Provision
          nodes={provision}
          close={() => assign([])}
          ui={ui}
          refresh={probe}
        />
      )}
      {item && (
        <NodeEditor
          key={item.ID}
          node={item}
          groups={groups}
          close={() => edit(null)}
          saved={async () => {
            edit(null);
            clearFilters();
            report({});
            await reload();
            ui.toast("节点已保存");
          }}
        />
      )}
      {list.length > 0 && (
        <div className="card fleetMetrics">
          {[
            [Globe, "节点在线", online.length + " / " + all.length],
            [Network, "活跃连接", sum((s) => s.Sample.Connections)],
            [
              Users,
              "在线用户",
              sum((s) => s.Sample.Users) + " / " + sum((s) => s.Users),
            ],
            [
              Activity,
              "实时吞吐",
              bytes(
                sum((s) => s.Metric.Up + s.Metric.Down),
                1,
              ) + "/s",
            ],
          ].map(([Icon, title, value]) => {
            const I = Icon as typeof Globe;
            return (
              <div key={String(title)}>
                <span className="row">
                  <I size={16} />
                  {tr(String(title))}
                </span>
                <b>{String(value)}</b>
              </div>
            );
          })}
        </div>
      )}
      <section className="card fleetList">
        <div className="row flexline pad">
          <h2>
            {tr("远程服务器")} · {filtered.length}
          </h2>
          <div className="spacer" />
          {enabled.length > 0 && (
            <button
              className="btn"
              disabled={running}
              onClick={() => run("probe", enabled)}
            >
              <RefreshCw className={running ? "spin" : ""} />
              {tr("检查连接")}
            </button>
          )}
          {!item && (
            <button className="btn primary" onClick={() => editor(initial)}>
              <Plus />
              {tr("添加节点")}
            </button>
          )}
        </div>
        {!list.length && !item && (
          <div className="fleetEmpty">
            <span>
              <Network size={28} />
            </span>
            <h2>{tr("集中管理多台 SingUI")}</h2>
            <p>
              {tr(
                "使用子节点安装时显示的 HTTPS 地址和 API Key 接入。完整面板可在「面板设置」中创建 API 令牌。",
              )}
            </p>
          </div>
        )}
        {list.length > 0 && (
          <>
            <div className="row flexline fleetTools">
              <div className="row">
                <Search size={16} />
                <input
                  type="search"
                  aria-label="搜索节点"
                  placeholder={tr("搜索名称、地址或备注")}
                  value={query}
                  onChange={(e) => {
                    search(e.target.value);
                    select([]);
                  }}
                />
              </div>
              <select
                aria-label="节点分组"
                value={group}
                onChange={(e) => {
                  filter(e.target.value);
                  select([]);
                }}
              >
                <option value="">{tr("全部分组")}</option>
                {groups.map((g) => (
                  <option key={g}>{g}</option>
                ))}
              </select>
              <select
                aria-label="节点状态"
                value={health}
                onChange={(e) => {
                  limit(e.target.value);
                  select([]);
                }}
              >
                <option value="">{tr("全部状态")}</option>
                {["运行中", "已停止", "连接失败", "已停用", "等待检查"].map(
                  (t) => (
                    <option key={t} value={t}>
                      {tr(t)}
                    </option>
                  ),
                )}
              </select>
              <div className="spacer" />
              <label className="row">
                <input
                  type="checkbox"
                  checked={
                    targets.length > 0 && enabled.length === targets.length
                  }
                  disabled={!enabled.length || running}
                  onChange={(e) =>
                    select(
                      e.target.checked ? enabled.map((n) => n.Revision) : [],
                    )
                  }
                />
                全选可用节点
              </label>
            </div>
            {targets.length > 0 && (
              <div className="row flexline bulkNodes">
                <strong>已选 {targets.length} 台</strong>
                {(
                  ["probe", "start", "stop", "restart", "restart-panel"] as Op[]
                ).map((op) => (
                  <button
                    key={op}
                    className="btn"
                    disabled={
                      running ||
                      (op !== "probe" &&
                        targets.some((n) => status(n)?.Scope === "monitor"))
                    }
                    onClick={() => run(op, targets)}
                  >
                    {tr(operations[op])}
                  </button>
                ))}
                {targets.every((n) => status(n)?.Scope === "config") && (
                  <button
                    className="btn"
                    disabled={running || !!provision.length}
                    onClick={() => {
                      edit(null);
                      assign(targets);
                      window.scrollTo({ top: 0, behavior: "smooth" });
                    }}
                  >
                    跨节点创建用户
                  </button>
                )}
                <button className="link" onClick={() => select([])}>
                  取消选择
                </button>
              </div>
            )}
            {!filtered.length && (
              <div className="row pad">
                没有匹配的节点
                <button className="link" onClick={clearFilters}>
                  清除筛选
                </button>
              </div>
            )}
            {filtered.map((n) => {
              const s = status(n),
                ok = s && !s.Error,
                open = expanded === n.ID;
              return (
                <article className="nodeRow" key={n.ID}>
                  <div className="row flexline nodeName">
                    <input
                      type="checkbox"
                      aria-label={"选择 " + n.Name}
                      checked={targets.includes(n)}
                      disabled={!n.Enabled || running}
                      onChange={(e) =>
                        select(
                          e.target.checked
                            ? [...checked, n.Revision]
                            : checked.filter((v) => v !== n.Revision),
                        )
                      }
                    />
                    <div className="tile">
                      <Server size={18} />
                    </div>
                    <div className="grow">
                      <div className="row flexline">
                        <h2>{n.Name}</h2>
                        {n.Group && <small>{n.Group}</small>}
                        <span
                          className={
                            "badge " +
                            (ok && s.Started ? "good" : s?.Error ? "bad" : "")
                          }
                        >
                          {tr(label(n))}
                        </span>
                        {ok && (
                          <small>
                            {s.Latency} ms · {scope(s.Scope)}
                          </small>
                        )}
                      </div>
                      <small>
                        <a
                          className="link"
                          href={n.URL + "/"}
                          target="_blank"
                          rel="noreferrer"
                        >
                          {n.URL} <ArrowUpRight size={13} />
                        </a>
                        {n.Notes && " · " + n.Notes}
                      </small>
                    </div>
                    <button
                      className="btn"
                      onClick={() => editor(n)}
                      disabled={running}
                    >
                      <Pencil />
                      {tr("编辑")}
                    </button>
                    {ok && configured(s) && (
                      <a className="btn primary" href={workspace(n)}>
                        {tr("进入管理")}
                        <ArrowRight />
                      </a>
                    )}
                  </div>
                  {s?.Error && (
                    <span className="danger">
                      {s.Error}
                      {s.LastSuccess > 0 &&
                        " · 上次在线 " + stamp(s.LastSuccess)}
                    </span>
                  )}
                  {ok && (
                    <div className="nodeStats">
                      <span>
                        sing-box <b>{s.CoreVersion}</b>
                        {s.PanelVersion && (
                          <small> · SingUI {s.PanelVersion}</small>
                        )}
                      </span>
                      <span>
                        CPU <b>{s.Metric.CPU.toFixed(1)}%</b> · 内存{" "}
                        <b>
                          {(
                            (100 * s.Metric.Memory) /
                            Math.max(s.Metric.Total, 1)
                          ).toFixed(1)}
                          %
                        </b>
                      </span>
                      <span>
                        {s.InboundCount} 入站 · {s.Sample.Connections} 连接
                      </span>
                      <span>
                        ↑ {bytes(s.Metric.Up, 1)}/s　↓ {bytes(s.Metric.Down, 1)}
                        /s
                      </span>
                    </div>
                  )}
                  {ok &&
                    (certificateDue(s) ||
                      (s.Until > 0 &&
                        s.Until < Date.now() / 1000 + 604800)) && (
                      <small className="danger">
                        {certificateDue(s)
                          ? tr("TLS 证书即将到期，请检查续期状态。")
                          : tr("API 令牌将在 7 天内到期，请及时更换。")}
                      </small>
                    )}
                  <div className="row flexline nodeOps">
                    {ok && (
                      <button
                        className="link"
                        aria-expanded={open}
                        onClick={() => expand(open ? "" : n.ID)}
                      >
                        {tr(open ? "收起详情" : "查看详情")}
                      </button>
                    )}
                    {ok &&
                      s.Scope !== "monitor" &&
                      (
                        [
                          s.Started ? "stop" : "start",
                          "restart",
                          "restart-panel",
                        ] as Op[]
                      ).map((op) => (
                        <button
                          key={op}
                          disabled={running}
                          onClick={() => run(op, [n])}
                        >
                          {tr(operations[op])}
                        </button>
                      ))}
                    {n.Enabled && (
                      <button
                        onClick={() => run("probe", [n])}
                        disabled={running}
                      >
                        {tr("检查连接")}
                      </button>
                    )}
                    <div className="spacer" />
                    <button
                      disabled={running || ui.busy}
                      onClick={() =>
                        ui.action("node", {
                          Op: "toggle",
                          Node: { ...refNode(n), Enabled: !n.Enabled },
                        })
                      }
                    >
                      {tr(n.Enabled ? "停用节点" : "启用节点")}
                    </button>
                    <button
                      disabled={running}
                      onClick={() =>
                        ui.open({
                          kind: "confirm",
                          title: "移除节点？",
                          message:
                            n.Name +
                            " · 仅移除本机的连接记录，远程服务将继续运行。",
                          run: () =>
                            ui.action("node", {
                              Op: "remove",
                              Node: refNode(n),
                            }),
                        })
                      }
                    >
                      {tr("移除")}
                    </button>
                  </div>
                  {results[n.ID] && (
                    <small
                      role="status"
                      className={
                        results[n.ID].startsWith("失败") ? "danger" : ""
                      }
                    >
                      {results[n.ID]}
                    </small>
                  )}
                  {open && n.Enabled && (
                    <PanelUpdate
                      key={n.Revision}
                      node={n}
                      ui={ui}
                      canInstall={ok && s.Scope === "config"}
                      onFinish={() =>
                        void probe(n).catch((e) => ui.toast(e.message))
                      }
                    />
                  )}
                  {ok && open && <NodeDetail node={n} status={s} />}
                </article>
              );
            })}
            <div className="pad">
              <small>
                后台每分钟检查已启用的节点。连续两次失败及恢复时，通过本机已配置的渠道通知。
              </small>
            </div>
          </>
        )}
      </section>
    </div>
  );
}
