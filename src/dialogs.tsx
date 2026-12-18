import { tr } from "./i18n";
import { ResetFields } from "./ResetFields";
import {
  useState,
  useEffect,
  useLayoutEffect,
  useRef,
  useId,
  type FormEvent,
  type Dispatch,
  type SetStateAction,
  type ReactNode,
} from "react";
import { QRCodeSVG } from "qrcode.react";
import {
  ArrowRight,
  ChevronRight,
  Copy,
  Eye,
  EyeOff,
  Download,
  UserPlus,
  X,
  Search,
  UsersRound,
  RefreshCw,
} from "lucide-react";
import { pages } from "./model";
import { Toggle, Empty, SearchBox } from "./management";
import {
  names,
  ssCiphers,
  ssFull,
  ssDefault,
  ssChaCha,
  ssKeySize,
  matches,
  label,
  available,
  download,
  newUser,
  api,
  apiPath,
  PortError,
  type UI,
  type Dialog,
  type Inbound,
  type User,
  type Rule,
  type Config,
  type Outbound,
  type Entry,
} from "./model";
function update<T>(list: T[], item: T, index?: number) {
  return index === undefined
    ? [...list, item]
    : list.map((v, j) => (index === j ? item : v));
}
type PortSuggestion = { Port: number; Random: number; Occupied: boolean };
type InboundDefaults = {
  Domain: string;
  Cert: string;
  Key: string;
  TCP: PortSuggestion;
  UDP: PortSuggestion;
  Dual: PortSuggestion;
};

function CipherSelect({
  value,
  set,
}: {
  value: string;
  set: (method: string) => void;
}) {
  return (
    <label>
      {tr("加密方式")}
      <select value={value} onChange={(e) => set(e.target.value)}>
        {Object.entries(ssCiphers).map(([key, name]) => (
          <option key={key} value={key} title={key}>
            {name}
          </option>
        ))}
        {value && !Object.hasOwn(ssCiphers, value) && (
          <option value={value}>{value}</option>
        )}
      </select>
    </label>
  );
}

function randomSSKey(method: string) {
  const bytes = crypto.getRandomValues(new Uint8Array(ssKeySize(method)));
  return btoa(String.fromCharCode(...bytes));
}

function SSKeyField({
  label,
  method,
  value,
  set,
}: {
  label: string;
  method: string;
  value?: string;
  set: (v: string) => void;
}) {
  const id = useId();
  const [visible, reveal] = useState(false);
  // Only seed a missing draft. An empty string means the user cleared the field.
  useLayoutEffect(() => {
    if (value === undefined) set(randomSSKey(method));
  }, [method, value, set]);
  return (
    <div className="ssKey">
      <label htmlFor={id}>{label}</label>
      <div className="relative">
        <input
          id={id}
          type={visible ? "text" : "password"}
          autoComplete="new-password"
          spellCheck={false}
          value={value || ""}
          placeholder={tr("留空自动生成")}
          onChange={(e) => set(e.target.value.trim())}
        />
        <button
          type="button"
          className="icon"
          aria-label={tr(visible ? "隐藏密钥" : "显示密钥")}
          onClick={() => reveal(!visible)}
        >
          {visible ? <EyeOff size={16} /> : <Eye size={16} />}
        </button>
        <button
          type="button"
          className="icon renew"
          aria-label={tr("重新生成密钥")}
          title={tr("重新生成密钥")}
          onClick={() => set(randomSSKey(method))}
        >
          <RefreshCw size={15} />
        </button>
      </div>
    </div>
  );
}

