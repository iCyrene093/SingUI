import { tr } from "./i18n";
import { useState } from "react";
import { api, download, type UI, type Config, type Outbound } from "./model";
type Test = { Index: number; Target: string; Partial: boolean };
export function RuleTools({ ui }: { ui: UI }) {
  const c = ui.s.Config,
    [raw, set] = useState(JSON.stringify(c.RuleSets || [], null, 2)),
    [test, show] = useState<Test>();
  return (
    <div className="subtools stack">
      <details>
        <summary>管理 sing-box 规则集 · {c.RuleSets?.length || 0}</summary>
        <div className="stack extra">
          <small>
            支持内联、本地与远程规则集。远程文件由内核按 update_interval
            更新。保存后可在路由规则中按标签匹配。
          </small>
          <textarea
            className="editor"
            spellCheck={false}
            aria-label="规则集 JSON"
            value={raw}
            onChange={(e) => set(e.target.value)}
          />
          <div className="row flexline">
            {["inline", "local", "remote"].map((type, j) => (
              <button
                key={type}
                className="btn"
                onClick={() => {
                  try {
                    const a = JSON.parse(raw);
                    a.push({
                      type,
                      tag: "set-" + (a.length + 1),
                      ...[
                        { rules: [{ domain_suffix: ["example.org"] }] },
                        { path: "/etc/sing-box/example.srs", format: "binary" },
                        {
                          url: "https://example.org/rules.srs",
                          format: "binary",
                          update_interval: "1d",
                        },
                      ][j],
                    });
                    set(JSON.stringify(a, null, 2));
                  } catch {
                    ui.toast("请检查 JSON 数组");
                  }
                }}
              >
                {tr("添加")}
                {["内联", "本地", "远程"][j]}规则集
              </button>
            ))}
            <button
              className="btn primary"
              onClick={() => {
                try {
                  const RuleSets = JSON.parse(raw);
                  if (!Array.isArray(RuleSets)) throw Error();
                  ui.apply({ ...c, RuleSets });
                } catch {
                  ui.toast("请检查规则集 JSON 数组");
                }
              }}
            >
              保存规则集
            </button>
          </div>
        </div>
      </details>
      <details>
        <summary>{tr("模拟路由匹配")}</summary>
        <form
          className="fields extra"
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              show(
                await api(
                  "route-test",
                  Object.fromEntries(new FormData(e.currentTarget)),
                ),
              );
            } catch (e) {
              ui.toast((e as Error).message);
            }
          }}
        >
          {["Domain", "IP", "Source", "Protocol", "User"].map((k, j) => (
            <input
              key={k}
              name={k}
              placeholder={
                ["域名", "目标 IP", "来源 IP", "协议", "认证用户"][j]
              }
            />
          ))}
          <select name="Inbound">
            <option value="">{tr("选择入站")}</option>
            {c.Inbounds.map((i) => (
              <option value={i.ID} key={i.ID}>
                {i.Name}
              </option>
            ))}
          </select>
          <select name="Network">
            <option>tcp</option>
            <option>udp</option>
          </select>
          <button className="btn">{tr("预览匹配")}</button>
          <small className="full">
            本地模拟，不发起网络连接。跳过原生高级规则与外部规则集。
          </small>
          {test && (
            <b className="full">
              {test.Partial ? "部分匹配 · " : ""}
              {test.Index ? "第 " + test.Index + " 条" : "默认出站"} →{" "}
              {test.Target}
            </b>
          )}
        </form>
      </details>
    </div>
  );
}
export function ImportCore({ ui }: { ui: UI }) {
  const [raw, set] = useState("");
  return (
    <details className="card pad">
      <summary>{tr("导入 sing-box 原生配置")}</summary>
      <div className="stack extra">
        <button
          className="btn self"
          onClick={async () => {
            try {
              const cfg = await api<Config>("defaults");
              if (
                cfg.Version !== ui.s.Config.Version ||
                !cfg.Users ||
                !cfg.Inbounds
              )
                throw Error("请刷新后重试");
              ui.open({
                kind: "confirm",
                title: "恢复初始网络配置？",
                message:
                  "将删除用户、入站、出站、分组、路由和订阅设置，恢复系统 DNS。管理员、远程节点和通知设置将保留。请先备份。",
                run: () => ui.apply(cfg),
              });
            } catch (e) {
              ui.toast((e as Error).message);
            }
          }}
          disabled={ui.s.Demo}
        >
          恢复初始网络配置
        </button>
        <small>
          使用服务器上的绝对路径。导入会替换当前网络配置、用户与订阅设置，无法转换的条目将保留为原生配置。请先备份。
        </small>
        <textarea
          aria-label="原生配置"
          className="editor"
          spellCheck={false}
          value={raw}
          onChange={(e) => set(e.target.value)}
          placeholder="粘贴完整 JSON 配置"
        />
        <div className="row flexline">
          <label className="btn">
            {tr("选择 JSON 文件")}
            <input
              type="file"
              hidden
              accept=".json"
              onChange={async (e) => {
                const f = e.target.files?.[0];
                e.target.value = "";
                if (!f) return;
                try {
                  set(await f.text());
                } catch {
                  ui.toast("无法读取配置文件");
                }
              }}
            />
          </label>
          <button
            className="btn primary"
            onClick={async () => {
              try {
                const next = await api<Config>(
                  "import-native",
                  JSON.parse(raw),
                );
                ui.open({
                  kind: "confirm",
                  title: "替换当前配置？",
                  message:
                    "识别到 " +
                    next.Inbounds.length +
                    " 个托管入站、" +
                    (next.Native?.Inbounds?.length || 0) +
                    " 个原生入站和 " +
                    next.Users.length +
                    " 名用户。旧订阅链接将失效。",
                  run: () => ui.apply(next),
                });
              } catch (e) {
                ui.toast((e as Error).message);
              }
            }}
          >
            检查导入内容
          </button>
        </div>
      </div>
    </details>
  );
}
export function OutTools({ ui }: { ui: UI }) {
  const c = ui.s.Config,
    [raw, set] = useState(""),
    [name, rename] = useState(""),
    [url, change] = useState("");
  const sources = c.Sources || [];
  function save(text: string, source?: number) {
    try {
      const data = JSON.parse(text),
        list: Outbound[] = Array.isArray(data) ? data : data.outbounds;
      if (
        !list?.length ||
        !list.every(
          (o) =>
            typeof o?.tag === "string" &&
            o.tag.trim() &&
            typeof o.type === "string" &&
            o.type &&
            !["direct", "reject"].includes(o.tag),
        )
      )
        throw Error();
      const old = new Set(source !== undefined ? sources[source].Tags : []),
        tags = list.map((o) => o.tag);
      const current = c.Outbounds.filter((o) => !old.has(o.tag));
      const incoming = new Set(tags);
      if (
        incoming.size !== tags.length ||
        current.some((o) => incoming.has(o.tag))
      ) {
        ui.toast("已存在同名出站，请修改标签");
        return;
      }
      const Sources = sources.slice();
      if (source !== undefined)
        Sources[source] = { ...sources[source], Tags: tags };
      else if (url) Sources.push({ Name: name, URL: url, Tags: tags });
      ui.open({
        kind: "confirm",
        title: "导入 " + list.length + " 条出站？",
        message:
          "来源必须可信。" +
          (old.size ? "将替换此来源原有出站。" : "") +
          "导入标签包括 " +
          tags.slice(0, 6).join("、"),
        run: () =>
          ui.apply({ ...c, Sources, Outbounds: [...current, ...list] }),
      });
    } catch {
      ui.toast(
        "请提供带唯一 tag 的 sing-box 出站数组，保留标签 direct 不可导入",
      );
    }
  }
  async function refresh(index?: number) {
    const src = index === undefined ? url : sources[index].URL;
    try {
      const list = await api("source", { URL: src });
      save(JSON.stringify(list), index);
    } catch (e) {
      ui.toast((e as Error).message);
    }
  }
  return (
    <details className="subtools">
      <summary>{tr("订阅来源和批量导入")}</summary>
      <div className="stack extra">
        {sources.map((s, j) => (
          <div key={j} className="row flexline">
            <b>{s.Name}</b>
            <small>{s.Tags?.length ?? 0} 条出站</small>
            <button className="link" onClick={() => refresh(j)}>
              {tr("刷新")}
            </button>
            <button
              className="link"
              disabled={!j}
              onClick={() => {
                const Sources = sources.slice();
                [Sources[j], Sources[j - 1]] = [Sources[j - 1], Sources[j]];
                ui.apply({ ...c, Sources });
              }}
            >
              上移
            </button>
            <button
              className="link"
              onClick={() =>
                ui.open({
                  kind: "confirm",
                  title: "移除订阅来源？",
                  message: "已导入的出站继续保留。",
                  run: () =>
                    ui.apply({
                      ...c,
                      Sources: sources.filter((_, k) => k !== j),
                    }),
                })
              }
            >
              移除
            </button>
          </div>
        ))}
        <div className="row flexline">
          <input
            value={name}
            onChange={(e) => rename(e.target.value)}
            placeholder="来源名称"
          />
          <input
            value={url}
            onChange={(e) => change(e.target.value)}
            placeholder="HTTPS 订阅地址"
          />
          <button
            className="btn"
            disabled={!name || !url}
            onClick={() => refresh()}
          >
            读取订阅
          </button>
        </div>
        <small>
          支持 sing-box JSON，支持公网 HTTPS
          直链，不跟随重定向。导入前请检查凭据、标签和链式代理设置。
        </small>
        <textarea
          aria-label="出站 JSON"
          spellCheck={false}
          value={raw}
          onChange={(e) => set(e.target.value)}
          placeholder="也可粘贴 outbounds 数组"
        />
        <div className="row flexline">
          <button
            className="btn primary"
            disabled={!raw.trim() || !!url}
            onClick={() => save(raw)}
          >
            导入 JSON
          </button>
          <button
            className="btn"
            onClick={() => download("outbounds.json", c.Outbounds)}
          >
            导出出站
          </button>
        </div>
      </div>
    </details>
  );
}
type Group = { Tag: string; Selected: string; Items: Record<string, number> };
export function Balances({ ui }: { ui: UI }) {
  const [result, show] = useState<Group[]>([]),
    [busy, wait] = useState(false);
  async function run(Op: string, Tag = "", Member = "") {
    wait(true);
    try {
      const data = await api<{ Groups: Group[]; Delay?: number }>("balance", {
        Op,
        Tag,
        Member,
      });
      show(data.Groups);
      if (Op === "test")
        ui.toast(
          data.Delay !== undefined
            ? Tag + " · " + data.Delay + " ms"
            : ui.s.External
              ? "已启动内核测速，稍后刷新查看组内延迟"
              : "测速完成",
        );
      else if (Op === "select") ui.toast("已切换至 " + Member);
    } catch (e) {
      ui.toast((e as Error).message);
    } finally {
      wait(false);
    }
  }
  return (
    <details
      className="subtools"
      onToggle={(e) => {
        if (e.currentTarget.open && !ui.s.Demo && !ui.s.LegacyCore) run("list");
      }}
    >
      <summary>策略组与延迟</summary>
      <div className="stack extra">
        <small>
          切换仅影响当前内核运行状态。永久设置请编辑 selector
          的默认成员。外置内核异步测试，延迟显示在策略组成员旁。
        </small>
        <div className="row flexline">
          <button
            disabled={busy || ui.s.Demo || ui.s.LegacyCore}
            className="btn"
            onClick={() => run("list")}
          >
            刷新状态
          </button>
          {ui.s.Config.Outbounds.map((o) => (
            <button
              key={o.tag}
              className="btn"
              disabled={busy || ui.s.Demo || ui.s.LegacyCore}
              onClick={() => run("test", o.tag)}
            >
              测速 · {o.tag}
            </button>
          ))}
        </div>
        {result.map((g) => (
          <div className="row flexline" key={g.Tag}>
            <strong>{g.Tag}</strong>
            {Object.entries(g.Items).map(([m, ms]) => (
              <button
                className={"btn " + (m === g.Selected ? "primary" : "")}
                disabled={
                  busy ||
                  ui.s.Config.Outbounds.find((o) => o.tag === g.Tag)?.type !==
                    "selector"
                }
                key={m}
                onClick={() => run("select", g.Tag, m)}
              >
                {m}
                {ms > 0 ? " · " + ms + " ms" : ""}
              </button>
            ))}
          </div>
        ))}
      </div>
    </details>
  );
}
