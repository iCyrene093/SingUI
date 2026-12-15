import { useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowUp,
  ArrowDown,
  Plus,
  Pencil,
  Trash2,
  Upload,
  ExternalLink,
  Check,
  FileSearch,
} from "lucide-react";
import { tr } from "./i18n";
import {
  type Policy,
  type ClashRule,
  type ClashConfig,
  type RuleImport,
  emptyClash,
  presets,
  projects,
  defaultProvider,
  ruleTypes,
  parseRules,
  mergeImport,
  checkList,
  checkRule,
  fileLimit,
} from "./clash";

const labels = { PROXY: "代理组", DIRECT: "直连", REJECT: "拦截" };
function PolicySelect({
  value,
  change,
  name,
}: {
  value: Policy;
  change: (v: Policy) => void;
  name: string;
}) {
  return (
    <select
      aria-label={name}
      value={value}
      onChange={(e) => change(e.target.value as Policy)}
    >
      {(Object.keys(labels) as Policy[]).map((key) => (
        <option value={key} key={key}>
          {tr(labels[key])}
        </option>
      ))}
    </select>
  );
}

const bundles = [
  ["国内直连", "private", "lancidr", "direct", "cncidr"],
  ["广告拦截", "reject"],
  ["流媒体代理", "YouTube", "Netflix", "Spotify"],
];
function Catalog({
  rules,
  add,
}: {
  rules: ClashRule[];
  add: (rows: ClashRule[]) => void;
}) {
  const [selected, select] = useState(presets[0]);
  const [policy, setPolicy] = useState(selected.rule.Policy);
  const added = (rule: ClashRule) =>
    rules.some((r) => r.Provider?.URL === rule.Provider?.URL);
  return (
    <>
      <div className="row wrap clash-bundles">
        {bundles.map(([label, ...names]) => {
          const rows = names
            .map((name) => presets.find((p) => p.rule.Value === name)!.rule)
            .filter((r) => !added(r));
          return (
            <button
              className="btn"
              key={label}
              disabled={!rows.length}
              title={names.join(" · ")}
              onClick={() => add(rows)}
            >
              {rows.length ? <Plus /> : <Check />}
              {tr(label)}
            </button>
          );
        })}
      </div>
      <div className="row wrap clash-controls">
        <select
          className="grow"
          aria-label={tr("开源规则集")}
          value={selected.rule.Value}
          onChange={(e) => {
            const next = presets.find((p) => p.rule.Value === e.target.value)!;
            select(next);
            setPolicy(next.rule.Policy);
          }}
        >
          {projects.map((project) => (
            <optgroup key={project} label={project}>
              {presets
                .filter((p) => p.project === project)
                .map(({ rule, label }) => (
                  <option key={rule.Value} value={rule.Value}>
                    {tr(label) === rule.Value
                      ? rule.Value
                      : tr(label) + " · " + rule.Value}
                  </option>
                ))}
            </optgroup>
          ))}
        </select>
        <PolicySelect
          name={tr("规则集策略")}
          value={policy}
          change={setPolicy}
        />
        <button
          className="btn"
          onClick={() => add([{ ...selected.rule, Policy: policy }])}
          disabled={added(selected.rule)}
        >
          {added(selected.rule) ? <Check /> : <Plus />}
          {tr(added(selected.rule) ? "已添加" : "添加规则集")}
        </button>
      </div>
      <small className="row wrap">
        <a
          className="row"
          href={"https://github.com/" + selected.project}
          target="_blank"
          rel="noreferrer"
        >
          {selected.project}
          <ExternalLink size={13} />
        </a>
        {selected.rule.Provider!.Behavior} · {tr("客户端每天更新")}
      </small>
    </>
  );
}

