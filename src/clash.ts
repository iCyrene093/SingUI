export type Policy = "PROXY" | "DIRECT" | "REJECT";
type Provider = {
  URL: string;
  Behavior: string;
  Format: string;
  Interval: number;
};
export type ClashRule = {
  Type: string;
  Value: string;
  Policy: Policy;
  Options?: string;
  Provider?: Provider;
};
export type ClashConfig = { Rules: ClashRule[]; Final: Policy };
export const emptyClash: ClashConfig = { Rules: [], Final: "PROXY" };
export const ruleTypes = [
  "DOMAIN-SUFFIX",
  "DOMAIN",
  "DOMAIN-KEYWORD",
  "DOMAIN-WILDCARD",
  "IP-CIDR",
  "IP-CIDR6",
  "GEOIP",
  "GEOSITE",
  "DST-PORT",
  "SRC-PORT",
  "NETWORK",
  "PROCESS-NAME",
  "PROCESS-PATH",
  "PROCESS-NAME-WILDCARD",
  "PROCESS-PATH-WILDCARD",
  "IP-ASN",
  "SRC-IP-ASN",
  "SRC-IP-CIDR",
  "SRC-GEOIP",
  "IN-PORT",
  "IN-NAME",
  "IN-TYPE",
  "UID",
  "RULE-SET",
];
export const defaultProvider: Provider = {
  URL: "",
  Behavior: "classical",
  Format: "yaml",
  Interval: 86400,
};

export const projects = [
  "Loyalsoldier/clash-rules",
  "blackmatrix7/ios_rule_script",
];
type Preset = { label: string; project: string; rule: ClashRule };
function preset(
  name: string,
  label: string,
  policy: Policy = "PROXY",
  behavior?: string,
): Preset {
  const project = projects[behavior ? 0 : 1];
  const file = behavior
    ? "release/" + name + ".txt"
    : "master/rule/Clash/" + name + "/" + name + ".yaml";
  return {
    project,
    label,
    rule: {
      Type: "RULE-SET",
      Value: name,
      Policy: policy,
      Options: name === "lancidr" ? "no-resolve" : undefined,
      Provider: {
        ...defaultProvider,
        Behavior: behavior || "classical",
        URL: "https://raw.githubusercontent.com/" + project + "/" + file,
      },
    },
  };
}
export const presets = [
  preset("reject", "广告与跟踪", "REJECT", "domain"),
  preset("private", "私有网络域名", "DIRECT", "domain"),
  preset("lancidr", "局域网 IP", "DIRECT", "ipcidr"),
  preset("direct", "国内常用域名", "DIRECT", "domain"),
  preset("cncidr", "中国大陆 IP", "DIRECT", "ipcidr"),
  preset("proxy", "代理域名", "PROXY", "domain"),
  preset("gfw", "需代理网站", "PROXY", "domain"),
  preset("icloud", "iCloud", "DIRECT", "domain"),
  preset("apple", "Apple 域名", "DIRECT", "domain"),
  preset("google", "Google 域名", "PROXY", "domain"),
  preset("telegramcidr", "Telegram IP", "PROXY", "ipcidr"),
  preset("applications", "常用直连应用", "DIRECT", "classical"),
  preset("AdvertisingLite", "广告精简版", "REJECT"),
  preset("ChinaMax", "中国大陆综合", "DIRECT"),
  preset("Apple", "Apple", "DIRECT"),
  preset("Microsoft", "Microsoft", "DIRECT"),
  ...["YouTube", "Netflix", "Spotify", "Telegram", "OpenAI"].map((name) =>
    preset(name, name),
  ),
];

