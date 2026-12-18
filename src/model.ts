export type Inbound = {
  Destination?: string;
  DestinationPort?: number;
  Network?: string;
  ID: string;
  Name: string;
  Type: string;
  Listen: string;
  Host: string;
  Port: number;
  Transport: string;
  Path: string;
  Security: string;
  SNI: string;
  Cert: string;
  Key: string;
  Private: string;
  ShortID: string;
  Method: string;
  SSKey?: string;
  Enabled: boolean;
  Vision: boolean;
};
export type User = {
  SSKeys?: Record<string, string>;
  Groups?: string[];
  Links?: string[];
  Note?: string;
  TelegramID?: string;
  MaxIPs?: number;
  MaxDevices?: number;
  Reset?: Schedule;
  ID: string;
  Name: string;
  UUID: string;
  Password: string;
  Token: string;
  Expiry: string;
  Inbounds: string[];
  Enabled: boolean;
  Quota: number;
};
export type Rule = {
  Field: string;
  Value: string;
  Target: string;
  Enabled: boolean;
};
export type Outbound = {
  type: string;
  tag: string;
  server?: string;
  server_port?: number;
  [key: string]: unknown;
};
export type DNS = {
  servers: Outbound[];
  final: string;
  [key: string]: unknown;
};
export type Host = {
  Name: string;
  Address: string;
  SNI: string;
  Port: number;
  Enabled: boolean;
  Group: string;
  Inbound: string;
};
export type Schedule = {
  Cycle: string;
  At: string;
  Zone: string;
  Weekday: number;
  Day: number;
  Month: number;
};
export type Config = {
  Sources?: { Name: string; URL: string; Tags: string[] }[];
  Reset?: Schedule;
  Targets?: string[];
  Groups?: string[];
  Hosts?: Host[];
  Subscription?: {
    Title: string;
    URL: string;
    Mode: string;
    Interval: number;
    Clash?: import("./clash").ClashConfig;
  };
  RuleSets?: Record<string, unknown>[];
  Native?: { Inbounds: unknown[] | null; Rules: unknown[] | null };
  Version: number;
  Name: string;
  Host: string;
  BaseURL: string;
  Level: string;
  Running: boolean;
  Inbounds: Inbound[];
  Users: User[];
  Rules: Rule[];
  Outbounds: Outbound[];
  DNS: DNS;
  Final: string;
};
export type Point = { Time: number; Up: number; Down: number };
export function validSeries(series: Point[]) {
  return (
    Array.isArray(series) &&
    series.every(
      (point) =>
        point &&
        Number.isFinite(point.Time) &&
        Number.isFinite(point.Up) &&
        Number.isFinite(point.Down),
    )
  );
}
export type Grant = {
  ID: string;
  Name: string;
  Scope: string;
  Enabled: boolean;
  Until: number;
  Pin: string;
};
export type Remote = {
  Revision: string;
  Group: string;
  Notes: string;
  ID: string;
  Name: string;
  URL: string;
  CA: string;
  Certificate: string;
  Pin?: string;
  Enabled: boolean;
  Token?: string;
  Key?: string;
};
export type Channels = {
  Discord: boolean;
  Wechat: boolean;
  Mail: boolean;
  DiscordURL: string;
  WechatURL: string;
  Host: string;
  Recipient: string;
  Sender: string;
  Password: string;
  Version: number;
};
export type State = {
  PanelVersion?: string;
  // Older nodes omit this field and serve external links in raw/Base64 only.
  SkippedLinks?: Record<string, number> | null;
  Channels?: Channels;
  Nodes?: Remote[];
  Workspaces?: Remote[];
  NodeVersion?: string;
  Remote?: Remote;
  TwoFactor?: boolean;
  Tokens?: Grant[];
  Online?: Record<string, number>;
  LastSeen?: Record<string, number>;
  Version: number;
  Admin: string;
  Config: Config;
  Demo: boolean;
  Telegram: {
    Enabled: boolean;
    Manage: boolean;
    ChatID: string;
    HasToken: boolean;
    Every: number;
    Version: number;
    Connected: boolean;
  };
  CoreVersion: string;
  LegacyCore: boolean;
  External: boolean;
  Started: number;
  Series: Point[];
  Metric: Point & { CPU: number; Memory: number; Total: number };
  Usage: Record<string, { Used: number; Live: number; Up: number }>;
};
export type Entry = { Time: number; Level: string; Message: string };
export const names: Record<string, string> = {
  vless: "VLESS",
  hysteria2: "Hysteria2",
  trojan: "Trojan",
  shadowsocks: "Shadowsocks",
  vmess: "VMess",
  tuic: "TUIC",
  anytls: "AnyTLS",
  mixed: "Mixed",
  direct: "端口转发",
  socks: "SOCKS",
  http: "HTTP",
};
export const id = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (v) =>
    v.toString(16).padStart(2, "0"),
  ).join("");