const initialRule: ClashRule = {
  Type: "DOMAIN-SUFFIX",
  Value: "",
  Policy: "PROXY",
};
function Manual({
  rule,
  update,
  submit,
  cancel,
  editing,
  position,
  setPosition,
  count,
}: {
  rule: ClashRule;
  update: (r: ClashRule) => void;
  submit: () => void;
  cancel: () => void;
  editing: boolean;
  position: string;
  setPosition: (v: string) => void;
  count: number;
}) {
  const p = rule.Provider;
  const patch = (part: Partial<ClashRule>) => update({ ...rule, ...part });
  return (
    <>
      <div className="row wrap clash-controls">
        <select
          aria-label={tr("匹配类型")}
          value={rule.Type}
          onChange={(e) =>
            patch({
              Type: e.target.value,
              Provider:
                e.target.value === "RULE-SET" ? defaultProvider : undefined,
            })
          }
        >
          {ruleTypes.map((type) => (
            <option key={type}>{type}</option>
          ))}
        </select>
        <input
          aria-label={tr("匹配内容")}
          className="grow"
          placeholder={
            p
              ? tr("规则集名称")
              : rule.Type.includes("CIDR")
                ? "192.0.2.0/24"
                : rule.Type.startsWith("DOMAIN")
                  ? "example.com"
                  : tr("匹配内容")
          }
          value={rule.Value}
          onChange={(e) => patch({ Value: e.target.value })}
        />
        <PolicySelect
          value={rule.Policy}
          change={(Policy) => patch({ Policy })}
          name={tr("规则策略")}
        />
      </div>
      {p && (
        <>
          <input
            aria-label={tr("规则集地址")}
            placeholder="https://example.com/rules.yaml"
            value={p.URL}
            onChange={(e) => patch({ Provider: { ...p, URL: e.target.value } })}
          />
          <div className="row wrap clash-controls">
            <label>
              {tr("规则集类型")}
              <select
                value={p.Behavior}
                onChange={(e) =>
                  patch({ Provider: { ...p, Behavior: e.target.value } })
                }
              >
                <option>classical</option>
                <option>domain</option>
                <option>ipcidr</option>
              </select>
            </label>
            <label>
              {tr("文件格式")}
              <select
                value={p.Format}
                onChange={(e) =>
                  patch({ Provider: { ...p, Format: e.target.value } })
                }
              >
                <option>yaml</option>
                <option>text</option>
                <option>mrs</option>
              </select>
            </label>
            <label className="grow">
              {tr("刷新周期（秒）")}
              <input
                type="number"
                min="1"
                max="31536000"
                value={p.Interval || ""}
                onChange={(e) =>
                  patch({
                    Provider: { ...p, Interval: Number(e.target.value) },
                  })
                }
              />
            </label>
          </div>
        </>
      )}
      <div className="row wrap">
        <select
          aria-label={tr("附加参数")}
          value={rule.Options || ""}
          onChange={(e) => patch({ Options: e.target.value || undefined })}
        >
          <option value="">{tr("无附加参数")}</option>
          <option>no-resolve</option>
          <option>src</option>
          <option>src,no-resolve</option>
          {rule.Options === "no-resolve,src" && <option>no-resolve,src</option>}
        </select>
        {count > 1 && (
          <label className="clash-position">
            {tr("规则位置")}
            <input
              type="number"
              value={position}
              placeholder={String(count)}
              min="1"
              max={count}
              onChange={(e) => setPosition(e.target.value)}
            />
          </label>
        )}
        <div className="spacer" />
        {(editing || rule.Value.trim() || p?.URL) && (
          <button className="btn" onClick={cancel}>
            {tr("取消")}
          </button>
        )}
        <button className="btn" disabled={!rule.Value.trim()} onClick={submit}>
          {editing ? <Check /> : <Plus />}
          {tr(editing ? "应用修改" : "添加规则")}
        </button>
      </div>
    </>
  );
}