const encoder = new TextEncoder();
export function checkRule(rule: ClashRule) {
  const { Type, Value, Provider: p } = rule;
  if (!ruleTypes.includes(Type))
    throw Error("不支持此匹配类型，请使用普通 Clash 规则");
  if (
    !Value ||
    Value.trim() !== Value ||
    /[,\p{Cc}]/u.test(Value) ||
    encoder.encode(Value).length > (Type === "RULE-SET" ? 256 : 2048)
  )
    throw Error("请检查匹配内容");
  if (Type.includes("CIDR")) {
    const [address, length, ...extra] = Value.split("/");
    const ipv6 = address.includes(":");
    const valid = ipv6
      ? /^[a-f\d:.]+$/i.test(address) &&
        URL.canParse("https://[" + address + "]")
      : /^(?:(?:0|[1-9]\d{0,2})\.){3}(?:0|[1-9]\d{0,2})$/.test(address) &&
        address.split(".").every((x) => Number(x) <= 255);
    if (
      !valid ||
      (Type === "IP-CIDR6" && !ipv6) ||
      extra.length ||
      !/^(0|[1-9]\d*)$/.test(length) ||
      Number(length) > (ipv6 ? 128 : 32)
    )
      throw Error("请使用有效的 IP 网段");
  }
  if (Type === "NETWORK" && !/^(tcp|udp)$/i.test(Value))
    throw Error("网络类型应为 TCP 或 UDP");
  if (Type.endsWith("-PORT") || Type === "UID") {
    const max = Type === "UID" ? 4294967295 : 65535;
    if (
      !Value.split("/").every((segment) => {
        const [a, b = a] = segment.split("-").map(Number);
        return /^\d+(-\d+)?$/.test(segment) && a <= b && b <= max;
      })
    )
      throw Error("请检查端口或 UID 范围");
  }
  if (
    Type.endsWith("-ASN") &&
    (!/^\d+$/.test(Value) || Number(Value) > 4294967295)
  )
    throw Error("请检查 ASN");
  if (Type === "RULE-SET") {
    if (!p) throw Error("找不到对应的 rule-providers 定义");
    if (
      !["ipcidr", "domain", "classical"].includes(p.Behavior) ||
      !["yaml", "text", "mrs"].includes(p.Format) ||
      (p.Format === "mrs" && p.Behavior === "classical")
    )
      throw Error("规则集类型或格式无效，MRS 仅支持 domain 和 ipcidr");
    if (
      !Number.isInteger(p.Interval) ||
      p.Interval < 1 ||
      p.Interval > 31536000
    )
      throw Error("规则集刷新周期应为 1 到 31536000 秒");
    if (
      p.URL.length > 4096 ||
      encoder.encode(p.URL).length > 4096 ||
      !URL.canParse(p.URL) ||
      !/^https:\/\/[^/]/i.test(p.URL) ||
      /[\s\\#]/.test(p.URL)
    )
      throw Error("规则集需要有效的 HTTPS 地址");
    const url = new URL(p.URL);
    if (url.port === "0") throw Error("规则集地址的端口无效");
    if (
      url.username ||
      url.password ||
      /^https:\/\/[^/]*@/i.test(p.URL.split(/[?#]/, 1)[0])
    )
      throw Error("规则集地址不能包含账号密码");
  }
}

export function checkList(rules: ClashRule[]) {
  if (rules.length > 20000)
    throw Error("规则不能超过 20000 条，大型规则集请使用 HTTPS 地址");
  const providers = new Map<string, string>();
  let size = 0;
  for (const r of rules) {
    size += encoder.encode(JSON.stringify(r)).length + 1;
    if (size > 3 * 1024 * 1024)
      throw Error("展开后的规则过大，请改用 HTTPS 规则集");
    if (!r.Provider) continue;
    const key = JSON.stringify([
      r.Provider.URL,
      r.Provider.Behavior,
      r.Provider.Format,
      r.Provider.Interval,
    ]);
    if (providers.has(r.Value) && providers.get(r.Value) !== key)
      throw Error("已有同名规则集，且配置不同，请修改名称");
    providers.set(r.Value, key);
  }
  if (providers.size > 128) throw Error("规则集不能超过 128 个");
}

type ImportedRule = Omit<ClashRule, "Policy"> & { Policy: string };
export type RuleImport = {
  rules: ImportedRule[];
  final?: string;
  mapping: Map<string, Policy>;
};
export const fileLimit = 2 * 1024 * 1024;
function readProvider(input: unknown): Provider {
  if (
    !(input instanceof Map) ||
    input.get("type") !== "http" ||
    typeof input.get("url") !== "string"
  )
    throw Error("仅支持 HTTP 类型的远程规则集，本地规则集请直接导入 payload");
  if (input.has("header"))
    throw Error("不支持带请求头的规则集，请使用公开规则集");
  return {
    URL: input.get("url"),
    Behavior: input.get("behavior"),
    Format: input.get("format") ?? "yaml",
    Interval: input.get("interval") ?? 86400,
  };
}

async function readSource(text: string): Promise<{
  lines: unknown[];
  providers?: Map<unknown, unknown>;
}> {
  const clean = text.replace(/^\uFEFF/, "");
  if (encoder.encode(clean).length > fileLimit)
    throw Error("导入文件不能超过 2 MB");
  const plain = clean
    .split(/\r?\n/)
    .map((line) => line.replace(/(?:^|\s)#.*$/, "").trim())
    .filter((line) => line && !line.startsWith("//"));
  if (
    !/^(?:[\[{"']|-\s|---|[a-zA-Z][\w-]*:(?:\s|$))/.test(plain[0] || "") &&
    !/^[ \t]*(?:rules|payload|rule-providers):/m.test(clean)
  )
    return { lines: plain };
  const { parseDocument } = await import("yaml");
  const doc = parseDocument(clean, { prettyErrors: false, merge: true });
  if (doc.errors.length) throw Error("YAML 或 JSON 格式无效，请检查缩进和引号");
  const data = doc.toJS({ mapAsMap: true, maxAliasCount: 100 });
  if (Array.isArray(data)) return { lines: data };
  if (data instanceof Map) {
    const lines = data.get("rules") ?? data.get("payload");
    if (Array.isArray(lines))
      return { lines, providers: data.get("rule-providers") };
  }
  throw Error("未找到 rules、payload 或规则列表");
}

export async function parseRules(text: string): Promise<RuleImport> {
  const { lines, providers } = await readSource(text);
  if (!lines.length) throw Error("未找到规则");
  if (lines.length > 20001)
    throw Error("规则不能超过 20000 条，大型规则集请使用 HTTPS 地址");
  const result: RuleImport = { rules: [], mapping: new Map() };
  const policy = (name = "") => {
    const upper = name.toUpperCase();
    if (upper === "PROXY" || upper === "DIRECT" || upper === "REJECT")
      return upper;
    if (!result.mapping.has(name)) {
      if (result.mapping.size >= 128)
        throw Error("自定义策略组不能超过 128 个");
      result.mapping.set(name, upper === "REJECT-DROP" ? "REJECT" : "PROXY");
    }
    return name;
  };
  lines.forEach((line, index) => {
    try {
      if (typeof line !== "string" || !line.trim())
        throw Error("规则应为非空字符串");
      if (result.final !== undefined)
        throw Error("MATCH 或 FINAL 只能出现一次，且必须放在最后");
      if (line.length > 8192) throw Error("单条规则过长");
      const parts = line.split(",").map((p) => p.trim());
      if (parts.some((p) => !p)) throw Error("存在空字段");
      let Type = parts[0].toUpperCase();
      if (Type === "MATCH" || Type === "FINAL") {
        if (parts.length !== 2) throw Error("请检查兜底规则");
        result.final = policy(parts[1]);
        return;
      }
      if (parts.length === 1) {
        const v = parts[0];
        if (ruleTypes.includes(Type)) throw Error("缺少匹配内容");
        if (/^[0-9a-f:.]+\/\d+$/i.test(v))
          Type = v.includes(":") ? "IP-CIDR6" : "IP-CIDR";
        else if (
          /^\d+\.\d+\.\d+\.\d+$/.test(v) ||
          /^[0-9a-f:]+:[0-9a-f:]+$/i.test(v)
        ) {
          Type = v.includes(":") ? "IP-CIDR6" : "IP-CIDR";
          parts[0] += Type === "IP-CIDR" ? "/32" : "/128";
        } else if (v.startsWith("+.") || v.startsWith(".")) {
          Type = "DOMAIN-SUFFIX";
          parts[0] = v.replace(/^\+?\./, "");
        } else if (/^[^/:,\s]+$/.test(v))
          Type = v.includes("*") ? "DOMAIN-WILDCARD" : "DOMAIN";
        else throw Error("无法识别域名或 IP 网段");
        parts.unshift(Type);
      }
      const opts: string[] = [];
      while (
        parts.length > 2 &&
        ["no-resolve", "src"].includes(parts.at(-1)!.toLowerCase())
      )
        opts.unshift(parts.pop()!.toLowerCase());
      if (parts.length > 3 || new Set(opts).size !== opts.length)
        throw Error("请检查策略和附加参数");
      const rule: ClashRule = { Type, Value: parts[1], Policy: "PROXY" };
      if (opts.length) rule.Options = opts.join(",");
      if (Type === "RULE-SET") {
        if (!(providers instanceof Map) || !providers.has(rule.Value))
          throw Error("缺少对应的 rule-providers 定义");
        rule.Provider = readProvider(providers.get(rule.Value));
      }
      checkRule(rule);
      result.rules.push({ ...rule, Policy: policy(parts[2]) });
    } catch (error) {
      throw Error(
        "第 " + (index + 1) + " 条规则 · " + (error as Error).message,
      );
    }
  });
  return result;
}

export function mergeImport(
  current: ClashConfig,
  input: RuleImport,
  replace: boolean,
): ClashConfig {
  const base = replace ? emptyClash : current;
  const resolve = (name: string) => input.mapping.get(name) ?? (name as Policy);
  const Rules = [
    ...(base.Rules ?? []),
    ...input.rules.map((r) => ({ ...r, Policy: resolve(r.Policy) })),
  ];
  checkList(Rules);
  return {
    Rules,
    Final: input.final === undefined ? base.Final : resolve(input.final),
  };
}
