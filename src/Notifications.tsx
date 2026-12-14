import { useState } from "react";
import { api, type UI, type Channels } from "./model";
export function Notifications({
  ui,
  settings,
}: {
  ui: UI;
  settings: Channels;
}) {
  const [c, set] = useState(settings),
    [key, show] = useState(""),
    [sending, wait] = useState(false);
  function field(
    k:
      "DiscordURL" | "WechatURL" | "Password" | "Host" | "Sender" | "Recipient",
    name: string,
    secret = false,
  ) {
    return (
      <label>
        {name}
        <input
          autoComplete={secret ? "new-password" : "off"}
          type={secret ? "password" : "text"}
          value={c[k]}
          placeholder={secret ? "留空保留原值" : ""}
          onChange={(e) => set({ ...c, [k]: e.target.value })}
        />
      </label>
    );
  }
  return (
    <section className="card pad stack">
      <h2>状态通知与异地备份</h2>
      <small>
        启用的渠道会收到配置更新、内核异常与配额通知。通知密钥仅在写入时可见。
      </small>
      <details>
        <summary>管理通知渠道</summary>
        <form
          className="stack extra"
          onSubmit={(e) => {
            e.preventDefault();
            ui.action("channels", c, "通知设置已保存");
          }}
        >
          {(["Discord", "Wechat", "Mail"] as const).map((k, i) => (
            <div className="stack" key={k}>
              <label className="row pillcheck">
                <input
                  type="checkbox"
                  checked={c[k]}
                  onChange={(e) => set({ ...c, [k]: e.target.checked })}
                />
                {["Discord", "企业微信", "SMTP 邮件"][i]}
              </label>
              {c[k] &&
                (i === 0 ? (
                  field("DiscordURL", "Discord Webhook", true)
                ) : i === 1 ? (
                  field("WechatURL", "企业微信 Webhook", true)
                ) : (
                  <div className="fields">
                    {field("Host", "SMTP 服务器 · TLS 465")}
                    {field("Sender", "发件地址")}
                    {field("Recipient", "收件地址")}
                    {field("Password", "应用密码", true)}
                  </div>
                ))}
            </div>
          ))}
          <div className="row flexline">
            <button className="btn primary" disabled={ui.s.Demo || ui.busy}>
              保存通知渠道
            </button>
            <button
              type="button"
              className="btn"
              disabled={ui.s.Demo || ui.busy}
              onClick={() => ui.action("channel-test", {}, "测试通知已发送")}
            >
              测试已保存渠道
            </button>
          </div>
        </form>
      </details>
      {ui.s.Telegram.Enabled && (
        <>
          <button
            className="btn self"
            disabled={sending}
            onClick={() =>
              ui.open({
                kind: "confirm",
                title: "发送加密备份？",
                message:
                  "将整库备份加密后发送至已配置的 Telegram 管理员私聊。密钥只在当前面板显示一次。",
                run: async () => {
                  ui.open(null);
                  wait(true);
                  try {
                    const r = await api<{ Key: string }>("tgbackup", {});
                    show(r.Key);
                  } catch (e) {
                    ui.toast((e as Error).message);
                  } finally {
                    wait(false);
                  }
                },
              })
            }
          >
            {sending ? "正在备份…" : "发送加密备份至 Telegram"}
          </button>
          {key && (
            <label>
              请单独保存恢复密钥
              <input
                readOnly
                value={key}
                onClick={(e) => e.currentTarget.select()}
              />
              <button className="link self" onClick={() => show("")}>
                已保存，隐藏密钥
              </button>
            </label>
          )}
        </>
      )}
    </section>
  );
}