function ImportRules({
  current,
  accept,
  onPending,
}: {
  onPending: (pending: boolean) => void;
  current: ClashConfig;
  accept: (config: ClashConfig) => void;
}) {
  const [text, setText] = useState("");
  const [preview, show] = useState<RuleImport>();
  const [error, fail] = useState("");
  const file = useRef<HTMLInputElement>(null);
  const [parsing, setParsing] = useState(false);
  const pending = parsing || !!text.trim() || !!preview;
  useEffect(() => onPending(pending), [onPending, pending]);
  async function parse(source: string | File) {
    fail("");
    show(undefined);
    setParsing(true);
    try {
      if (typeof source !== "string" && source.size > fileLimit)
        throw Error("导入文件不能超过 2 MB");
      show(
        await parseRules(
          typeof source === "string" ? source : await source.text(),
        ),
      );
    } catch (e) {
      fail((e as Error).message);
    } finally {
      setParsing(false);
    }
  }
  function apply(replace: boolean) {
    if (!preview) return;
    try {
      accept(mergeImport(current, preview, replace));
      setText("");
      show(undefined);
      fail("");
    } catch (e) {
      fail((e as Error).message);
    }
  }
  return (
    <>
      <small>
        {tr(
          "支持 Clash 配置、payload 或逐行规则。仅在浏览器解析，不导入节点和密钥。",
        )}
      </small>
      <textarea
        aria-label={tr("粘贴规则")}
        spellCheck={false}
        disabled={parsing}
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          show(undefined);
          fail("");
        }}
        placeholder={
          "rules:\n  - DOMAIN-SUFFIX,example.com,DIRECT\n  - IP-CIDR,192.0.2.0/24,PROXY,no-resolve\n  - MATCH,PROXY"
        }
      />
      <div className="row wrap">
        <input
          type="file"
          ref={file}
          hidden
          accept=".yaml,.yml,.json,.txt,.list,.conf"
          onChange={async (e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (!f) return;
            setText("");
            await parse(f);
          }}
        />
        <button
          className="btn"
          disabled={parsing}
          onClick={() => file.current?.click()}
        >
          <Upload />
          {tr("选择文件")}
        </button>
        <button
          className="btn"
          disabled={parsing || !text.trim()}
          onClick={() => parse(text)}
        >
          <FileSearch />
          {tr(parsing ? "解析中…" : "解析规则")}
        </button>
        {pending && (
          <button
            className="btn"
            disabled={parsing}
            onClick={() => {
              setText("");
              show(undefined);
              fail("");
            }}
          >
            {tr("取消")}
          </button>
        )}
        <small>YAML / JSON / TXT · 2 MB</small>
      </div>
      {preview && (
        <>
          <b>
            {tr("导入预览")} · {preview.rules.length} {tr("条规则")}
            {preview.final !== undefined ? " · MATCH → " + preview.final : ""}
          </b>
          {preview.rules.length > 0 && (
            <div className="clash-sample">
              {preview.rules.slice(0, 3).map((r, i) => (
                <div key={i}>
                  {[r.Type, r.Value, r.Policy, r.Options]
                    .filter(Boolean)
                    .join(",")}
                </div>
              ))}
              {preview.rules.length > 3 && "…"}
            </div>
          )}
          {Array.from(preview.mapping).map(([key, value]) => (
            <div className="row" key={key}>
              <span className="grow">{key || tr("未指定策略的规则")}</span>
              <PolicySelect
                value={value}
                name={key || tr("默认导入策略")}
                change={(policy) =>
                  show({
                    ...preview,
                    mapping: new Map(preview.mapping).set(key, policy),
                  })
                }
              />
            </div>
          ))}
          <div className="row wrap">
            <button className="btn" onClick={() => apply(false)}>
              {tr("追加到末尾")}
            </button>
            <button className="btn" onClick={() => apply(true)}>
              {tr("替换全部")}
            </button>
            <small>{tr("导入后请检查规则顺序和兜底策略，再保存。")}</small>
          </div>
        </>
      )}
      {error && (
        <div className="error" role="alert">
          {error}
        </div>
      )}
    </>
  );
}

