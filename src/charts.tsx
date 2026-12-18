import { tr } from "./i18n";
import { useId, useState, useEffect, useRef } from "react";
import {
  Cpu,
  MemoryStick,
  Waypoints,
  UsersRound,
  ArrowDown,
  ArrowUp,
  ChevronDown,
  Activity,
} from "lucide-react";
import { bytes, names, type State } from "./model";

const palette = ["#499cff", "#a688ff", "#29cbb0", "#ffa75c", "#91a5c2"];
const sparks = [
  [
    4, 5, 9, 7, 6, 11, 12, 8, 8, 10, 18, 16, 10, 10, 7, 9, 8, 14, 17, 11, 12,
    10, 14, 18,
  ],
  [
    6, 6, 8, 9, 8, 8, 10, 9, 14, 12, 12, 15, 13, 10, 11, 9, 12, 13, 12, 12, 16,
    15, 18,
  ],
  [
    3, 6, 5, 9, 8, 6, 10, 9, 14, 11, 9, 13, 9, 10, 12, 9, 12, 18, 15, 10, 13,
    12, 16, 19,
  ],
  [
    5, 6, 5, 8, 7, 9, 13, 10, 7, 8, 8, 12, 10, 14, 17, 13, 15, 10, 11, 13, 11,
    14, 16,
  ],
];
function path(ys: number[], w: number) {
  if (ys.length < 2) return "";
  const dx = w / (ys.length - 1);
  return ys.reduce(
    (s, y, i) =>
      !i
        ? "M0 " + y
        : s +
          " C" +
          (i - 0.6) * dx +
          " " +
          ys[i - 1] +
          "," +
          (i - 0.4) * dx +
          " " +
          y +
          "," +
          dx * i +
          " " +
          y,
    "",
  );
}
function Curve({
  ys,
  w,
  h,
  color,
  small = false,
}: {
  ys: number[];
  w: number;
  h: number;
  color: string;
  small?: boolean;
}) {
  const id = useId();
  const d = path(ys, w);
  return (
    <>
      <defs>
        <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
          <stop
            offset="0%"
            stopColor={color}
            stopOpacity={small ? 0.29 : 0.25}
          />
          <stop offset="100%" stopColor={color} stopOpacity=".005" />
        </linearGradient>
      </defs>
      <path d={d + " L" + w + " " + h + " H0 Z"} fill={"url(#" + id + ")"} />
      <path
        d={d}
        fill="none"
        stroke={color}
        strokeWidth={small ? 1.85 : 2.35}
        vectorEffect="non-scaling-stroke"
        strokeLinejoin="round"
        strokeLinecap="round"
      />
    </>
  );
}
export function Cards({ s }: { s: State }) {
  const m = s.Metric,
    users = s.Config.Users;
  const live = users.filter((u) => s.Usage[u.ID]?.Live).length,
    connections = s.Config.Inbounds.reduce(
      (n, u) => n + (s.Usage[u.ID]?.Live || 0),
      0,
    );
  const nums = [
    m.CPU,
    m.Total ? (100 * m.Memory) / m.Total : 0,
    connections,
    live,
  ];
  const [history, set] = useState<number[][]>([[], [], [], []]);
  useEffect(
    () => set((h) => h.map((v, i) => [...v.slice(-23), nums[i]])),
    [m.Time],
  );
  return (
    <div className="cards">
      {[Cpu, MemoryStick, Waypoints, UsersRound].map((Icon, i) => {
        const color = palette[i],
          a = s.Demo && s.Started ? sparks[i] : history[i];
        const low = Math.min(...a),
          range = Math.max(1, Math.max(...a) - low);
        const ys = a.map((n) => 34 - (29 * (n - low)) / range);
        return (
          <section
            key={i}
            className="card stat"
            style={{ "--accent": color } as React.CSSProperties}
            title={
              i === 1 ? bytes(m.Memory) + " / " + bytes(m.Total) : undefined
            }
          >
            <div className="row">
              <span
                className="tile"
                style={{ color, background: color + "17" }}
              >
                <Icon size={19} />
              </span>
              {["CPU 使用率", "内存使用率", "活跃连接", "在线用户"].map(tr)[i]}
            </div>
            <div className="row between">
              <strong>
                {i < 2 ? nums[i].toFixed(1) : nums[i].toLocaleString("en-US")}
                {i < 2 ? (
                  <em>%</em>
                ) : i === 3 ? (
                  <small> / {users.length}</small>
                ) : null}
              </strong>
              {ys.length > 1 && (
                <svg
                  className="spark"
                  viewBox="0 0 106 42"
                  preserveAspectRatio="none"
                  aria-hidden
                >
                  <Curve ys={ys} w={106} h={42} color={color} small />
                </svg>
              )}
            </div>
          </section>
        );
      })}
    </div>
  );
}
function tick(t: number, h: number) {
  const d = new Date(t * 1000);
  return h === 168
    ? d.getMonth() + 1 + "/" + d.getDate()
    : d.toTimeString().slice(0, 5);
}
export function Trend({
  s,
  hours,
  setHours,
}: {
  s: State;
  hours: number;
  setHours: (h: number) => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [hover, set] = useState<number | null>(null);
  const [width, resize] = useState(640);
  useEffect(() => {
    const o = new ResizeObserver((e) => resize(e[0].contentRect.width));
    o.observe(ref.current!);
    return () => o.disconnect();
  }, []);
  const [hidden, hide] = useState("");
  const data = s.Series.length ? s.Series : [s.Metric],
    point = data.length > 1 ? data[hover ?? -1] : undefined;
  const max = Math.max(
    1,
    ...data.map((p) =>
      Math.max(hidden === "Up" ? 0 : p.Up, hidden === "Down" ? 0 : p.Down),
    ),
  );
  const unit =
    max >= 1024 ** 3
      ? 1024 ** 3
      : max >= 1024 ** 2
        ? 1024 ** 2
        : max >= 1024
          ? 1024
          : 1;
  const step =
    [
      0.5, 1, 2, 3, 4, 5, 8, 10, 15, 20, 25, 40, 50, 75, 100, 150, 200, 250,
      300,
    ].find((n) => n * 4 >= max / unit) ?? Math.ceil(max / unit / 4);
  const peak = step * 4 * unit,
    rate = bytes(unit).split(" ")[1] + "/s";
  const n = width < 450 ? 4 : 6;
  const end = data.at(-1)!.Time;
  const start = end - hours * 3600;
  const frac = Math.max(0, Math.min(1, (end - data[0].Time) / (end - start)));
  return (
    <section className="card trend">
      <div className="row between">
        <h2>{tr("网络流量")}</h2>
        <div className="segments">
          {[1, 24, 168].map((h, i) => (
            <button
              key={h}
              aria-pressed={h === hours}
              className={h === hours ? "selected" : ""}
              onClick={() => {
                set(null);
                setHours(h);
              }}
            >
              {["1 小时", "24 小时", "7 天"].map(tr)[i]}
            </button>
          ))}
        </div>
      </div>
      <div className="row speeds">
        {(["Down", "Up"] as const).map((k, i) => (
          <button
            key={k}
            className="row"
            aria-pressed={hidden !== k}
            title={hidden === k ? "显示曲线" : "隐藏曲线"}
            onClick={() => hide(hidden === k ? "" : k)}
          >
            <span style={{ color: palette[i], background: palette[i] + "16" }}>
              {i ? <ArrowUp /> : <ArrowDown />}
            </span>
            {tr(i ? "上传" : "下载")}
            <b>{bytes(s.Metric[k])}/s</b>
          </button>
        ))}
      </div>
      <div
        className="plot"
        ref={ref}
        onPointerLeave={() => set(null)}
        onPointerMove={(e) => {
          const b = e.currentTarget.getBoundingClientRect();
          const f = (e.clientX - b.left) / b.width;
          set(
            !frac || data.length < 2 || f < 1 - frac
              ? null
              : Math.min(
                  data.length - 1,
                  Math.round((1 - (1 - f) / frac) * (data.length - 1)),
                ),
          );
        }}
      >
        {[0, 1, 2, 3, 4].map((i) => (
          <div key={i} style={{ top: i * 25 + "%" }} className="gridline">
            <span>
              {(4 - i) * step}
              {i === 4 ? "" : " " + rate}
            </span>
          </div>
        ))}
        <div className="xaxis">
          {Array.from({ length: n + 1 }, (_, i) => (
            <span key={i}>{tick(start + (i * (end - start)) / n, hours)}</span>
          ))}
        </div>
        {data.length > 1 ? (
          <svg
            viewBox="0 0 600 200"
            width={frac * 100 + "%"}
            height="100%"
            preserveAspectRatio="none"
            style={{
              position: "absolute",
              right: 0,
              top: 0,
              overflow: "visible",
            }}
          >
            {(["Down", "Up"] as const).map(
              (k, i) =>
                k !== hidden && (
                  <Curve
                    key={k}
                    ys={data.map((p) => 200 * (1 - p[k] / peak))}
                    color={palette[i]}
                    w={600}
                    h={200}
                  />
                ),
            )}
          </svg>
        ) : (
          <div className="waiting">
            <Activity size={18} />
            {tr("正在采集流量数据")}
          </div>
        )}
        {point && (
          <div
            className="cursor"
            style={{
              left:
                (1 - frac + (frac * hover!) / (data.length - 1)) * 100 + "%",
            }}
          >
            {[point.Down, point.Up].map(
              (v, i) =>
                hidden !== ["Down", "Up"][i] && (
                  <i
                    key={i}
                    style={{
                      top: (1 - v / peak) * 100 + "%",
                      background: palette[i],
                    }}
                  />
                ),
            )}
            <div
              className="tip"
              style={
                point.Time > (start + end) / 2 ? { right: 12 } : { left: 12 }
              }
            >
              {new Date(point.Time * 1000).toLocaleString("zh-CN")}
              <br />
              {tr("下载")}　{bytes(point.Down)}/s
              <br />
              {tr("上传")}　{bytes(point.Up)}/s
            </div>
          </div>
        )}
      </div>
    </section>
  );
}
export function Distribution({ s }: { s: State }) {
  const [by, setBy] = useState("协议"),
    [hover, set] = useState(-1);
  const map: Record<string, number> = Object.create(null);
  s.Config.Inbounds.forEach((i) => {
    const name = by === "协议" ? tr(names[i.Type]) : i.Name;
    map[name] = (map[name] || 0) + s.Usage[i.ID].Used;
  });
  const all = Object.entries(map)
    .filter(([, v]) => v > 0)
    .sort((a, b) => b[1] - a[1]);
  const total = all.reduce((a, b) => a + b[1], 0);
  const items = all.slice(0, 4);
  if (all.length > 4)
    items.push(["其他", all.slice(4).reduce((a, b) => a + b[1], 0)]);
  let from = 0;
  return (
    <section className="card distribution">
      <div className="row between">
        <h2>{tr("流量分布")}</h2>
        <label className="selectMini">
          {tr("按" + by)}
          <ChevronDown size={14} />
          <select
            aria-label="分布维度"
            value={by}
            onChange={(e) => setBy(e.target.value)}
          >
            <option value="协议">{tr("协议")}</option>
            <option value="入站">{tr("入站")}</option>
          </select>
        </label>
      </div>
      <div className="distBody">
        <div className="ring">
          <svg viewBox="0 0 160 160" onPointerLeave={() => set(-1)}>
            {!total && (
              <circle
                cx="80"
                cy="80"
                r="68"
                stroke="var(--line)"
                fill="none"
                strokeWidth="17"
              />
            )}
            {items.map(([key, v], i) => {
              const size = (v / total) * 100;
              const start = from;
              from += size;
              return (
                <circle
                  key={i + key}
                  cx="80"
                  cy="80"
                  r="68"
                  fill="none"
                  transform="rotate(-90 80 80)"
                  pathLength="100"
                  strokeWidth={hover === i ? 19 : 15}
                  stroke={palette[i]}
                  strokeDasharray={
                    Math.max(size - (items.length === 1 ? 0 : 1.15), 0.08) +
                    " 100"
                  }
                  strokeDashoffset={-start}
                  onPointerEnter={() => set(i)}
                  opacity={hover < 0 || hover === i ? 1 : 0.48}
                />
              );
            })}
          </svg>
          <div>
            <span>{items[hover]?.[0] || tr("总流量")}</span>
            <strong>{bytes(items[hover]?.[1] ?? total)}</strong>
          </div>
        </div>
        <div className="legend" onPointerLeave={() => set(-1)}>
          {items.map(([key, v], i) => (
            <div
              key={i + key}
              className="row"
              title={key + " · " + bytes(v)}
              onPointerEnter={() => set(i)}
            >
              <i style={{ background: palette[i] }} />
              <span>{key}</span>
              <b>{((v / total) * 100).toFixed(1)}%</b>
            </div>
          ))}
          {!total && <small>{tr("暂无流量记录")}</small>}
        </div>
      </div>
    </section>
  );
}
