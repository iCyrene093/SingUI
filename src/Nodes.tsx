import { tr } from "./i18n";
import { useState, useEffect } from "react";
import { type UI, type Remote, type Point, api, bytes } from "./model";
import { Server, RefreshCw, Plus, ArrowUpRight } from "lucide-react";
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
  const max = Math.max(1, ...values);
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
  useEffect(() => {
    let active = true;
    const load = () =>
      api<Stats>("health?hours=" + hours)
        .then((v) => {
          if (active) update(v);
        })
        .catch((e) => ui.toast(e.message));
    load();
    const timer = setInterval(load, 60000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [hours]);
  useEffect(() => {
    if (!document.querySelector('link[rel="manifest"]')) return;
    const url = new URL("./ws", location.href);
    url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
    const ws = new WebSocket(url);
    ws.onmessage = (e) => {
      const s = JSON.parse(e.data).Sample;
      add((prev) => [...prev.slice(-29), s]);
    };
    return () => ws.close();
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
function NodeCard({
  ui,
  node,
  edit,
}: {
  ui: UI;
  node: Remote;
  edit: (v: Remote) => void;
}) {
  const [result, show] = useState<{ Data: Summary; Fingerprint: string }>(),
    [hours, set] = useState(24),
    [count, refresh] = useState(0),
    [error, fail] = useState("");
  const d = result?.Data;
  useEffect(() => {
    if (!node.Enabled) {
      show(undefined);
      fail("");
      return;
    }
    let active = true;
    const load = () =>
      api<{ Data: Summary; Fingerprint: string }>("node", {
        Op: "summary",
        Node: { ID: node.ID },
        Hours: hours,
      })
        .then((v) => {
          if (!active) return;
          if (!v?.Data?.Series || !Array.isArray(v.Data.Inbounds))
            throw Error("节点数据无效");
          fail("");
          show(v);
        })
        .catch((e) => {
          if (active) fail(e.message);
        });
    load();
    const t = setInterval(load, 60000);
    return () => {
      active = false;
      clearInterval(t);
    };
  }, [node.ID, node.Enabled, node.URL, hours, count]);
  const op = (Op: string, label: string) =>
    ui.open({
      kind: "confirm",
      title: label + "？",
      message: node.Name + " · " + node.URL,
      run: async () => {
        await ui.action("node", { Node: { ID: node.ID }, Op });
        refresh((v) => v + 1);
      },
    });
  return (
    <section className="card pad stack">
      <div className="row flexline">
        <Server />
        <h2>{node.Name}</h2>
        <span className="badge">
          {!node.Enabled
            ? "已停用"
            : error
              ? "连接失败"
              : d?.Started
                ? "运行中"
                : d
                  ? "已停止"
                  : "正在连接"}
        </span>
        <div className="spacer" />
        <a
          className="link"
          target="_blank"
          rel="noreferrer"
          href={node.URL + "/"}
        >
          {tr("管理面板")}
          <ArrowUpRight size={15} />
        </a>
        <button className="btn" onClick={() => refresh((v) => v + 1)}>
          <RefreshCw />
        </button>
      </div>
      {error && <span className="danger">{error}</span>}
      {d && node.Enabled && !error && (
        <>
          <div className="row flexline between">
            <span style={{ whiteSpace: "pre-line" }}>{d.Report}</span>
            <Range hours={hours} set={set} />
          </div>
          <div className="fields">
            {(["Up", "Down"] as const).map((key, j) => (
              <Plot
                key={key}
                name={j ? "下载" : "上传"}
                values={d.Series.map((a) => a[key])}
                format={(n) => bytes(n) + "/s"}
              />
            ))}
          </div>
          <details>
            <summary>入站列表 · {d.Inbounds.length}</summary>
            {d.Inbounds.map((i) => (
              <div key={i.Port} className="row flexline extra">
                <b>{i.Name}</b>
                {i.Type} · {i.Port}
                <small>
                  {i.Enabled ? i.Live + " 个连接" : "已停用"} · {bytes(i.Used)}
                </small>
              </div>
            ))}
            <p>服务器证书 SHA-256</p>
            <code>{result?.Fingerprint}</code>
          </details>
        </>
      )}
      <div className="row flexline">
        {node.Enabled && d && !error && (
          <>
            <button
              className="btn"
              onClick={() => op("restart", "重启远程内核")}
            >
              {tr("重启内核")}
            </button>
            <button
              className="btn"
              onClick={() =>
                op(
                  d.Started ? "stop" : "start",
                  d.Started ? "停止远程内核" : "启动远程内核",
                )
              }
            >
              {d.Started ? "停止" : "启动"}
            </button>
          </>
        )}
        {node.Enabled && d && !error && (
          <button
            className="btn"
            onClick={() => op("restart-panel", "重启远程面板")}
          >
            重启面板
          </button>
        )}
        <button className="btn" onClick={() => edit(node)}>
          {tr("编辑")}
        </button>
        <button
          className="btn"
          onClick={() =>
            ui.action("node", {
              Op: "toggle",
              Node: { ID: node.ID, Enabled: !node.Enabled },
            })
          }
        >
          {node.Enabled ? "停用节点" : "启用节点"}
        </button>
        <button className="link" onClick={() => op("remove", "移除节点")}>
          移除
        </button>
      </div>
    </section>
  );
}
export function Nodes({ ui }: { ui: UI }) {
  const [item, edit] = useState<Remote | null>(null);
  const list = ui.s.Nodes || [];
  return (
    <div className="stack">
      <section className="card pad stack">
        <div className="row between flexline">
          <h2>远程服务器 · {list.length}</h2>
          <button className="btn primary" onClick={() => edit(initial)}>
            <Plus />
            {tr("添加节点")}
          </button>
        </div>
        <small>
          在另一台 SingUI 的面板设置中创建 API
          令牌。仅监控权限可查看节点，操作内核需要运维权限。
        </small>
        {item && (
          <form
            className="fields"
            onSubmit={async (e) => {
              e.preventDefault();
              try {
                const { Pin, ...Node } = item;
                await api("node", { Op: "save", Node });
                edit(null);
                location.reload();
              } catch (err) {
                ui.toast((err as Error).message);
              }
            }}
          >
            {(["Name", "URL", "Token"] as const).map((k, j) => (
              <label key={k}>
                {["节点名称", "HTTPS 面板地址（含子目录）", "API 令牌"][j]}
                <input
                  required={k !== "Token" || !item.ID}
                  type={["text", "url", "password"][j]}
                  value={item[k] || ""}
                  placeholder={k === "Token" && item.ID ? "留空保留原值" : ""}
                  autoComplete="off"
                  onChange={(e) => edit({ ...item, [k]: e.target.value })}
                />
              </label>
            ))}
            <details className="full">
              <summary>自定义 CA 与双向 TLS</summary>
              <div className="stack extra">
                {(["CA", "Certificate", "Key"] as const).map((k, j) => (
                  <label key={k}>
                    {["服务器 CA", "客户端证书", "客户端私钥"][j]} · PEM
                    <textarea
                      value={item[k] || ""}
                      onChange={(e) => edit({ ...item, [k]: e.target.value })}
                    />
                  </label>
                ))}
                {item.Pin && <code>客户端指纹 {item.Pin}</code>}
              </div>
            </details>
            <div className="full row">
              <button className="btn primary">{tr("保存节点")}</button>
              <button className="btn" type="button" onClick={() => edit(null)}>
                {tr("取消")}
              </button>
            </div>
          </form>
        )}
      </section>
      {list.map((n) => (
        <NodeCard key={n.ID} node={n} ui={ui} edit={edit} />
      ))}
    </div>
  );
}
