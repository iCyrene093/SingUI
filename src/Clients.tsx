import { tr } from "./i18n";
import { ClashEditor } from "./ClashEditor";
import { useState, useEffect } from "react";
import {
  type Host,
  type User,
  type UI,
  download,
  api,
  bytes,
  newUser,
  ssFull,
} from "./model";
import { ArrowUp, ArrowDown, Trash2, Pencil, X } from "lucide-react";
const changeList = (list: string[] = [], value: string, add: boolean) =>
  add ? [...new Set([...list, value])] : list.filter((v) => v !== value);
function confirm(
  ui: UI,
  title: string,
  message: string,
  run: () => Promise<void>,
) {
  ui.open({ kind: "confirm", title, message, run });
}
export function UserTools({ ui, rows }: { ui: UI; rows: User[] }) {
  const c = ui.s.Config,
    groups = c.Groups || [],
    [op, set] = useState("enable"),
    [value, input] = useState(""),
    [name, rename] = useState(""),
    [group, select] = useState(""),
    [batch, write] = useState(""),
    [assign, bind] = useState("");
  const selected = new Set(rows.map((u) => u.ID));
  const newNames = batch
    .split("\n")
    .map((v) => v.trim())
    .filter(Boolean);
  const attachBlocked =
    op === "attach" &&
    c.Inbounds.some((i) => i.ID === value && ssFull(i, c.Users, rows.length));
  const batchBlocked = c.Inbounds.some(
    (i) => i.ID === assign && ssFull(i, c.Users, newNames.length),
  );
  const ops: Record<string, string> = {
    enable: "启用",
    disable: "停用",
    add: "加入分组",
    remove: "移出分组",
    attach: "关联入站",
    detach: "解除绑定",
    adjust: "调整配额 (± GB)",
    quota: "设置配额 (GB)",
    extend: "延长有效期 (天)",
    reset: "清零流量",
    rotate: "重置订阅地址",
    export: "导出用户",
    delete: "删除用户",
  };
  function run() {
    if (op === "export") {
      download("users.json", rows);
      return;
    }
    const update = (u: User) => {
      if (!selected.has(u.ID)) return u;
      switch (op) {
        case "enable":
        case "disable":
          return { ...u, Enabled: op === "enable" };
        case "rotate":
          return { ...u, Token: "" };
        case "add":
        case "remove":
          return {
            ...u,
            Groups: changeList(u.Groups || [], value, op === "add"),
          };
        case "attach":
        case "detach":
          return {
            ...u,
            Inbounds: changeList(u.Inbounds, value, op === "attach"),
          };
        case "adjust":
          return { ...u, Quota: Math.max(0, u.Quota + Number(value)) };
        case "quota":
          return { ...u, Quota: Number(value) };
        case "extend":
          return {
            ...u,
            Expiry: new Date(
              Math.max(Date.now(), Date.parse(u.Expiry) || 0) +
                Number(value) * 86400000,
            )
              .toISOString()
              .slice(0, 10),
          };
        default:
          return u;
      }
    };
    const next = c.Users.map(update).filter(
      (u) => op !== "delete" || !selected.has(u.ID),
    );
    const example = next.find((u) => selected.has(u.ID));
    const preview =
      example && (op === "extend" || op === "adjust" || op === "quota")
        ? "。" +
          example.Name +
          " 将变更为 " +
          (op === "extend"
            ? example.Expiry
            : example.Quota
              ? example.Quota + " GB"
              : "不限流量")
        : "";
    confirm(
      ui,
      ops[op] + " · " + rows.length + " 人",
      rows
        .slice(0, 5)
        .map((u) => u.Name)
        .join("、") +
        (rows.length > 5 ? " 等" : "") +
        preview,
      () =>
        op === "reset"
          ? ui.action("reset", { IDs: [...selected] })
          : ui.apply({ ...c, Users: next }),
    );
  }
  const add = (items: User[]) => {
    if (
      !items.length ||
      !items.every(
        (u) =>
          typeof u?.Name === "string" &&
          Array.isArray(u.Inbounds) &&
          Array.isArray(u.Groups || []),
      )
    )
      return ui.toast("用户数据格式无效");
    confirm(
      ui,
      "添加 " + items.length + " 名用户？",
      "导入数据会保留原有凭据，入站 ID 必须在本机存在。",
      () =>
        ui.apply({
          ...c,
          Users: [...c.Users, ...items],
          Groups: [
            ...new Set([...groups, ...items.flatMap((u) => u.Groups || [])]),
          ],
        }),
    );
  };
  function updateGroup(next: string) {
    const change = (g: string) => (g === group ? next : g);
    confirm(
      ui,
      next ? (group ? "重命名分组" : "新建分组") : "删除分组？",
      next || "保留组内用户，移除专属订阅主机。",
      () =>
        ui.apply({
          ...c,
          Groups: group
            ? groups.map(change).filter(Boolean)
            : [...groups, next],
          Users: c.Users.map((u) => ({
            ...u,
            Groups: u.Groups?.map(change).filter(Boolean),
          })),
          Hosts: c.Hosts?.map((h) => ({
            ...h,
            Group: group ? change(h.Group) : h.Group,
          })).filter((_, j) => !!next || c.Hosts![j].Group !== group),
        }),
    );
  }
  return (
    <div className="subtools">
      {!!rows.length && (
        <form
          className="row flexline"
          onSubmit={(e) => {
            e.preventDefault();
            if (!attachBlocked) run();
          }}
        >
          <strong>已选 {rows.length} 人</strong>
          <select
            aria-label={tr("批量操作")}
            value={op}
            onChange={(e) => {
              set(e.target.value);
              input("");
            }}
          >
            {Object.keys(ops).map((k) => (
              <option
                key={k}
                value={k}
                disabled={ui.s.LegacyCore && (k === "adjust" || k === "quota")}
              >
                {ops[k]}
              </option>
            ))}
          </select>
          {["add", "remove", "attach", "detach"].includes(op) && (
            <select
              required
              value={value}
              onChange={(e) => input(e.target.value)}
            >
              <option value="">选择目标</option>
              {["add", "remove"].includes(op)
                ? groups.map((g) => <option key={g}>{g}</option>)
                : c.Inbounds.filter((i) => i.Type !== "direct").map((i) => (
                    <option
                      key={i.ID}
                      value={i.ID}
                      disabled={
                        op === "attach" && ssFull(i, c.Users, rows.length)
                      }
                    >
                      {i.Name}
                    </option>
                  ))}
            </select>
          )}
          {["adjust", "quota", "extend"].includes(op) && (
            <input
              required
              type="number"
              min={op === "adjust" ? -8000000000 : op === "extend" ? 1 : 0}
              max={op === "extend" ? 36500 : 8000000000}
              step={op === "extend" ? 1 : "any"}
              value={value}
              onChange={(e) => input(e.target.value)}
            />
          )}
          <button className="btn primary" disabled={attachBlocked}>
            执行
          </button>
          {attachBlocked && <small>{tr("ChaCha20 只能绑定一个用户。")}</small>}
        </form>
      )}
      <details>
        <summary>{tr("分组管理与批量添加")}</summary>
        <div className="stack extra">
          <div className="row flexline">
            <select
              value={group}
              onChange={(e) => {
                select(e.target.value);
                rename(e.target.value);
              }}
            >
              <option value="">{tr("新建分组")}</option>
              {groups.map((g) => (
                <option key={g}>{g}</option>
              ))}
            </select>
            <input
              placeholder="分组名称"
              value={name}
              onChange={(e) => rename(e.target.value)}
            />
            <button
              className="btn"
              disabled={!name.trim() || groups.includes(name.trim())}
              onClick={() => updateGroup(name.trim())}
            >
              {group ? "重命名" : "创建"}
            </button>
            {group && (
              <button className="btn" onClick={() => updateGroup("")}>
                删除分组
              </button>
            )}
          </div>
          <textarea
            placeholder="每行一个用户名，凭据保存时自动生成"
            value={batch}
            onChange={(e) => write(e.target.value)}
          />
          <div className="row flexline">
            <select value={assign} onChange={(e) => bind(e.target.value)}>
              <option value="">暂不绑定</option>
              {c.Inbounds.filter((i) => i.Type !== "direct").map((i) => (
                <option
                  key={i.ID}
                  value={i.ID}
                  disabled={ssFull(i, c.Users, newNames.length)}
                >
                  {i.Name}
                </option>
              ))}
            </select>
            <button
              className="btn"
              disabled={!newNames.length || batchBlocked}
              onClick={() =>
                add(
                  newNames.map((Name) => ({
                    ...newUser(assign),
                    Name,
                    Groups: group ? [group] : [],
                  })),
                )
              }
            >
              批量添加{group ? "到 " + group : ""}
            </button>
            {batchBlocked && <small>{tr("ChaCha20 只能绑定一个用户。")}</small>}
            <label className="btn">
              导入 JSON
              <input
                hidden
                type="file"
                accept=".json"
                onChange={async (e) => {
                  const f = e.target.files?.[0];
                  e.target.value = "";
                  if (!f) return;
                  try {
                    add(JSON.parse(await f.text()));
                  } catch {
                    ui.toast("导入文件无效");
                  }
                }}
              />
            </label>
            <small>勾选后可批量操作，导出文件包含凭据。</small>
          </div>
        </div>
      </details>
    </div>
  );
}
type Detail = {
  Last: number;
  History: Record<string, number>;
  Active: Record<string, number>;
  Devices: { ID: string; Client: string; Blocked: boolean; Seen: number }[];
  Days: { Day: number; Up: number; Down: number }[];
};
const date = (t: number) =>
  t ? new Date(t * 1000).toLocaleString() : "暂无记录";