const tabs = ["开源规则", "自定义规则", "导入规则"];
const pageSize = 12;
export function ClashEditor({
  value,
  onChange,
  save,
  disabled,
  onPending,
}: {
  value?: ClashConfig;
  onPending: (pending: boolean) => void;
  onChange: (config?: ClashConfig) => void;
  save: () => void;
  disabled: boolean;
}) {
  const config = value || emptyClash,
    rows = config.Rules ?? [];
  const [tab, selectTab] = useState(0);
  const [search, filter] = useState("");
  const [position, setPosition] = useState("");
  const matches = useMemo(() => {
    const q = search.trim().toLowerCase();
    return rows
      .map((_, index) => index)
      .filter((i) => {
        if (!q) return true;
        const r = rows[i];
        return [
          r.Type,
          r.Value,
          r.Provider?.URL,
          r.Policy,
          tr(labels[r.Policy]),
        ].some((v) => v?.toLowerCase().includes(q));
      });
  }, [search, rows]);
  const [page, setPage] = useState(0);
  const [error, fail] = useState("");
  const [editing, edit] = useState(-1);
  const [rule, update] = useState(initialRule);
  const [importing, setImporting] = useState(false);
  const pending =
    importing || editing >= 0 || !!rule.Value.trim() || !!rule.Provider?.URL;
  useEffect(() => onPending(pending), [pending, onPending]);
  const [reset, confirmReset] = useState(false);
  const form = useRef<HTMLDivElement>(null);
  const last = Math.max(0, Math.ceil(matches.length / pageSize) - 1);
  const offset = Math.min(page, last) * pageSize;
  function cancel() {
    edit(-1);
    update(initialRule);
    setPosition("");
    fail("");
  }
  function change(next: ClashConfig) {
    confirmReset(false);
    fail("");
    if (!next.Rules.length) filter("");
    onChange(next.Rules.length || next.Final !== "PROXY" ? next : undefined);
  }
  function insert(newRows: ClashRule[]) {
    try {
      newRows.forEach(checkRule);
      const Rules = rows.slice();
      if (editing >= 0) Rules.splice(editing, 1);
      const at = tab === 1 && position ? Number(position) - 1 : Rules.length;
      if (!Number.isInteger(at) || at < 0 || at > Rules.length)
        throw Error("请输入 1 到 " + (Rules.length + 1) + " 之间的规则位置");
      Rules.splice(at, 0, ...newRows);
      checkList(Rules);
      change({ ...config, Rules });
      filter("");
      setPage(Math.floor(at / pageSize));
      cancel();
    } catch (e) {
      fail((e as Error).message);
    }
  }
  function move(i: number, j: number) {
    const Rules = rows.slice();
    [Rules[i], Rules[j]] = [Rules[j], Rules[i]];
    change({ ...config, Rules });
    setPage(Math.floor(j / pageSize));
  }
  return (
    <details className="subtools clash">
      <summary>
        {tr("Clash 订阅规则")}{" "}
        <small>
          · {rows.length} {tr("条规则")} · {tr("兜底")}{" "}
          {tr(labels[config.Final])}
        </small>
      </summary>
      <div className="stack extra">
        <div className="clash-form stack" ref={form}>
          <div className="segments self">
            {tabs.map((name, i) => (
              <button
                key={name}
                aria-pressed={i === tab}
                className={i === tab ? "selected" : ""}
                disabled={pending && i !== tab}
                onClick={() => {
                  selectTab(i);
                  fail("");
                }}
              >
                {tr(name)}
              </button>
            ))}
          </div>
          {tab === 0 && <Catalog rules={rows} add={insert} />}
          {tab === 1 && (
            <Manual
              rule={rule}
              update={update}
              editing={editing >= 0}
              position={position}
              setPosition={setPosition}
              count={editing >= 0 ? rows.length : rows.length + 1}
              cancel={cancel}
              submit={() => insert([{ ...rule, Value: rule.Value.trim() }])}
            />
          )}
          {tab === 2 && (
            <ImportRules
              current={config}
              onPending={setImporting}
              accept={(next) => {
                change(next);
                filter("");
                setPage(0);
              }}
            />
          )}
          {error && (
            <div className="error" role="alert">
              {error}
            </div>
          )}
        </div>
        <div className="row wrap between">
          <b>
            {tr("匹配顺序")} · {rows.length}
          </b>
          <small>
            {tr("从上到下首次匹配生效。规则集地址对订阅用户可见。")}
          </small>
        </div>
        {(rows.length > pageSize || search) && (
          <div className="row">
            <input
              type="search"
              className="grow"
              aria-label={tr("搜索规则")}
              placeholder={tr("搜索规则")}
              value={search}
              onChange={(e) => {
                filter(e.target.value);
                setPage(0);
              }}
            />
            <small>
              {matches.length} / {rows.length}
            </small>
          </div>
        )}
        <div className="clash-list">
          {matches.slice(offset, offset + pageSize).map((i) => {
            const item = rows[i];
            return (
              <div key={i} className="clash-line">
                <span className="clash-order">{i + 1}</span>
                <div className="clash-target">
                  <b>{item.Value}</b>
                  <small>
                    {item.Type}
                    {item.Options ? " · " + item.Options : ""}
                  </small>
                  {item.Provider && (
                    <small title={item.Provider.URL}>{item.Provider.URL}</small>
                  )}
                </div>
                <PolicySelect
                  name={tr("规则策略") + " " + (i + 1)}
                  value={item.Policy}
                  change={(Policy) => {
                    const Rules = rows.slice();
                    Rules[i] = { ...item, Policy };
                    change({ ...config, Rules });
                    if (editing === i) update({ ...rule, Policy });
                  }}
                />
                <div className="row">
                  <button
                    className="icon"
                    disabled={i === 0 || editing >= 0 || !!search}
                    aria-label={tr("上移")}
                    onClick={() => move(i, i - 1)}
                  >
                    <ArrowUp />
                  </button>
                  <button
                    className="icon"
                    disabled={i === rows.length - 1 || editing >= 0 || !!search}
                    aria-label={tr("下移")}
                    onClick={() => move(i, i + 1)}
                  >
                    <ArrowDown />
                  </button>
                  <button
                    className="icon"
                    disabled={pending}
                    aria-label={tr("编辑规则")}
                    onClick={() => {
                      update(item);
                      edit(i);
                      setPosition(String(i + 1));
                      selectTab(1);
                      fail("");
                      form.current?.scrollIntoView({ block: "center" });
                    }}
                  >
                    <Pencil />
                  </button>
                  <button
                    className="icon"
                    disabled={editing >= 0}
                    aria-label={tr("删除规则")}
                    onClick={() =>
                      change({
                        ...config,
                        Rules: rows.filter((_, n) => n !== i),
                      })
                    }
                  >
                    <Trash2 />
                  </button>
                </div>
              </div>
            );
          })}
          {last > 0 && (
            <div className="row between clash-pager">
              <button
                className="btn"
                disabled={!offset}
                onClick={() => setPage(offset / pageSize - 1)}
              >
                {tr("上一页")}
              </button>
              <small>
                {offset / pageSize + 1} / {last + 1}
              </small>
              <button
                className="btn"
                disabled={offset / pageSize >= last}
                onClick={() => setPage(offset / pageSize + 1)}
              >
                {tr("下一页")}
              </button>
            </div>
          )}
          <div className="clash-line clash-final">
            <b>MATCH</b>
            <small>{tr("未匹配流量")}</small>
            <PolicySelect
              name={tr("兜底策略")}
              value={config.Final}
              change={(Final) => change({ ...config, Final })}
            />
          </div>
        </div>
        <div className="row wrap">
          <button
            className="btn primary"
            disabled={disabled || pending}
            onClick={save}
          >
            {tr("保存 Clash 规则")}
          </button>
          {value && (
            <button
              className="btn"
              disabled={pending}
              onClick={() => (reset ? change(emptyClash) : confirmReset(true))}
            >
              {tr(reset ? "确认清空" : "恢复默认")}
            </button>
          )}
          {reset && (
            <button onClick={() => confirmReset(false)}>{tr("取消")}</button>
          )}
          <small>
            {tr(
              pending
                ? "请先应用或取消正在编辑的规则。"
                : "保存后，所有用户刷新 Clash 订阅时生效。",
            )}
          </small>
        </div>
      </div>
    </details>
  );
}
