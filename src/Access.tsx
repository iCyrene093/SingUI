import { tr } from "./i18n";
import { useEffect, useState } from "react";
import { QRCodeSVG } from "qrcode.react";
import { api, type UI, type Grant } from "./model";
const scopes: Record<string, string> = {
  monitor: "仅监控",
  operate: "监控与内核操作",
  config: "配置读写与运维",
};
export function Access({ ui }: { ui: UI }) {
  const { s } = ui,
    [setup, set] = useState<{ Key: string; Recovery: string }>(),
    [tokens, update] = useState(s.Tokens || []),
    [key, show] = useState(""),
    [busy, wait] = useState(false);
  useEffect(() => update(s.Tokens || []), [s.Tokens]);
  const credentials = (
    <>
      <label>
        {tr("管理员密码")}
        <input
          required
          type="password"
          name="Password"
          autoComplete="current-password"
        />
      </label>
      {s.TwoFactor && (
        <label>
          动态验证码
          <input name="Code" autoComplete="one-time-code" required />
        </label>
      )}
    </>
  );
  const call = async (run: () => Promise<void>) => {
    if (busy) return;
    wait(true);
    try {
      await run();
    } catch (e) {
      ui.toast((e as Error).message);
    } finally {
      wait(false);
    }
  };
  return (
    <>
      <section className="card stack pad">
        <div className="row between">
          <h2>{tr("两步验证")}</h2>
          <span className="badge">{s.TwoFactor ? "已开启" : "未开启"}</span>
        </div>
        <details>
          <summary>{s.TwoFactor ? "关闭两步验证" : "使用身份验证器"}</summary>
          <form
            className="stack extra"
            onSubmit={(e) => {
              e.preventDefault();
              const f = e.currentTarget;
              const data = {
                Username: s.Admin,
                ...Object.fromEntries(new FormData(f)),
              };
              call(async () => {
                if (!s.TwoFactor && !setup) {
                  set(await api("enroll", data));
                  return;
                }
                await api(s.TwoFactor ? "disable-otp" : "enable-otp", data);
                window.location.reload();
              });
            }}
          >
            {credentials}
            {setup && (
              <>
                <div className="qr">
                  <QRCodeSVG
                    size={176}
                    value={
                      "otpauth://totp/SingUI:" +
                      encodeURIComponent(s.Admin) +
                      "?issuer=SingUI&secret=" +
                      setup.Key
                    }
                  />
                </div>
                <small>
                  使用身份验证器扫码，或手动输入下方密钥。10 分钟内完成设置。
                </small>
                <code>{setup.Key}</code>
                <label>
                  一次性恢复码，请离线保管
                  <input
                    readOnly
                    value={setup.Recovery}
                    onClick={(e) => e.currentTarget.select()}
                  />
                </label>
                <label className="row pillcheck">
                  <input type="checkbox" required />
                  我已保存恢复码
                </label>
                <label>
                  六位动态验证码
                  <input
                    required
                    name="Code"
                    pattern="[0-9]{6}"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                  />
                </label>
              </>
            )}
            <button disabled={busy || s.Demo} className="btn primary self">
              {s.TwoFactor ? "关闭两步验证" : setup ? "确认启用" : "获取配对码"}
            </button>
          </form>
        </details>
      </section>
      <section className="card stack pad">
        <h2>{tr("API 令牌")}</h2>
        <small>
          调用时发送 Authorization: Bearer 令牌，写操作另加 X-SingUI:
          1。配置读写权限可访问代理凭据。
        </small>
        {key && (
          <label>
            新令牌只显示一次
            <input
              readOnly
              value={key}
              onClick={(e) => e.currentTarget.select()}
            />
            <button className="link self" onClick={() => show("")}>
              已保存，隐藏令牌
            </button>
          </label>
        )}
        {[...tokens, null].map((g) => (
          <details key={g?.ID || "create"}>
            <summary>
              {g
                ? g.Name +
                  " · " +
                  scopes[g.Scope] +
                  " · " +
                  (g.Until !== 0 && g.Until * 1000 < Date.now()
                    ? "已过期"
                    : g.Enabled
                      ? "有效"
                      : "停用") +
                  " · " +
                  (g.Until
                    ? new Date(g.Until * 1000).toLocaleDateString()
                    : tr("长期有效"))
                : "创建令牌"}
            </summary>
            <form
              className="fields extra"
              onSubmit={(e) => {
                e.preventDefault();
                const form = e.currentTarget,
                  d = new FormData(form),
                  Op =
                    (
                      (e.nativeEvent as SubmitEvent)
                        .submitter as HTMLButtonElement
                    )?.value || (g ? "toggle" : "create");
                const Grant = g
                  ? { ...g, Enabled: !g.Enabled }
                  : {
                      Name: d.get("Name"),
                      Scope: d.get("Scope"),
                      Pin: d.get("Pin"),
                      Until: d.get("Days")
                        ? Math.floor(Date.now() / 1000) +
                          Number(d.get("Days")) * 86400
                        : 0,
                    };
                call(async () => {
                  const r = await api<{ Key: string; Tokens: Grant[] }>(
                    "token",
                    {
                      Username: s.Admin,
                      Password: d.get("Password"),
                      Code: d.get("Code") || "",
                      Grant,
                      Op,
                    },
                  );
                  form.reset();
                  update(r.Tokens);
                  show(r.Key);
                  ui.toast("令牌已更新");
                });
              }}
            >
              {!g && (
                <>
                  <label>
                    令牌名称
                    <input name="Name" required maxLength={80} />
                  </label>
                  <label>
                    权限
                    <select name="Scope">
                      {Object.entries(scopes).map(([k, v]) => (
                        <option key={k} value={k}>
                          {v}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    有效天数
                    <input
                      type="number"
                      name="Days"
                      min="1"
                      max="365"
                      placeholder={tr("长期有效")}
                    />
                  </label>
                  <label>
                    客户端证书 SHA-256 指纹
                    <input
                      name="Pin"
                      placeholder="可选，面板需直接提供 HTTPS"
                    />
                  </label>
                </>
              )}
              {credentials}
              <div className="full row">
                <button
                  className="btn primary"
                  disabled={busy || s.Demo}
                  value={g ? "toggle" : "create"}
                >
                  {!g ? "创建令牌" : g.Enabled ? "停用" : "启用"}
                </button>
                {g && (
                  <button className="btn" value="remove" disabled={busy}>
                    删除令牌
                  </button>
                )}
              </div>
            </form>
          </details>
        ))}
        {!s.Demo && (
          <>
            <a className="link self" download href="./api/backup">
              {tr("下载整库备份")}
            </a>
            <small>
              备份包含登录验证信息、连接密钥和流量记录，请妥善保管。
            </small>
          </>
        )}
      </section>
    </>
  );
}
