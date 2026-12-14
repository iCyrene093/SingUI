import { tr } from "./i18n";
import type { Schedule } from "./model";
const zone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
export function ResetFields({
  value,
  change,
  disabled,
  user = false,
}: {
  value?: Schedule;
  change: (v: Schedule) => void;
  disabled: boolean;
  user?: boolean;
}) {
  const s = value?.Cycle
    ? value
    : { Cycle: "", Zone: zone(), At: "00:00", Weekday: 1, Month: 1, Day: 1 };
  const active = s.Cycle && s.Cycle !== "off";
  const select = (
    key: "Weekday" | "Day" | "Month",
    count: number,
    title: string,
  ) => (
    <label>
      {tr(title)}
      <select
        aria-label={tr(title)}
        value={s[key]}
        onChange={(e) => change({ ...s, [key]: +e.target.value })}
      >
        {Array.from({ length: count }, (_, n) => (
          <option key={n} value={n + 1}>
            {key === "Weekday"
              ? "星期" + "一二三四五六日"[n]
              : n + 1 + (key === "Month" ? " 月" : " 日")}
          </option>
        ))}
      </select>
    </label>
  );
  return (
    <div className="fields">
      <label>
        {tr("自动重置周期")}
        <select
          aria-label={tr("自动重置周期")}
          disabled={disabled}
          value={s.Cycle}
          onChange={(e) =>
            change({
              ...s,
              Cycle: e.target.value,
              Weekday: 1,
              Day: 1,
              Month: 1,
            })
          }
        >
          <option value="">{tr(user ? "跟随面板" : "不重置")}</option>
          {user && <option value="off">{tr("不重置")}</option>}
          <option value="daily">{tr("每天")}</option>
          <option value="weekly">{tr("每周")}</option>
          <option value="monthly">{tr("每月")}</option>
          <option value="yearly">{tr("每年")}</option>
        </select>
      </label>
      {active && (
        <>
          {s.Cycle === "weekly" && select("Weekday", 7, "重置星期")}
          {s.Cycle === "yearly" && select("Month", 12, "重置月份")}
          {["monthly", "yearly"].includes(s.Cycle) &&
            select("Day", 31, "重置日期")}
          <label>
            {tr("重置时间")}
            <input
              type="time"
              required
              value={s.At}
              onChange={(e) => change({ ...s, At: e.target.value })}
            />
          </label>
          <label>
            {tr("重置时区")}
            <select
              aria-label={tr("重置时区")}
              value={s.Zone}
              onChange={(e) => change({ ...s, Zone: e.target.value })}
            >
              {[
                ...new Set([
                  zone(),
                  s.Zone,
                  "UTC",
                  ...((Intl as any).supportedValuesOf?.("timeZone") || []),
                ]),
              ].map((z) => (
                <option value={z} key={z}>
                  {z}
                  {z === zone() ? " · 浏览器" : ""}
                </option>
              ))}
            </select>
          </label>
          <small className="full">
            服务器按保存的时区执行，首次设置保留当前用量。
            {s.Day > 28 && "当月没有该日期时使用最后一天。"}
          </small>
        </>
      )}
      {disabled && <small>计量需要 sing-box 1.14 或更高版本。</small>}
    </div>
  );
}
