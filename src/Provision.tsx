import { useState, useEffect, useRef } from "react";
import { X } from "lucide-react";
import { type UI, type Remote, api } from "./model";

export async function eachNode(
  list: Remote[],
  run: (n: Remote) => Promise<void>,
) {
  let next = 0;
  await Promise.all(
    Array.from({ length: Math.min(list.length, 5) }, async () => {
      while (next < list.length) await run(list[next++]);
    }),
  );
}

type Catalog = {
  Version: number;
  Legacy: boolean;
  Inbounds: { ID: string; Name: string; Type: string; Port: number }[];
};
export function Provision({
  nodes,
  close,
  ui,
  refresh,
}: {
  nodes: Remote[];
  close: () => void;
  ui: UI;
  refresh: (n: Remote) => Promise<unknown>;
}) {
  const [options, show] = useState<Record<string, Catalog>>({}),
    [errors, fail] = useState<Record<string, string>>({}),
    [selection, choose] = useState<Record<string, string>>({});
  const [name, setName] = useState(""),
    [quota, setQuota] = useState(""),
    [expiry, setExpiry] = useState(""),
    [phase, setPhase] = useState("ready"),
    [results, report] = useState<Record<string, string>>({});
  const pending = useRef(false);
  const endpoint = (n: Remote, action: string) =>
    "remote/" + n.ID + "/" + n.Revision + "/" + action;
  useEffect(() => {
    let current = true;
    eachNode(nodes, async (n) => {
      if (!current) return;
      try {
        const v = await api<Catalog>(endpoint(n, "user-targets"));
        if (!v.Inbounds?.length) throw Error("没有可绑定的已启用入站");
        if (current) show((old) => ({ ...old, [n.ID]: v }));
      } catch (e) {
        if (current) fail((old) => ({ ...old, [n.ID]: (e as Error).message }));
      }
    });
    return () => {
      current = false;
    };
  }, [nodes]);
  const limited = Object.values(options).some((o) => o.Legacy);
  const ready =
    !!name.trim() &&
    nodes.every((n) => !!selection[n.ID]) &&
    !(limited && +quota > 0);
  const submit = () => {
    if (!ready || phase !== "ready") return;
    ui.open({
      kind: "confirm",
      title: "确认跨节点创建用户？",
      message:
        nodes
          .map(
            (n) =>
              n.Name +
              " · " +
              options[n.ID].Inbounds.find((i) => i.ID === selection[n.ID])
                ?.Name,
          )
          .join("、") +
        " 将分别添加 " +
        name.trim() +
        "。每台的配额为 " +
        (+quota ? quota + " GiB" : "不限") +
        "，到期日为 " +
        (expiry || "不限") +
        "。",
      run: async () => {
        if (pending.current) return;
        pending.current = true;
        setPhase("pending");
        ui.open(null);
        await eachNode(nodes, async (n) => {
          let message = "已创建";
          try {
            await api(endpoint(n, "create-user"), {
              Version: options[n.ID].Version,
              Inbound: selection[n.ID],
              Name: name.trim(),
              Quota: +quota,
              Expiry: expiry,
            });
            await refresh(n).catch(() => {});
          } catch (e) {
            message = "失败 · " + (e as Error).message;
          }
          report((old) => ({ ...old, [n.ID]: message }));
        });
        setPhase("complete");
      },
    });
  };
  return (
    <form
      className="card pad stack provision"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <div className="row between">
        <h2>跨节点创建用户 · {nodes.length}</h2>
        <button
          className="icon"
          type="button"
          disabled={phase === "pending"}
          onClick={close}
          aria-label="关闭"
        >
          <X />
        </button>
      </div>
      <small>
        每台节点独立生成凭据、订阅和配额。同名用户不会被覆盖。各节点分别保存，单台失败时已成功的节点保留更改。
      </small>
      <div className="fields">
        <label className="full">
          用户名
          <input
            autoFocus
            required
            value={name}
            onChange={(e) => setName(e.target.value)}
            disabled={phase !== "ready"}
          />
        </label>
        <label>
          每台配额（GiB）
          <input
            type="number"
            min="0"
            max="8000000000"
            step="any"
            value={quota}
            placeholder="0 · 不限"
            disabled={phase !== "ready" || (limited && !quota)}
            onChange={(e) => setQuota(e.target.value)}
          />
        </label>
        <label>
          到期日期（UTC）
          <input
            type="date"
            min={new Date().toISOString().slice(0, 10)}
            value={expiry}
            disabled={phase !== "ready"}
            onChange={(e) => setExpiry(e.target.value)}
          />
        </label>
      </div>
      {limited && <small>所选节点含旧版内核，无法统一设置流量配额。</small>}
      {nodes.map((n) => (
        <div key={n.ID} className="row flexline">
          <div className="grow">
            <b>{n.Name}</b>
            <small>{n.URL}</small>
          </div>
          {errors[n.ID] ? (
            <small className="danger">{errors[n.ID]}</small>
          ) : options[n.ID] ? (
            <select
              aria-label={n.Name + " 入站"}
              disabled={phase !== "ready"}
              value={selection[n.ID] || ""}
              required
              onChange={(e) => choose({ ...selection, [n.ID]: e.target.value })}
            >
              <option value="">选择入站</option>
              {options[n.ID].Inbounds.map((i) => (
                <option value={i.ID} key={i.ID}>
                  {i.Name} · {i.Type} / {i.Port}
                </option>
              ))}
            </select>
          ) : (
            <small>读取入站…</small>
          )}
          {results[n.ID] && (
            <span
              role="status"
              className={results[n.ID] === "已创建" ? "badge good" : "danger"}
            >
              {results[n.ID]}
            </span>
          )}
        </div>
      ))}
      <div className="row flexline">
        <div className="spacer" />
        <button
          type="button"
          className="btn"
          disabled={phase === "pending"}
          onClick={close}
        >
          {phase === "complete" ? "完成" : "取消"}
        </button>
        {phase !== "complete" && (
          <button
            className="btn primary"
            disabled={!ready || phase === "pending"}
          >
            {phase === "pending" ? "正在创建…" : "创建用户"}
          </button>
        )}
      </div>
    </form>
  );
}