export function ActivityView({
  ui,
  u,
  close,
}: {
  ui: UI;
  u: User;
  close: () => void;
}) {
  const [detail, show] = useState<Detail>(),
    [count, reload] = useState(0);
  useEffect(() => {
    let live = true;
    api<Detail>("activity?id=" + encodeURIComponent(u.ID))
      .then((d) => {
        if (live) show(d);
      })
      .catch((e) => ui.toast(e.message));
    return () => {
      live = false;
    };
  }, [count, u.ID]);
  const manage = async (action: string, more = {}) => {
    try {
      await api(action, { ID: u.ID, ...more });
      reload((v) => v + 1);
    } catch (e) {
      ui.toast((e as Error).message);
    }
  };
  return (
    <div className="pad stack inset">
      <div className="row between">
        <h2>{u.Name} · 活动与设备</h2>
        <button onClick={close} aria-label="关闭活动">
          <X />
        </button>
      </div>
      <small>
        上次在线 {date(detail?.Last || 0)} · {ui.s.Usage[u.ID].Live} 个连接
      </small>
      <div className="row flexline">
        <strong>来源 IP</strong>
        {Object.entries({ ...detail?.History, ...detail?.Active }).map(
          ([ip]) => (
            <span
              className="badge"
              key={ip}
              title={date(detail?.History?.[ip] || 0)}
            >
              {ip} · {detail?.Active?.[ip] || 0}
            </span>
          ),
        )}
        <button className="link" onClick={() => manage("clear-ips")}>
          清除历史
        </button>
      </div>
      <strong>已登记设备 · {detail?.Devices?.length || 0}</strong>
      {detail?.Devices?.map((d) => (
        <div className="row flexline" key={d.ID}>
          <span>{d.Client || d.ID}</span>
          <small>{date(d.Seen)}</small>
          {["remove", d.Blocked ? "allow" : "block"].map((Op, j) => (
            <button
              key={Op}
              className="btn"
              onClick={() => manage("device", { Device: d.ID, Op })}
            >
              {j ? (d.Blocked ? "解除封禁" : "封禁") : "解绑"}
            </button>
          ))}
        </div>
      ))}
      <details>
        <summary>每日用量与校正</summary>
        <div className="stack extra">
          {detail?.Days?.slice()
            .reverse()
            .map((d) => (
              <div key={d.Day}>
                {new Date(d.Day * 86400000).toISOString().slice(0, 10)}　↑{" "}
                {bytes(d.Up)}　↓ {bytes(d.Down)}
              </div>
            ))}
          <form
            className="row flexline"
            onSubmit={(e) => {
              e.preventDefault();
              const f = new FormData(e.currentTarget);
              confirm(ui, "覆盖当前用量？", "历史记录保留。", () =>
                ui.action("reset", {
                  ID: u.ID,
                  Up: Math.round(Number(f.get("up")) * 1048576),
                  Down: Math.round(Number(f.get("down")) * 1048576),
                }),
              );
            }}
          >
            {["up", "down"].map((name, j) => (
              <input
                key={name}
                type="number"
                min="0"
                step="any"
                required
                name={name}
                placeholder={(j ? "下载" : "上传") + " MB"}
              />
            ))}
            <button className="btn">校正用量</button>
          </form>
        </div>
      </details>
    </div>
  );
}
export function InboundTools({
  ui,
  rows,
}: {
  ui: UI;
  rows: UI["s"]["Config"]["Inbounds"];
}) {
  const c = ui.s.Config,
    ids = new Set(rows.map((i) => i.ID));
  const run = (key: string) => {
    const users = c.Users.filter((u) => u.Inbounds.some((id) => ids.has(id)));
    confirm(
      ui,
      key + "？",
      "当前筛选范围包含 " +
        rows.length +
        " 个入站和 " +
        users.length +
        " 名用户。删除入站会解除关联，用户仍将保留。",
      () => {
        if (key === "重置入站流量" || key === "重置关联用户流量")
          return ui.action("reset", {
            IDs: key === "重置入站流量" ? [...ids] : users.map((u) => u.ID),
          });
        if (key === "解除全部绑定" || key === "删除入站")
          return ui.apply({
            ...c,
            Inbounds: c.Inbounds.filter(
              (i) => key !== "删除入站" || !ids.has(i.ID),
            ),
            Hosts: c.Hosts?.filter(
              (h) => key !== "删除入站" || !ids.has(h.Inbound),
            ),
            Users: c.Users.map((u) => ({
              ...u,
              Inbounds: u.Inbounds.filter((id) => !ids.has(id)),
            })),
          });
        return ui.apply({
          ...c,
          Inbounds: c.Inbounds.map((i) =>
            ids.has(i.ID) ? { ...i, Enabled: key === "全部启用" } : i,
          ),
        });
      },
    );
  };
  return (
    <details className="subtools extra">
      <summary>{tr("批量管理与导入")}</summary>
      <div className="row flexline extra">
        {[
          "全部启用",
          "全部停用",
          "重置入站流量",
          "重置关联用户流量",
          "解除全部绑定",
          "删除入站",
        ].map((k) => (
          <button
            key={k}
            disabled={
              !rows.length ||
              (k === "重置关联用户流量" &&
                !c.Users.some((u) => u.Inbounds.some((id) => ids.has(id))))
            }
            className="btn"
            onClick={() => run(k)}
          >
            {k}
          </button>
        ))}
        <button className="btn" onClick={() => download("inbounds.json", rows)}>
          导出筛选结果
        </button>
        <label className="btn">
          导入 JSON
          <input
            type="file"
            hidden
            accept=".json"
            onChange={async (e) => {
              const file = e.target.files?.[0];
              e.target.value = "";
              if (!file) return;
              try {
                const v = JSON.parse(await file.text());
                if (!Array.isArray(v)) throw Error();
                confirm(
                  ui,
                  "导入 " + v.length + " 个入站？",
                  "仅接受 SingUI 入站，重复端口或 ID 会中止导入。",
                  () => ui.apply({ ...c, Inbounds: [...c.Inbounds, ...v] }),
                );
              } catch {
                ui.toast("导入文件无效");
              }
            }}
          />
        </label>
      </div>
    </details>
  );
}
export function SubscriptionTools({ ui }: { ui: UI }) {
  const c = ui.s.Config,
    initial: Host = {
      Name: "",
      Group: "",
      Address: "",
      SNI: "",
      Port: 0,
      Inbound: c.Inbounds.find((i) => i.Type !== "direct")?.ID || "",
      Enabled: true,
    },
    [host, edit] = useState(initial),
    [index, at] = useState(-1),
    [hosts, set] = useState(c.Hosts || []),
    [sub, change] = useState(
      c.Subscription || { Mode: "", URL: "", Interval: 0, Title: "" },
    ),
    [order, sort] = useState(c.Inbounds),
    [pendingRule, setPendingRule] = useState(false);
  const disabled =
    ui.busy ||
    index >= 0 ||
    !!host.Name ||
    !!host.Address ||
    !!host.SNI ||
    !!host.Port;
  const save = () =>
    ui.apply({ ...c, Hosts: hosts, Subscription: sub, Inbounds: order });
  function move<T>(items: T[], i: number, j: number) {
    const copy = items.slice();
    [copy[i], copy[j]] = [copy[j], copy[i]];
    return copy;
  }
  const [major, minor, patch] = (ui.s.PanelVersion || "")
    .split(".")
    .map((n) => parseInt(n, 10));
  const supportsClashRules =
    !ui.s.Remote || major > 0 || minor > 2 || (minor === 2 && patch >= 2);
  const hostsEditor = (
    <details className="subtools">
      <summary>{tr("订阅主机、顺序与负载均衡")}</summary>
      <div className="stack extra">
        <div className="fields">
          <label>
            {tr("订阅名称")}
            <input
              value={sub.Title}
              onChange={(e) => change({ ...sub, Title: e.target.value })}
            />
          </label>
          <label>
            刷新间隔 · 小时
            <input
              type="number"
              min="0"
              max="720"
              value={sub.Interval || ""}
              placeholder="客户端默认"
              onChange={(e) => change({ ...sub, Interval: +e.target.value })}
            />
          </label>
          <label>
            策略
            <select
              value={sub.Mode}
              onChange={(e) => change({ ...sub, Mode: e.target.value })}
            >
              <option value="">{tr("手动选择")}</option>
              <option value="urltest">自动选择低延迟节点</option>
            </select>
          </label>
          {sub.Mode === "urltest" && (
            <label>
              客户端测速网址
              <input
                value={sub.URL}
                placeholder="https://www.gstatic.com/generate_204"
                onChange={(e) => change({ ...sub, URL: e.target.value })}
              />
            </label>
          )}
        </div>
        <h2>附加主机</h2>
        <small>
          按下方顺序附加到原入站之前，端口与 SNI
          留空时沿用入站设置。修改后请保存订阅设置。
        </small>
        {hosts.map((h, j) => (
          <div className="row flexline" key={j}>
            <input
              type="checkbox"
              aria-label={"启用 " + h.Name}
              disabled={index === j}
              checked={h.Enabled}
              onChange={() =>
                set(
                  hosts.map((a, k) =>
                    k === j ? { ...a, Enabled: !a.Enabled } : a,
                  ),
                )
              }
            />
            <b>{h.Name}</b>
            <small>
              {h.Address} · {h.Group || "全部分组"}
            </small>
            <div className="spacer" />
            <div className="operations row">
              <button
                title="编辑主机"
                disabled={index >= 0}
                onClick={() => {
                  edit(h);
                  at(j);
                }}
              >
                <Pencil />
              </button>
              <button
                title="上移"
                disabled={!j || index >= 0}
                onClick={() => set(move(hosts, j, j - 1))}
              >
                <ArrowUp />
              </button>
              <button
                title="下移"
                disabled={j === hosts.length - 1 || index >= 0}
                onClick={() => set(move(hosts, j, j + 1))}
              >
                <ArrowDown />
              </button>
              <button
                title="移除主机"
                disabled={index >= 0}
                onClick={() => set(hosts.filter((_, k) => k !== j))}
              >
                <Trash2 />
              </button>
            </div>
          </div>
        ))}
        <form
          className="row flexline"
          onSubmit={(e) => {
            e.preventDefault();
            set(
              index < 0
                ? [...hosts, host]
                : hosts.map((h, k) => (k === index ? host : h)),
            );
            edit(initial);
            at(-1);
          }}
        >
          <select
            required
            aria-label="目标入站"
            value={host.Inbound}
            onChange={(e) => edit({ ...host, Inbound: e.target.value })}
          >
            {c.Inbounds.filter((i) => i.Type !== "direct").map((i) => (
              <option key={i.ID} value={i.ID}>
                {i.Name}
              </option>
            ))}
          </select>
          <select
            value={host.Group}
            onChange={(e) => edit({ ...host, Group: e.target.value })}
          >
            <option value="">{tr("全部分组")}</option>
            {c.Groups?.map((g) => (
              <option key={g}>{g}</option>
            ))}
          </select>
          {(["Name", "Address", "SNI"] as const).map((key, j) => (
            <input
              required={j !== 2}
              key={key}
              value={host[key]}
              placeholder={["显示名称", "主机地址", "SNI"][j]}
              onChange={(e) => edit({ ...host, [key]: e.target.value })}
            />
          ))}
          <input
            type="number"
            min="1"
            max="65535"
            value={host.Port || ""}
            placeholder={tr("端口")}
            onChange={(e) => edit({ ...host, Port: +e.target.value })}
          />
          <button className="btn">{index < 0 ? "添加主机" : "更新主机"}</button>
          {(index >= 0 ||
            host.Name ||
            host.Address ||
            host.SNI ||
            host.Port > 0) && (
            <button
              type="button"
              className="link"
              onClick={() => {
                at(-1);
                edit(initial);
              }}
            >
              {tr("取消")}
            </button>
          )}
        </form>
        <div className="row flexline">
          <button
            className="link"
            disabled={index >= 0}
            onClick={() => set(hosts.map((h) => ({ ...h, Enabled: true })))}
          >
            {tr("全部启用")}
          </button>
          <button
            className="link"
            disabled={index >= 0}
            onClick={() => set(hosts.map((h) => ({ ...h, Enabled: false })))}
          >
            {tr("全部停用")}
          </button>
          <button
            className="link"
            disabled={index >= 0}
            onClick={() => set([])}
          >
            清空主机
          </button>
        </div>
        <details>
          <summary>入站顺序</summary>
          {order.map((i, j) => (
            <div className="row between extra" key={i.ID}>
              {i.Name}
              <div className="operations row">
                <button
                  title="上移"
                  disabled={!j}
                  onClick={() => sort(move(order, j, j - 1))}
                >
                  <ArrowUp />
                </button>
                <button
                  title="下移"
                  disabled={j === order.length - 1}
                  onClick={() => sort(move(order, j, j + 1))}
                >
                  <ArrowDown />
                </button>
              </div>
            </div>
          ))}
        </details>
        <button
          className="btn primary self"
          disabled={disabled || pendingRule}
          onClick={save}
        >
          {tr("保存订阅设置")}
        </button>
      </div>
    </details>
  );
  return (
    <>
      {supportsClashRules ? (
        <ClashEditor
          value={sub.Clash}
          onPending={setPendingRule}
          onChange={(Clash) => change({ ...sub, Clash })}
          disabled={disabled}
          save={save}
        />
      ) : (
        <div className="subtools">
          <small>
            {tr(
              "配置 Clash 订阅规则需先将此节点升级至 v0.2.2alpha 或更高版本。",
            )}
          </small>
        </div>
      )}
      {hostsEditor}
    </>
  );
}