export const ssDefault = "2022-blake3-aes-128-gcm";
export const ssChaCha = "2022-blake3-chacha20-poly1305";
export const ssCiphers: Record<string, string> = {
  [ssDefault]: "SS2022 · AES-128-GCM",
  "2022-blake3-aes-256-gcm": "SS2022 · AES-256-GCM",
  [ssChaCha]: "SS2022 · ChaCha20-Poly1305",
  "aes-128-gcm": "aes-128-gcm",
  "aes-256-gcm": "aes-256-gcm",
  "chacha20-ietf-poly1305": "chacha20-ietf-poly1305",
};
export function ssFull(i: Inbound, users: User[], count = 1, editing?: string) {
  return (
    i.Type === "shadowsocks" &&
    i.Method === ssChaCha &&
    (count > 1 ||
      users.some((u) => u.ID !== editing && u.Inbounds.includes(i.ID)))
  );
}
export function ssKeySize(method: string) {
  return method === ssDefault
    ? 16
    : method === ssChaCha || method === "2022-blake3-aes-256-gcm"
      ? 32
      : 0;
}
export const newIn = (): Inbound => ({
  ID: id(),
  Name: "",
  Type: "vless",
  Listen: "0.0.0.0",
  Host: "",
  Port: 0,
  Transport: "tcp",
  Security: "reality",
  Path: "",
  SNI: "",
  Cert: "",
  Key: "",
  Private: "",
  ShortID: "",
  Method: ssDefault,
  Enabled: true,
  Vision: true,
});
export const newUser = (inbound = ""): User => ({
  ID: id(),
  Name: "",
  UUID: "",
  Password: "",
  Token: "",
  Expiry: "",
  Inbounds: inbound ? [inbound] : [],
  Enabled: true,
  Quota: 0,
});
// Capture the selected workspace once. Switching a node reloads the entire
// document, so an old editor can never apply its draft to a different host.
const params = new URLSearchParams(location.search);
export const remoteMode = params.has("node");
export function workspace(n: Remote) {
  return (
    "?node=" +
    encodeURIComponent(n.ID) +
    "&rev=" +
    encodeURIComponent(n.Revision) +
    "#overview"
  );
}
export function apiPath(path: string) {
  if (!remoteMode || path === "login" || path === "logout")
    return "./api/" + path;
  const id = params.get("node") || "",
    revision = params.get("rev") || "";
  if (!/^[\w-]{22}$/.test(id) || !/^[\w-]{16,22}$/.test(revision))
    throw Error("节点链接无效");
  return "./api/remote/" + id + "/" + revision + "/" + path;
}
export class PortError extends Error {}
export async function api<T = unknown>(
  url: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const r = await fetch(
    apiPath(url),
    body === undefined
      ? { signal }
      : {
          signal,
          method: "POST",
          headers: { "Content-Type": "application/json", "X-SingUI": "1" },
          body: JSON.stringify(body),
        },
  );
  signal?.throwIfAborted();
  if (!r.ok) {
    if (r.status === 401) window.dispatchEvent(new Event("unauthorized"));
    if (r.status === 422) throw new PortError((await r.text()).trim());
    throw Error((await r.text()).trim());
  }
  return r.json();
}
export function bytes(b: number, precision = 2) {
  let n = 0;
  while (b >= 1024 && n < 5) {
    b /= 1024;
    n++;
  }
  return (
    (n ? b.toFixed(precision) : Math.round(b)) +
    " " +
    ["B", "KB", "MB", "GB", "TB", "PB"][n]
  );
}
export function duration(t: number) {
  let d = Math.max(0, Math.floor(Date.now() / 1000 - t));
  return [
    d > 86399 ? Math.floor(d / 86400) + " 天" : "",
    d > 3599 ? Math.floor((d % 86400) / 3600) + " 小时" : "",
    Math.floor((d % 3600) / 60) + " 分钟",
  ]
    .filter(Boolean)
    .join(" ");
}
export function available(u: User, s: State) {
  if (!u.Enabled) return "已停用";
  if (u.Expiry && u.Expiry < new Date().toISOString().slice(0, 10))
    return "已过期";
  const { Used, Live } = s.Usage[u.ID] || {};
  if (u.Quota && Used >= u.Quota * 2 ** 30) return "已超额";
  return Live ? "在线" : "离线";
}
export function download(name: string, value: unknown) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(
    new Blob([
      typeof value === "string" ? value : JSON.stringify(value, null, 2),
    ]),
  );
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 2000);
}
export type Dialog = {
  kind: string;
  item?: any;
  index?: number;
  title?: string;
  message?: string;
  run?: () => Promise<void>;
};
export type UI = {
  s: State;
  open: (d: Dialog | null) => void;
  apply: (c: Config, msg?: string) => Promise<void>;
  action: (url: string, body?: unknown, msg?: string) => Promise<void>;
  toast: (text: string) => void;
  go: (page: string) => void;
  busy: boolean;
};
export const label: Record<string, string> = {
  rule_set: "规则集",
  auth_user: "认证用户名",
  domain_regex: "域名正则",
  protocol: "协议",
  domain_suffix: "域名后缀",
  domain: "完整域名",
  domain_keyword: "域名关键字",
  ip_cidr: "目标 IP 段",
  source_ip_cidr: "来源 IP 段",
  network: "网络类型",
  ip_is_private: "私有地址",
  inbound: "入站 ID",
};
export const matches = (q: string, ...items: unknown[]) =>
  !q.trim() || items.join(" ").toLowerCase().includes(q.trim().toLowerCase());
export const pages = [
  "系统概览",
  "入站管理",
  "用户管理",
  "订阅管理",
  "出站管理",
  "路由规则",
  "DNS 设置",
  "核心管理",
  "系统日志",
  "面板设置",
  "节点管理",
  "主机监控",
];
