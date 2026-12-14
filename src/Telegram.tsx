import { useState } from "react";
import { Send, Check, Bot } from "lucide-react";
import { Toggle } from "./management";
import type { UI } from "./model";

export function Telegram({ ui }: { ui: UI }) {
  const { s, action, busy } = ui;
  const t = s.Telegram;
  const [enabled, enable] = useState(t.Enabled),
    [manage, allow] = useState(t.Manage),
    [chat, setChat] = useState(t.ChatID),
    [token, setToken] = useState(""),
    [every, interval] = useState(t.Every);
  const changed =
    t.Enabled !== enabled ||
    t.Manage !== manage ||
    t.ChatID !== chat ||
    token !== "" ||
    t.Every !== every;
  return (
    <form
      className="card pad stack"
      onSubmit={(e) => {
        e.preventDefault();
        if (s.Demo || busy) return;
        action(
          "telegram",
          {
            Version: t.Version,
            Enabled: enabled,
            Manage: manage,
            ChatID: chat,
            Token: token,
            Every: every,
          },
          enabled ? "Telegram 设置已保存，正在连接" : "Telegram 推送已关闭",
        );
      }}
    >
      <div className="row wrap">
        <span className="tile">
          <Bot size={20} />
        </span>
        <div className="grow">
          <h2>Telegram 机器人</h2>
          <small>
            {s.Demo
              ? "演示环境不会连接 Telegram"
              : t.Enabled
                ? t.Connected
                  ? "已连接 · 仅允许管理员私聊"
                  : "正在连接或重试，请检查令牌与系统日志"
                : "未启用"}
          </small>
        </div>
        <Toggle
          label="启用 Telegram"
          on={enabled}
          click={() => enable(!enabled)}
        />
      </div>
      {enabled && (
        <>
          <div className="fields">
            <label>
              机器人令牌
              <input
                type="password"
                autoComplete="off"
                placeholder={
                  t.HasToken ? "已保存，留空保留原令牌" : "从 @BotFather 获取"
                }
                value={token}
                required={!t.HasToken}
                disabled={s.Demo}
                onChange={(e) => setToken(e.target.value.trim())}
              />
            </label>
            <label>
              管理员私聊 ID
              <input
                inputMode="numeric"
                pattern="[1-9][0-9]{0,15}"
                required
                placeholder="个人数字 ID"
                disabled={s.Demo}
                value={chat}
                onChange={(e) => setChat(e.target.value.trim())}
              />
            </label>
            <label>
              定时状态报告
              <select value={every} onChange={(e) => interval(+e.target.value)}>
                {[0, 1, 6, 24].map((n) => (
                  <option value={n} key={n}>
                    {n ? "每 " + n + " 小时" : "仅事件通知"}
                  </option>
                ))}
              </select>
            </label>
            <div className="row between">
              允许远程管理
              <Toggle
                on={manage}
                label="允许远程管理"
                click={() => allow(!manage)}
              />
            </div>
          </div>
          <small className="hint">
            先向专用机器人发送
            /start。保存后会推送上线状态、内核变更、用户到期及超额提醒。可用
            /status、/users、/inbounds 查询，发送 /help 查看命令。
          </small>
          {manage && (
            <div className="warning">
              该账号将可以启停内核、入站和用户。请核对私聊 ID，并妥善保管令牌。
            </div>
          )}
        </>
      )}
      {(enabled || t.Enabled) && (
        <div className="row wrap">
          <button className="btn primary" disabled={s.Demo || busy || !changed}>
            <Check />
            保存机器人设置
          </button>
          <button
            type="button"
            className="btn"
            disabled={s.Demo || busy || !t.Enabled || changed}
            onClick={() => action("tgtest", {}, "测试消息已加入推送队列")}
          >
            <Send />
            发送测试通知
          </button>
        </div>
      )}
    </form>
  );
}