function InForm({
  targets,
  i,
  change,
  first,
  setFirst,
  firstKeys,
  setFirstKeys,
  editing,
  portError,
  clearPortError,
}: {
  targets: string[];
  portError: string;
  clearPortError: () => void;
  i: Inbound;
  change: Dispatch<SetStateAction<Inbound>>;
  first: string;
  setFirst: (s: string) => void;
  firstKeys: Record<string, string>;
  setFirstKeys: (keys: Record<string, string>) => void;
  editing: boolean;
}) {
  const [defaults, suggest] = useState<InboundDefaults>();
  const [failed, noDefaults] = useState(false);
  // Keep manual overrides (including a deliberately cleared field) across
  // protocol changes and late responses. REALITY and TLS use distinct SNI.
  const custom = useRef<Record<string, string | undefined>>({
    Host: i.Host || undefined,
    Cert: i.Cert || undefined,
    Key: i.Key || undefined,
    [i.Security]: i.SNI || undefined,
  });
  const manualPort = useRef(i.Port !== 0);
  const ssMethod = useRef(i.Type === "shadowsocks" ? i.Method : ssDefault);
  const ssKeys = useRef<Record<string, string | undefined>>({
    [i.Method]: i.SSKey,
  });
  useEffect(() => {
    if (editing) return;
    let active = true;
    api<InboundDefaults>("inbound-defaults")
      .then((data) => {
        if (active) suggest(data);
      })
      .catch(() => {
        if (active) noDefaults(true);
      });
    return () => {
      active = false;
    };
  }, [editing]);
  const forward = i.Type === "direct";
  const udp =
    (forward && i.Network === "udp") || ["hysteria2", "tuic"].includes(i.Type);
  const suggestion =
    i.Type === "shadowsocks" || (forward && i.Network === "dual")
      ? defaults?.Dual
      : udp
        ? defaults?.UDP
        : defaults?.TCP;
  const prefers443 = i.Security === "tls" || i.Security === "reality";
  const port = prefers443 ? suggestion?.Port : suggestion?.Random;
  const portHint =
    !editing &&
    !manualPort.current &&
    (failed || (defaults && (!port || (prefers443 && port !== 443))))
      ? port
        ? `443 ${suggestion?.Occupied ? "已被占用" : "不可用"}，已随机生成端口 ${port}。`
        : "未能获取可用端口，请手动填写。"
      : "";
  useEffect(() => {
    if (editing) return;
    const values = custom.current;
    const tls = i.Security === "tls";
    const domain = tls ? (defaults?.Domain ?? "") : "";
    change((prev) => ({
      ...prev,
      Port: manualPort.current ? prev.Port : (port ?? 0),
      Host: values.Host ?? domain,
      SNI: values[i.Security] ?? domain,
      Cert: tls ? (values.Cert ?? defaults?.Cert ?? "") : "",
      Key: tls ? (values.Key ?? defaults?.Key ?? "") : "",
    }));
  }, [change, editing, defaults, i.Security, port]);

  const field = (
    k: keyof Inbound,
    name: string,
    placeholder = "",
    required = false,
  ) => (
    <label>
      {tr(name)}
      <input
        required={required}
        list={
          k === "SNI" && i.Security === "reality" ? "handshakes" : undefined
        }
        value={String(i[k])}
        onChange={(e) => {
          if (k === "Listen") clearPortError();
          custom.current[k === "SNI" ? i.Security : k] = e.target.value;
          change({ ...i, [k]: e.target.value });
        }}
        placeholder={placeholder}
      />
    </label>
  );
  const tlsRequired = ["hysteria2", "tuic", "anytls"].includes(i.Type);
  const stream = ["vless", "vmess", "trojan"].includes(i.Type);
  function protocol(t: string) {
    clearPortError();
    change({
      ...i,
      Type: t,
      ...(t === "shadowsocks"
        ? { Method: ssMethod.current, SSKey: ssKeys.current[ssMethod.current] }
        : {}),
      Network: i.Network || "tcp",
      Security:
        t === "vless"
          ? "reality"
          : ["anytls", "hysteria2", "tuic", "trojan"].includes(t)
            ? "tls"
            : "none",
      Transport: "tcp",
      Vision: t === "vless",
      Path: "",
    });
  }
  return (
    <div className="fields">
      {field("Name", "入站名称", "例如 VLESS-01", true)}
      <label>
        {tr("协议")}
        <select value={i.Type} onChange={(e) => protocol(e.target.value)}>
          {Object.entries(names).map(([k, v]) => (
            <option key={k} value={k}>
              {tr(v)}
            </option>
          ))}
        </select>
      </label>
      {field("Listen", "监听地址", "0.0.0.0", true)}
      <div className="portField">
        <label>
          {tr("监听端口")}
          <input
            name="Port"
            required
            type="number"
            min="1"
            max="65535"
            value={i.Port || ""}
            aria-invalid={!!portError}
            aria-describedby={portError || portHint ? "port-hint" : undefined}
            placeholder={
              editing || failed || defaults ? "请输入端口" : "正在检查可用端口…"
            }
            onChange={(e) => {
              clearPortError();
              manualPort.current = true;
              change({ ...i, Port: +e.target.value });
            }}
          />
        </label>
        {(portError || portHint) && (
          <small
            id="port-hint"
            className={portError ? "danger" : ""}
            role={portError ? "alert" : "status"}
          >
            {portError || portHint}
          </small>
        )}
      </div>
      {stream && (
        <label>
          {tr("传输方式")}
          <select
            value={i.Transport}
            onChange={(e) =>
              change({
                ...i,
                Transport: e.target.value,
                Vision: false,
                Path: e.target.value === "grpc" ? "singui" : "/",
              })
            }
          >
            {["tcp", "ws", "grpc", "httpupgrade", "http"].map((k, j) => (
              <option key={k} value={k}>
                {["TCP", "WebSocket", "gRPC", "HTTPUpgrade", "HTTP"][j]}
              </option>
            ))}
          </select>
        </label>
      )}
      {(stream || tlsRequired) && (
        <label>
          {tr("安全设置")}
          <select
            value={i.Security}
            onChange={(e) =>
              change({ ...i, Security: e.target.value, Vision: false })
            }
          >
            {i.Type === "vless" && <option value="reality">REALITY</option>}
            <option value="tls">TLS</option>
            {!tlsRequired && <option value="none">无</option>}
          </select>
        </label>
      )}
      {i.Type === "shadowsocks" && (
        <>
          <CipherSelect
            value={i.Method || ssDefault}
            set={(Method) => {
              ssMethod.current = Method;
              change({ ...i, Method, SSKey: ssKeys.current[Method] });
            }}
          />
          {ssKeySize(i.Method) > 0 && (
            <>
              {i.Method !== ssChaCha && (
                <SSKeyField
                  key={i.Method}
                  method={i.Method}
                  label={tr("服务端密钥")}
                  value={i.SSKey}
                  set={(SSKey) => {
                    ssKeys.current[i.Method] = SSKey;
                    change((prev) => ({ ...prev, SSKey }));
                  }}
                />
              )}
              <small className="full hint">
                {i.Method === ssChaCha
                  ? tr("ChaCha20 只能绑定一个用户，密钥在用户凭据中管理。")
                  : tr(
                      "每个用户单独生成密钥。更改服务端密钥后，所有用户都需更新订阅。",
                    )}{" "}
                {i.Method} · {ssKeySize(i.Method)}{" "}
                {tr("字节，标准 Base64 编码")}
              </small>
            </>
          )}
        </>
      )}
      {i.Transport !== "tcp" &&
        field(
          "Path",
          i.Transport === "grpc" ? "服务名" : "请求路径",
          "/",
          true,
        )}
      <datalist id="handshakes">
        {targets.map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
      {i.Security !== "none" &&
        field(
          "SNI",
          i.Security === "reality" ? "握手域名 / SNI" : "证书域名",
          "example.org",
          true,
        )}
      {i.Type === "vless" && i.Transport === "tcp" && i.Security !== "none" && (
        <label>
          {tr("流控")}
          <select
            value={i.Vision ? "vision" : "none"}
            onChange={(e) =>
              change({ ...i, Vision: e.target.value === "vision" })
            }
          >
            <option value="vision">xtls-rprx-vision</option>
            <option value="none">无</option>
          </select>
        </label>
      )}
      {i.Security === "tls" && (
        <div className="fields full">
          {field("Cert", "证书路径", "/etc/singui/tls/cert.pem", true)}
          {field("Key", "私钥路径", "/etc/singui/tls/key.pem", true)}
          {!editing && (defaults || failed) && (
            <small className="full hint">
              {defaults?.Cert
                ? "默认使用面板证书，可修改域名和文件路径。"
                : "未获取到面板证书，请填写证书域名和服务器上的文件路径。"}
            </small>
          )}
        </div>
      )}
      {i.Security === "reality" && (
        <details className="full">
          <summary>
            REALITY 密钥 · {i.Private ? "已配置" : "保存时自动生成"}
          </summary>
          <div className="fields">
            {field("Private", "私钥", "留空自动生成")}
            {field("ShortID", "Short ID", "留空自动生成")}
          </div>
        </details>
      )}
      {forward ? (
        <>
          <label>
            {tr("目标地址")}
            <input
              required
              placeholder="域名或 IP"
              value={i.Destination || ""}
              onChange={(e) =>
                change({ ...i, Destination: e.target.value.trim() })
              }
            />
          </label>
          <label>
            {tr("目标端口")}
            <input
              type="number"
              required
              min="1"
              max="65535"
              value={i.DestinationPort || ""}
              onChange={(e) =>
                change({ ...i, DestinationPort: +e.target.value })
              }
            />
          </label>
          <label>
            {tr("转发网络")}
            <select
              value={i.Network || "tcp"}
              onChange={(e) => {
                clearPortError();
                change({ ...i, Network: e.target.value });
              }}
            >
              <option value="tcp">TCP</option>
              <option value="udp">UDP</option>
              <option value="dual">TCP + UDP</option>
            </select>
          </label>
        </>
      ) : (
        field("Host", "订阅节点地址", "继承服务器域名或 IP")
      )}
      {!forward && !editing && (
        <label>
          {tr("首个用户名")}
          <input
            value={first}
            placeholder="可稍后添加"
            onChange={(e) => setFirst(e.target.value)}
          />
        </label>
      )}
      {!editing &&
        i.Type === "shadowsocks" &&
        ssKeySize(i.Method) > 0 &&
        first.trim() && (
          <SSKeyField
            key={i.Method}
            method={i.Method}
            label={tr("首个用户密钥")}
            value={firstKeys[i.Method]}
            set={(v) => setFirstKeys({ ...firstKeys, [i.Method]: v })}
          />
        )}
      <div className="row full between">
        <span>{tr("启用入站")}</span>
        <Toggle
          label="启用入站"
          on={i.Enabled}
          click={() => change({ ...i, Enabled: !i.Enabled })}
        />
      </div>
      <small className="full hint">
        {forward
          ? tr(
              "端口转发不验证用户，启用即监听。默认监听所有 IPv4 接口，请确认访问范围并避免转发环路。流量遵循路由规则。",
            )
          : "没有有效用户时不开放端口。修改运行配置会重载内核，已有连接将断开。"}
      </small>
    </div>
  );
}
type LinkResult = { Name: string; Type: string; Error: string };

function ExternalLinks({
  links,
  change,
  conversion,
  expanded,
}: {
  links: string[];
  change: (links: string[]) => void;
  conversion: boolean;
  expanded: boolean;
}) {
  const [results, setResults] = useState<LinkResult[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const rows = links
    .map((link, index) => ({ link: link.trim(), line: index + 1 }))
    .filter((row) => row.link);
  async function check() {
    setBusy(true);
    setError("");
    setResults([]);
    try {
      setResults(
        await api<LinkResult[]>("parse-links", {
          Links: rows.map((row) => row.link),
        }),
      );
    } catch (e) {
      setError(
        e instanceof Error && e.message === "离线预览为只读模式"
          ? tr(e.message)
          : tr("检查失败，请检查面板连接后重试。"),
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <details className="full" open={expanded || undefined}>
      <summary>
        {tr("附加外部节点")}
        {rows.length > 0 && " · " + rows.length}
      </summary>
      <div className="stack">
        <label>
          {tr("节点分享链接 · 每行一个")}
          <textarea
            value={links.join("\n")}
            rows={4}
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            readOnly={busy}
            placeholder={"vless://…\nss://…"}
            onChange={(e) => {
              setResults([]);
              setError("");
              change(e.target.value.split("\n"));
            }}
          />
        </label>
        {conversion ? (
          <>
            <small className="hint">
              {tr(
                "自动加入 sing-box 和 Clash 策略组。原始链接和 Base64 保留原文。外部流量不计入本机配额。",
              )}
            </small>
            <button
              type="button"
              className="btn self"
              disabled={busy || !rows.length}
              onClick={check}
            >
              {tr(busy ? "检查中…" : "检查链接")}
            </button>
            <div className="link-results" aria-live="polite">
              {error && <small className="error">{error}</small>}
              {results.map((r, i) => (
                <div key={i} className={r.Error ? "error" : ""}>
                  <span>{rows[i]?.line}</span>
                  {r.Error || (
                    <>
                      <strong>{r.Type}</strong> {r.Name}
                    </>
                  )}
                </div>
              ))}
            </div>
          </>
        ) : (
          <small className="hint">
            {tr(
              "当前节点仅在原始链接和 Base64 订阅中附加链接。升级至 v0.2.3alpha 或更高版本可支持全部格式。",
            )}
          </small>
        )}
      </div>
    </details>
  );
}

function UserForm({
  conversion,
  legacy,
  u,
  change,
  c,
}: {
  conversion: boolean;
  legacy: boolean;
  u: User;
  change: Dispatch<SetStateAction<User>>;
  c: Config;
}) {
  const ssListeners = c.Inbounds.filter(
    (i) =>
      i.Type === "shadowsocks" &&
      ssKeySize(i.Method) > 0 &&
      u.Inbounds.includes(i.ID),
  );
  return (
    <div className="fields">
      <label className="full">
        {tr("用户名")}
        <input
          required
          value={u.Name}
          onChange={(e) => change({ ...u, Name: e.target.value })}
          placeholder="输入唯一用户名"
        />
      </label>
      {c.Inbounds.some((i) => i.Type !== "direct") && (
        <div className="full stack">
          <small>{tr("关联入站 · 可多选")}</small>
          <div className="fields">
            {c.Inbounds.filter((i) => i.Type !== "direct").map((i) => (
              <label className="row pillcheck" key={i.ID}>
                <input
                  type="checkbox"
                  checked={u.Inbounds.includes(i.ID)}
                  disabled={
                    !u.Inbounds.includes(i.ID) && ssFull(i, c.Users, 1, u.ID)
                  }
                  onChange={(e) =>
                    change({
                      ...u,
                      Inbounds: e.target.checked
                        ? [...u.Inbounds, i.ID]
                        : u.Inbounds.filter((id) => id !== i.ID),
                    })
                  }
                />
                {i.Name}
                {i.Type === "shadowsocks" &&
                  i.Method === ssChaCha &&
                  " · " + tr("单用户")}
              </label>
            ))}
          </div>
        </div>
      )}
      <label>
        {tr("流量配额 (GB)")}
        <input
          type="number"
          min="0"
          step="any"
          disabled={legacy}
          placeholder={legacy ? "此内核不支持流量配额" : "0 表示不限"}
          value={u.Quota || ""}
          onChange={(e) => change({ ...u, Quota: +e.target.value })}
        />
      </label>
      <label>
        {tr("到期日 (UTC)")}
        <input
          type="date"
          value={u.Expiry}
          onChange={(e) => change({ ...u, Expiry: e.target.value })}
        />
      </label>
      <ExternalLinks
        links={u.Links ?? []}
        change={(Links) => change({ ...u, Links })}
        conversion={conversion}
        expanded={!c.Inbounds.some((i) => i.Type !== "direct")}
      />
      <details className="full">
        <summary>{tr("分组、重置周期与设备限制")}</summary>
        <div className="fields extra">
          <label>
            {tr("备注")}
            <input
              value={u.Note || ""}
              onChange={(e) => change({ ...u, Note: e.target.value })}
            />
          </label>
          <label>
            Telegram ID
            <input
              value={u.TelegramID || ""}
              onChange={(e) => change({ ...u, TelegramID: e.target.value })}
            />
          </label>
          <div className="full stack">
            <ResetFields
              user
              value={u.Reset}
              disabled={legacy}
              change={(Reset) => change({ ...u, Reset })}
            />
          </div>
          <label>
            同时在线 IP 上限
            <input
              disabled={legacy}
              type="number"
              min="0"
              max="1000"
              value={u.MaxIPs || ""}
              placeholder={tr("不限")}
              onChange={(e) => change({ ...u, MaxIPs: +e.target.value })}
            />
          </label>
          <label>
            订阅设备上限
            <input
              type="number"
              min="0"
              max="1000"
              value={u.MaxDevices || ""}
              placeholder={tr("不限")}
              onChange={(e) => change({ ...u, MaxDevices: +e.target.value })}
            />
          </label>
          <small>
            设备限制要求客户端发送
            X-HWID，仅限制订阅下载。外置内核在上报连接后断开超限 IP。
          </small>
          {c.Groups?.map((g) => (
            <label key={g} className="row pillcheck">
              <input
                type="checkbox"
                checked={u.Groups?.includes(g) || false}
                onChange={(e) =>
                  change({
                    ...u,
                    Groups: e.target.checked
                      ? [...(u.Groups || []), g]
                      : u.Groups?.filter((a) => a !== g),
                  })
                }
              />
              {g}
            </label>
          ))}
        </div>
      </details>
      <details className="full">
        <summary>连接凭据 · {u.UUID ? "已生成" : "保存时自动生成"}</summary>
        <div className="stack">
          <label>
            UUID
            <input
              value={u.UUID}
              onChange={(e) => change({ ...u, UUID: e.target.value })}
              placeholder="自动生成"
            />
          </label>
          <label>
            {tr(ssListeners.length ? "其他协议密码" : "密码")}
            <input
              minLength={8}
              value={u.Password}
              onChange={(e) => change({ ...u, Password: e.target.value })}
              placeholder="自动生成"
            />
          </label>
          {ssListeners.map((i) => {
            const k = i.ID + "/" + i.Method;
            return (
              <SSKeyField
                key={k}
                method={i.Method}
                label={
                  i.Name +
                  " · SS2022 " +
                  tr("用户密钥") +
                  " (" +
                  ssKeySize(i.Method) +
                  " B)"
                }
                value={u.SSKeys?.[k]}
                set={(v) =>
                  change((prev) => ({
                    ...prev,
                    SSKeys: { ...prev.SSKeys, [k]: v },
                  }))
                }
              />
            );
          })}
          <button
            type="button"
            className="link self"
            onClick={() =>
              change({
                ...u,
                UUID: "",
                Password: "",
                Token: "",
                SSKeys: undefined,
              })
            }
          >
            <RefreshCw size={14} />
            重新生成凭据与订阅地址
          </button>
        </div>
      </details>
      <div className="row between full">
        {tr("启用用户")}
        <Toggle
          label="启用用户"
          on={u.Enabled}
          click={() => change({ ...u, Enabled: !u.Enabled })}
        />
      </div>
      <small className="hint full">
        流量为所有关联入站的上传和下载之和。留空表示不限流量或长期有效。
      </small>
    </div>
  );
}
function Share({ u, ui }: { u: User; ui: UI }) {
  const { s } = ui,
    c = s.Config;
  const total = u.Links?.length ?? 0;
  const skipped = s.SkippedLinks ? Number(s.SkippedLinks[u.ID]) || 0 : total;
  const local = c.Inbounds.some((i) => i.Enabled && u.Inbounds.includes(i.ID));
  const structured = local || total > skipped;
  const [format, set] = useState(structured ? "" : "raw"),
    [links, put] = useState<string[]>([]),
    [index, choose] = useState(0);
  const path = "./sub/" + u.Token;
  useEffect(() => {
    const controller = new AbortController();
    fetch(
      s.Demo
        ? path + "?format=raw"
        : apiPath("share?id=" + encodeURIComponent(u.ID) + "&format=raw"),
      { signal: controller.signal },
    )
      .then(async (r) => {
        if (controller.signal.aborted) return;
        if (r.status === 401) window.dispatchEvent(new Event("unauthorized"));
        if (r.ok) {
          const list = (await r.text()).split("\n").filter(Boolean);
          if (!controller.signal.aborted) put(list);
        } else if (r.status !== 404) throw Error();
      })
      .catch(() => {
        if (!controller.signal.aborted) ui.toast("获取分享链接失败");
      });
    return () => controller.abort();
  }, [u.Token, u.ID, s.Demo]);
  const base = c.BaseURL || s.Remote?.URL;
  let url: string;
  try {
    url = new URL(
      path,
      base ? base.replace(/\/+$/, "") + "/" : document.baseURI,
    ).href;
  } catch {
    return <Empty>请检查订阅服务地址。</Empty>;
  }
  const value =
    format === "node"
      ? links[index]
      : url + (format ? "?format=" + format : "");
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      ui.toast("已复制到剪贴板");
    } catch {
      ui.toast("请选中链接后手动复制");
    }
  };
  if ((!local && !total) || !["在线", "离线"].includes(available(u, s)))
    return <Empty>订阅不可用，请检查用户状态与入站开关</Empty>;
  return (
    <div className="stack">
      <div className="segments">
        {["", "singbox", "clash", "raw", "base64", "node"].map((key, j) => (
          <button
            type="button"
            key={key}
            disabled={!structured && ["", "singbox", "clash"].includes(key)}
            className={key === format ? "selected" : ""}
            onClick={() => set(key)}
          >
            {["自动", "sing-box", "Clash", "原始链接", "Base64", "单节点"][j]}
          </button>
        ))}
      </div>
      {skipped > 0 && (
        <small className="warning">
          {s.SkippedLinks ? (
            <>
              {tr("仅在原始链接和 Base64 中提供的外部节点数")} · {skipped}
              <br />
              {tr("可在用户管理中检查链接。")}
            </>
          ) : (
            tr(
              "当前节点仅在原始链接和 Base64 订阅中附加链接。升级至 v0.2.3alpha 或更高版本可支持全部格式。",
            )
          )}
        </small>
      )}
      {!!u.MaxDevices && <small>此订阅要求 X-HWID，请使用兼容的客户端。</small>}
      {format === "node" && !links.length && (
        <small>暂无可直接分享的节点</small>
      )}
      {format === "node" && !!links.length && (
        <select value={index} onChange={(e) => choose(+e.target.value)}>
          {links.map((link, j) => (
            <option key={j} value={j}>
              {j + 1} · {link.split(":")[0]}
            </option>
          ))}
        </select>
      )}
      {value && (
        <>
          {new TextEncoder().encode(value).length <= 2200 ? (
            <div className="qr">
              <QRCodeSVG value={value} size={192} level="M" />
            </div>
          ) : (
            <small>链接较长，请复制链接。</small>
          )}
          <div className="row">
            <input
              readOnly
              className="grow"
              aria-label={tr("订阅链接")}
              value={value}
              onFocus={(e) => e.target.select()}
            />
            <button type="button" className="btn primary" onClick={copy}>
              <Copy />
              {tr("复制")}
            </button>
          </div>
          {["", "singbox", "clash"].includes(format) &&
            !s.Demo &&
            structured && (
              <button
                className="btn"
                type="button"
                onClick={async () => {
                  const target = format || "singbox";
                  try {
                    const profile = await api(
                      "share?id=" +
                        encodeURIComponent(u.ID) +
                        "&format=" +
                        target,
                    );
                    download(
                      target === "clash" ? "clash.yaml" : "sing-box.json",
                      profile,
                    );
                  } catch {
                    ui.toast(tr("订阅不可用，请检查节点和用户状态"));
                  }
                }}
              >
                <Download />
                {format === "clash"
                  ? tr("下载 Clash 配置")
                  : tr("下载 sing-box 配置")}
              </button>
            )}
        </>
      )}
      <small className="hint">
        {s.Demo
          ? "演示链接仅供预览。"
          : c.Host === "127.0.0.1"
            ? "请在面板设置中将节点地址改为客户端可访问的地址。"
            : "请妥善保管链接。"}{" "}
        第三方客户端对不同协议的导入支持可能不同。
      </small>
    </div>
  );
}
function Find({ ui }: { ui: UI }) {
  const [q, set] = useState("");
  const { go, open, s } = ui,
    c = s.Config;
  const results = [
    ...pages.map((p) => ({ name: p, type: "页面", fn: () => go(p) })),
    ...c.Inbounds.map((i) => ({
      name: i.Name,
      type: "入站 · " + i.Port,
      fn: () => open({ kind: "in", item: i }),
    })),
    ...c.Users.map((u) => ({
      name: u.Name,
      type: "用户",
      fn: () => open({ kind: "user", item: u }),
    })),
  ]
    .filter((v) => matches(q, v.name, v.type))
    .slice(0, 16);
  return (
    <div
      className="stack"
      onKeyDown={(e) => {
        if (
          e.key === "Enter" &&
          e.target instanceof HTMLInputElement &&
          !e.nativeEvent.isComposing
        ) {
          e.preventDefault();
          results[0]?.fn();
        }
      }}
    >
      <SearchBox value={q} set={set} placeholder="搜索页面、入站或用户" />
      <div className="picks">
        {results.map((r, j) => (
          <button className="pick" type="button" key={j} onClick={r.fn}>
            <Search />
            {r.name}
            <small>{r.type}</small>
            <ChevronRight />
          </button>
        ))}
        {!results.length && <Empty>无匹配结果</Empty>}
      </div>
    </div>
  );
}
function Alerts({ ui }: { ui: UI }) {
  const [list, set] = useState<Entry[]>([]);
  useEffect(() => {
    sessionStorage.read = "1";
    api<Entry[]>("logs")
      .then((v) =>
        set(
          v
            .filter((l) => l.Level === "error" || l.Level === "warn")
            .reverse()
            .slice(0, 6),
        ),
      )
      .catch(() => {});
  }, []);
  return (
    <div className="stack">
      <p>
        {ui.s.Started
          ? "sing-box 内核运行正常"
          : "内核已停止，请前往核心管理查看。"}
      </p>
      {ui.s.Demo && (
        <div className="warning">
          演示模式下仅模拟运行和统计，配置在面板重启后清空。
        </div>
      )}
      {list.map((v, i) => (
        <p key={i}>{v.Message}</p>
      ))}
      <button type="button" className="link" onClick={() => ui.go("系统日志")}>
        查看系统日志
        <ArrowRight size={15} />
      </button>
    </div>
  );
}
export function Dialogs({ ui, d }: { ui: UI; d: Dialog }) {
  const { s, open, apply, action, busy } = ui;
  const [c] = useState(s.Config);
  const { kind: k, index } = d;
  const [i, changeIn] = useState<Inbound>(d.item),
    [u, changeUser] = useState<User>(d.item),
    [r, changeRule] = useState<Rule>(d.item),
    [first, setFirst] = useState(""),
    [firstKeys, setFirstKeys] = useState<Record<string, string>>({}),
    [raw, put] = useState(() => JSON.stringify(d.item, null, 2)),
    [error, fail] = useState("");
  const [portError, setPortError] = useState("");
  const modal = useRef<HTMLFormElement>(null);
  useEffect(() => {
    const before = document.activeElement as HTMLElement;
    document.body.style.overflow = "hidden";
    const el = modal.current!;
    ((el.querySelector("input,textarea,select") as HTMLElement) || el).focus();
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") open(null);
      if (e.key === "Tab") {
        const a = Array.from(
          el.querySelectorAll<HTMLElement>(
            "button:not(:disabled),input,textarea,select,summary",
          ),
        ).filter((x) => x.offsetParent !== null);
        if (e.shiftKey && document.activeElement === a[0]) {
          e.preventDefault();
          a.at(-1)?.focus();
        } else if (!e.shiftKey && document.activeElement === a.at(-1)) {
          e.preventDefault();
          a[0]?.focus();
        }
      }
    };
    document.addEventListener("keydown", key);
    return () => {
      document.body.style.overflow = "";
      document.removeEventListener("keydown", key);
      before?.focus();
    };
  }, []);
  const ii = k === "in" ? c.Inbounds.findIndex((v) => v.ID === i.ID) : -1;
  const uj = k === "user" ? c.Users.findIndex((v) => v.ID === u.ID) : -1;
  let title = d.title,
    body: ReactNode,
    save = "保存";
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy || !save) return;
    fail("");
    try {
      switch (k) {
        case "confirm":
          await d.run!();
          break;
        case "in":
          await apply({
            ...c,
            Inbounds: update(c.Inbounds, i, ii === -1 ? undefined : ii),
            Users:
              i.Type !== "direct" && first.trim()
                ? [
                    ...c.Users,
                    {
                      ...newUser(i.ID),
                      Name: first.trim(),
                      SSKeys:
                        i.Type === "shadowsocks" && ssKeySize(i.Method)
                          ? { [i.ID + "/" + i.Method]: firstKeys[i.Method] }
                          : undefined,
                    },
                  ]
                : c.Users,
          });
          break;
        case "user":
          await apply({
            ...c,
            Users: update(
              c.Users,
              { ...u, Links: u.Links?.map((v) => v.trim()).filter(Boolean) },
              uj === -1 ? undefined : uj,
            ),
          });
          break;
        case "rule":
          await apply({ ...c, Rules: update(c.Rules, r, index) });
          break;
        case "dnsRaw":
          await apply({ ...c, DNS: JSON.parse(raw) });
          break;
        case "out":
        case "dns": {
          const o: Outbound = JSON.parse(raw);
          const legacyDNS =
            k === "dns" && typeof o.address === "string" && o.address.trim();
          if (!o.tag?.trim() || (!o.type?.trim() && !legacyDNS))
            throw Error("请填写 tag 和服务器类型或旧版 DNS 地址");
          await apply(
            k === "out"
              ? { ...c, Outbounds: update(c.Outbounds, o, index) }
              : {
                  ...c,
                  DNS: { ...c.DNS, servers: update(c.DNS.servers, o, index) },
                },
          );
          break;
        }
        case "username": {
          const data = new FormData(e.currentTarget);
          const name = String(data.get("New"));
          if (name === s.Admin) throw Error("新用户名与当前用户名相同");
          await action(
            "username",
            {
              Username: s.Admin,
              Password: data.get("Password"),
              New: name,
              Code: data.get("Code") || "",
            },
            "用户名已修改，请使用新用户名重新登录。",
          );
          break;
        }
        case "password": {
          const data = Object.fromEntries(new FormData(e.currentTarget));
          if (data.New !== data.Repeat) throw Error("两次新密码不一致");
          const size = new TextEncoder().encode(String(data.New)).length;
          if (size < 12 || size > 72) throw Error("新密码需为 12 至 72 字节");
          await action(
            "password",
            {
              Username: s.Admin,
              Password: data.Password,
              New: data.New,
              Code: data.Code || "",
            },
            "密码已更新",
          );
        }
      }
    } catch (err) {
      if (k === "in" && err instanceof PortError) {
        setPortError(err.message);
        modal.current
          ?.querySelector<HTMLInputElement>('[name="Port"]')
          ?.focus();
      } else fail((err as Error).message);
    }
  }
  switch (k) {
    case "in":
      title = ii === -1 ? "新建入站" : "编辑入站";
      body = (
        <InForm
          targets={[
            ...new Set([
              ...(c.Targets || []),
              ...c.Inbounds.filter((a) => a.Security === "reality").map(
                (a) => a.SNI,
              ),
            ]),
          ]}
          i={i}
          change={changeIn}
          portError={portError}
          clearPortError={() => setPortError("")}
          editing={ii !== -1}
          first={first}
          setFirst={setFirst}
          firstKeys={firstKeys}
          setFirstKeys={setFirstKeys}
        />
      );
      break;
    case "user":
      title = uj === -1 ? "添加用户" : "编辑用户";
      body = (
        <UserForm
          legacy={s.LegacyCore}
          u={u}
          change={changeUser}
          c={c}
          conversion={!!s.SkippedLinks}
        />
      );
      break;
    case "share":
      title = "订阅与分享 · " + u.Name;
      save = "";
      body =
        c.Version === s.Config.Version ? (
          <Share u={u} ui={ui} />
        ) : (
          <Empty>配置已更改，请重新打开分享窗口。</Empty>
        );
      break;
    case "members":
      title = i.Name + " · 关联用户";
      save = "";
      body = (
        <div className="stack">
          <button
            className="btn primary self"
            type="button"
            disabled={ssFull(i, c.Users)}
            onClick={() => open({ kind: "user", item: newUser(i.ID) })}
          >
            <UserPlus />
            {tr("添加用户")}
          </button>
          <div className="picks">
            {c.Users.filter((v) => v.Inbounds.includes(i.ID)).map((v) => (
              <button
                type="button"
                key={v.ID}
                className="pick"
                onClick={() => open({ kind: "user", item: v })}
              >
                <UsersRound />
                {v.Name}
                <small>{available(v, s)}</small>
                <ChevronRight />
              </button>
            ))}
          </div>
        </div>
      );
      break;
    case "rule":
      title = index === undefined ? "新建规则" : "编辑规则";
      body = (
        <div className="stack">
          <label>
            {tr("匹配方式")}
            <select
              value={r.Field}
              onChange={(e) =>
                changeRule({
                  ...r,
                  Field: e.target.value,
                  Value: e.target.value === "ip_is_private" ? "true" : "",
                })
              }
            >
              {Object.entries(label).map(([k, v]) => (
                <option value={k} key={k}>
                  {v}
                </option>
              ))}
            </select>
          </label>
          {r.Field === "inbound" ? (
            <label>
              {tr("入站")}
              <select
                required
                value={r.Value}
                onChange={(e) => changeRule({ ...r, Value: e.target.value })}
              >
                <option value="">{tr("选择入站")}</option>
                {c.Inbounds.map((v) => (
                  <option key={v.ID} value={v.ID}>
                    {v.Name}
                  </option>
                ))}
              </select>
            </label>
          ) : (
            r.Field !== "ip_is_private" && (
              <label>
                {tr("匹配内容")}
                <input
                  required
                  value={r.Value}
                  placeholder={
                    r.Field === "network"
                      ? "tcp 或 udp"
                      : "多个值使用英文逗号分隔"
                  }
                  onChange={(e) => changeRule({ ...r, Value: e.target.value })}
                />
              </label>
            )
          )}
          <label>
            {tr("目标出站")}
            <select
              value={r.Target}
              onChange={(e) => changeRule({ ...r, Target: e.target.value })}
            >
              <option value="direct">direct · 直连</option>
              <option value="reject">reject · 阻断</option>
              {c.Outbounds.map((o) => (
                <option key={o.tag}>{o.tag}</option>
              ))}
            </select>
          </label>
        </div>
      );
      break;
    case "out":
    case "dns":
    case "dnsRaw":
      title =
        k === "dnsRaw"
          ? "完整 DNS 配置"
          : (index === undefined ? "新建" : "编辑") +
            (k === "out" ? "出站" : " DNS 服务器");
      body = (
        <EndpointForm
          raw={raw}
          put={put}
          kind={k}
          c={c}
          editing={index !== undefined}
        />
      );
      break;
    case "search":
      title = "快速搜索";
      save = "";
      body = <Find ui={ui} />;
      break;
    case "notifications":
      title = "通知";
      save = "";
      body = <Alerts ui={ui} />;
      break;
    case "confirm":
      save = "确认";
      body = (
        <p>
          {s.Remote && <strong>{s.Remote.Name} · </strong>}
          {d.message}
        </p>
      );
      break;
    case "username":
      title = "修改管理员用户名";
      save = "确认修改";
      body = (
        <div className="stack">
          <p>
            当前用户名 · <b>{s.Admin}</b>
          </p>
          <label>
            {tr("新用户名")}
            <input
              name="New"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              required
              aria-describedby="name-help"
            />
          </label>
          <small className="nameHelp" id="name-help">
            3–32 个字符，区分大小写。可用汉字、字母、数字和 . _
            -，首位不能是符号。
          </small>
          <label>
            {tr("当前密码")}
            <input
              name="Password"
              type="password"
              autoComplete="current-password"
              required
            />
          </label>
          {s.TwoFactor && (
            <label>
              动态验证码
              <input name="Code" autoComplete="one-time-code" required />
            </label>
          )}
          <p className="hint">修改后所有设备将退出登录，密码保持不变。</p>
        </div>
      );
      break;
    case "password":
      title = "修改密码";
      body = (
        <div className="stack">
          {s.TwoFactor && (
            <label>
              动态验证码
              <input name="Code" autoComplete="one-time-code" required />
            </label>
          )}
          {["Password", "New", "Repeat"].map((k, j) => (
            <label key={k}>
              {["当前密码", "新密码", "确认新密码"][j]}
              <input
                type="password"
                name={k}
                key={k}
                required
                minLength={1}
                title={j ? "12 至 72 字节" : undefined}
                autoComplete={j ? "new-password" : "current-password"}
              />
            </label>
          ))}
        </div>
      );
  }
  return (
    <div
      className="layer"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !busy) open(null);
      }}
    >
      <form
        className="modal"
        role="dialog"
        aria-modal="true"
        aria-label={title}
        tabIndex={-1}
        ref={modal}
        onSubmit={submit}
      >
        <div className="row between modalhead">
          <h2>{tr(title || "")}</h2>
          <button
            type="button"
            className="icon"
            aria-label={tr("关闭")}
            onClick={() => open(null)}
          >
            <X size={19} />
          </button>
        </div>
        <div className="modalbody">
          {body}
          {error && (
            <p role="alert" className="warning">
              {error}
            </p>
          )}
        </div>
        {save && (
          <div className="modalfoot">
            {s.Demo && <small>演示模式 · 仅临时保存</small>}
            <button type="button" className="btn" onClick={() => open(null)}>
              {tr("取消")}
            </button>
            <button className="btn primary" disabled={busy}>
              {busy ? "处理中…" : tr(save)}
            </button>
          </div>
        )}
      </form>
    </div>
  );
}
function EndpointForm({
  raw,
  put,
  kind,
  editing,
  c,
}: {
  raw: string;
  put: (v: string) => void;
  kind: string;
  editing: boolean;
  c: Config;
}) {
  const [code, show] = useState(kind === "dnsRaw");
  const dns = kind === "dns";
  const get = (): Outbound | null => {
    try {
      const o = JSON.parse(raw);
      return typeof o?.type === "string" ? o : null;
    } catch {
      return null;
    }
  };
  const o = get();
  const types = dns
    ? ["udp", "tcp", "tls", "https", "local"]
    : [
        "socks",
        "http",
        "shadowsocks",
        "vless",
        "vmess",
        "trojan",
        "anytls",
        "hysteria2",
        "tuic",
        "selector",
        "urltest",
      ];
  const data = (patch: Partial<Outbound>) =>
    put(JSON.stringify({ ...o, ...patch }, null, 2));
  function select(t: string) {
    const a: Outbound = { tag: o?.tag || "", type: t };
    if (t === "urltest" || t === "selector") a.outbounds = ["direct"];
    else if (t !== "local") {
      a.server = o?.server || "";
      a.server_port =
        (
          {
            udp: 53,
            tcp: 53,
            tls: 853,
            http: 8080,
            socks: 1080,
            shadowsocks: 8388,
          } as Record<string, number>
        )[t] || 443;
      if (["trojan", "tuic", "anytls", "hysteria2"].includes(t))
        a.tls = { enabled: true };
      if (t === "shadowsocks") a.method = ssDefault;
    }
    put(JSON.stringify(a, null, 2));
  }
  const field = (
    k: string,
    name: string,
    required = false,
    type = "text",
    placeholder = "",
  ) => (
    <label>
      {tr(name)}
      <input
        type={type}
        required={required}
        min={type === "number" ? 1 : undefined}
        max={type === "number" ? 65535 : undefined}
        value={String(o?.[k] ?? "")}
        placeholder={placeholder}
        onChange={(e) =>
          data({
            [k]:
              type === "number"
                ? e.target.value === ""
                  ? undefined
                  : e.target.valueAsNumber
                : e.target.value,
          })
        }
      />
    </label>
  );
  const method = String(o?.method || ssDefault);
  const t = o?.type || "",
    group = ["selector", "urltest"].includes(t),
    tls = o?.tls as { enabled?: boolean; server_name?: string } | undefined;
  return (
    <div className="stack">
      {kind !== "dnsRaw" && (
        <div className="segments self">
          <button
            className={!code ? "selected" : ""}
            disabled={!o}
            type="button"
            onClick={() => show(false)}
          >
            表单
          </button>
          <button
            className={code ? "selected" : ""}
            type="button"
            onClick={() => show(true)}
          >
            JSON
          </button>
        </div>
      )}
      {code || !o ? (
        <label>
          sing-box JSON
          <textarea
            spellCheck={false}
            required
            value={raw}
            onChange={(e) => put(e.target.value)}
          />
        </label>
      ) : (
        <div className="fields">
          {field("tag", "标识名称 · Tag", true, "text", "输入唯一标识")}
          <label>
            {tr("类型")}
            <select
              value={t}
              disabled={editing}
              onChange={(e) => select(e.target.value)}
            >
              {Array.from(new Set([...types, t])).map((x) => (
                <option key={x} value={x}>
                  {names[x] || x.toUpperCase()}
                </option>
              ))}
            </select>
          </label>
          {!group && t !== "local" && (
            <>
              {field("server", "服务器地址", true)}
              {field(
                "server_port",
                "端口",
                !dns,
                "number",
                dns ? "留空使用默认端口" : "",
              )}
            </>
          )}
          {["vless", "vmess", "tuic"].includes(t) &&
            field("uuid", "UUID", true)}
          {["http", "socks"].includes(t) && field("username", "用户名")}
          {t === "shadowsocks" && (
            <CipherSelect value={method} set={(method) => data({ method })} />
          )}
          {!dns &&
            !group &&
            !["vless", "vmess"].includes(t) &&
            field(
              "password",
              "密码",
              !["http", "socks"].includes(t),
              "password",
            )}
          {t === "shadowsocks" && !!ssKeySize(method) && (
            <small className="full hint">
              {method} · {ssKeySize(method)} {tr("字节，标准 Base64 编码")}。
              {tr(
                o.method === ssChaCha
                  ? "请填写单用户密钥。"
                  : "多用户服务请填写「服务端密钥:用户密钥」，单用户服务只填一段密钥。",
              )}
            </small>
          )}
          {!dns && !group && (
            <label>
              {tr("前置出站")}
              <select
                value={String(o.detour || "")}
                onChange={(e) => data({ detour: e.target.value || undefined })}
              >
                <option value="">{tr("默认拨号")}</option>
                {c.Outbounds.filter((a) => a.tag !== o.tag).map((a) => (
                  <option key={a.tag}>{a.tag}</option>
                ))}
              </select>
            </label>
          )}
          {t === "urltest" && (
            <>
              {field("url", "测速地址")}
              {field("interval", "测试间隔", false, "text", "3m")}
            </>
          )}
          {t === "selector" && Array.isArray(o.outbounds) && (
            <label>
              默认成员
              <select
                value={String(o.default || "")}
                onChange={(e) => data({ default: e.target.value || undefined })}
              >
                <option value="">首个成员</option>
                {o.outbounds.map((v) => (
                  <option key={v}>{v}</option>
                ))}
              </select>
            </label>
          )}
          {group && (
            <div className="stack full">
              <small>{tr("成员出站")}</small>
              <div className="fields">
                {["direct", ...c.Outbounds.map((a) => a.tag)]
                  .filter((tag) => tag !== o.tag)
                  .map((x) => {
                    const selected = Array.isArray(o.outbounds)
                      ? o.outbounds
                      : [];
                    return (
                      <label key={x} className="row pillcheck">
                        <input
                          type="checkbox"
                          checked={selected.includes(x)}
                          onChange={(e) =>
                            data({
                              default:
                                !e.target.checked && o.default === x
                                  ? undefined
                                  : o.default,
                              outbounds: e.target.checked
                                ? [...selected, x]
                                : selected.filter((a) => a !== x),
                            })
                          }
                        />
                        {x}
                      </label>
                    );
                  })}
              </div>
            </div>
          )}
          {["vless", "vmess", "http", "trojan"].includes(t) && (
            <div className="row between full">
              TLS
              <Toggle
                label="TLS"
                on={!!tls?.enabled}
                click={() => data({ tls: { ...tls, enabled: !tls?.enabled } })}
              />
            </div>
          )}
          {(tls?.enabled || (dns && ["https", "tls"].includes(t))) && (
            <label className="full">
              服务名称 · SNI
              <input
                value={tls?.server_name || ""}
                onChange={(e) =>
                  data({
                    tls: { ...tls, enabled: true, server_name: e.target.value },
                  })
                }
              />
            </label>
          )}
        </div>
      )}
      <small className="hint">
        {kind === "dnsRaw"
          ? "请使用当前内核支持的 DNS 格式，final 指定默认解析器。"
          : "切换到 JSON 可以编辑高级选项，已填写的字段会保留。"}
      </small>
    </div>
  );
}
