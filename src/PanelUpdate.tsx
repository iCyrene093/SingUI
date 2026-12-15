import { useEffect, useRef, useState } from "react";
import {
  ArrowUpRight,
  ArrowUpCircle,
  CheckCircle2,
  RefreshCw,
} from "lucide-react";
import { api, bytes, type Remote, type UI } from "./model";
import { tr } from "./i18n";

type Release = {
  Current: string;
  Target: string;
  Available: boolean;
  SHA256: string;
  Size: number;
  Published: string;
  Notes: string;
};
type Status = {
  Current: string;
  Legacy: boolean;
  Supported?: boolean;
  Release?: Release;
  Job?: { Phase: string; Target: string; Message: string; Time: number };
};
const phases: Record<string, string> = {
  checking: "正在核对发行版",
  downloading: "正在下载并校验安装包",
  installing: "正在安装，等待面板重连",
};
const changing = (v?: Status) => !!v?.Job && Object.hasOwn(phases, v.Job.Phase);
export const upgradeMarker = "singui-update:" + location.pathname;
export function PanelUpdate({
  ui,
  node,
  canInstall = true,
  onFinish,
}: {
  ui: UI;
  node?: Remote;
  canInstall?: boolean;
  onFinish?: () => void;
}) {
  const [state, set] = useState<Status>(),
    [error, fail] = useState(""),
    [checking, wait] = useState(false);
  const pending = useRef(false),
    seq = useRef(0),
    finish = useRef(onFinish);
  finish.current = onFinish;
  const remote = node || ui.s.Remote;
  const prefix = node
    ? "remote/" +
      encodeURIComponent(node.ID) +
      "/" +
      encodeURIComponent(node.Revision) +
      "/"
    : "";
  const job = state?.Job,
    release = state?.Release;
  const running = changing(state);
  useEffect(() => {
    if (ui.s.Demo) return;
    let timer = 0;
    let failures = 0;
    const id = ++seq.current;
    async function poll() {
      try {
        const v = await api<Status>(prefix + "panel-update");
        if (id !== seq.current) return;
        fail("");
        set(v);
        failures = 0;
        if (!changing(v)) {
          if (!remote) {
            if (
              v.Job?.Phase === "success" &&
              v.Current !== ui.s.PanelVersion &&
              ui.s.PanelVersion
            ) {
              location.reload();
              return;
            }
            sessionStorage.removeItem(upgradeMarker);
          }
          if (running) finish.current?.();
          return;
        }
      } catch (e) {
        if (id !== seq.current) return;
        if (!running || ++failures >= 60) {
          if (running) set(undefined);
          fail((e as Error).message || tr("连接失败"));
          return;
        }
        fail(tr("正在等待服务恢复…"));
      }
      timer = window.setTimeout(poll, 2000);
    }
    void poll();
    return () => {
      ++seq.current;
      clearTimeout(timer);
    };
  }, [prefix, running, ui.s.Demo]);

  async function check() {
    if (pending.current) return;
    const id = ++seq.current;
    pending.current = true;
    wait(true);
    fail("");
    try {
      const v = await api<Status>(prefix + "panel-check");
      if (id === seq.current) set(v);
    } catch (e) {
      if (id === seq.current) {
        fail((e as Error).message);
        set(undefined);
      }
    } finally {
      pending.current = false;
      wait(false);
    }
  }
  function confirm(r: Release) {
    ui.open({
      kind: "confirm",
      title: tr("更新 SingUI？"),
      message:
        (node ? node.Name + " · " : "") +
        (remote ? remote.URL : tr("本机面板")) +
        " · v" +
        r.Current +
        " → v" +
        r.Target +
        "。" +
        tr(
          "将重启面板并短暂中断连接，保留 sing-box 内核与配置。更新本机后需重新登录。",
        ),
      run: async () => {
        if (pending.current) return;
        pending.current = true;
        wait(true);
        try {
          const v = await api<Status>(prefix + "panel-update", {
            Current: r.Current,
            Target: r.Target,
            SHA256: r.SHA256,
          });
          if (!remote)
            sessionStorage.setItem(upgradeMarker, String(Date.now()));
          set(v);
          fail("");
          ui.open(null);
        } finally {
          pending.current = false;
          wait(false);
        }
      },
    });
  }
  const current = state?.Current || (node ? undefined : ui.s.PanelVersion);
  return (
    <section className={"panelUpdate stack " + (node ? "nested" : "card pad")}>
      <div className="row flexline">
        <span className="tile">
          <ArrowUpCircle size={20} />
        </span>
        <div className="grow">
          <h2>{tr("面板更新")}</h2>
          <small>
            SingUI {current ? "v" + current : ""} ·{" "}
            {remote ? remote.Name : tr("本机面板")}
          </small>
        </div>
        <button
          className="btn"
          type="button"
          disabled={checking || running || ui.s.Demo}
          onClick={check}
        >
          <RefreshCw className={checking ? "spin" : ""} />
          {tr(checking ? "检查中…" : "检查更新")}
        </button>
      </div>
      {ui.s.Demo ? (
        <small>{tr("演示模式不支持在线更新")}</small>
      ) : (
        <div aria-live="polite" className="updateStatus">
          {running && job && (
            <div className="row">
              <RefreshCw size={16} className="spin" />
              {tr(phases[job.Phase])} · v{job.Target}
            </div>
          )}
          {error && <small className={running ? "" : "danger"}>{error}</small>}
          {!running && !checking && release && (
            <div className="releaseBox">
              <div className="row flexline">
                {!release.Available && <CheckCircle2 size={17} />}
                <strong>
                  {tr(
                    release.Available
                      ? "发现新版本"
                      : current === release.Target
                        ? "已是最新版本"
                        : "当前版本高于正式版",
                  )}{" "}
                  · v{release.Target}
                </strong>
                <small>
                  {new Date(release.Published).toLocaleDateString()}
                  {!state?.Legacy && " · " + bytes(release.Size, 1)}
                </small>
                <div className="spacer" />
                <a
                  className="link"
                  href={
                    "https://github.com/iCyrene093/SingUI/releases/tag/v" +
                    encodeURIComponent(release.Target)
                  }
                  target="_blank"
                  rel="noreferrer"
                >
                  GitHub <ArrowUpRight size={14} />
                </a>
              </div>
              {release.Available && release.Notes && <p>{release.Notes}</p>}
              {release.Available && state?.Supported && canInstall && (
                <button
                  className="btn primary self"
                  type="button"
                  onClick={() => confirm(release)}
                >
                  <ArrowUpCircle />
                  {tr("更新至")} v{release.Target}
                </button>
              )}
            </div>
          )}
          {!running && state && !state.Supported && (
            <small>
              {tr(
                state.Legacy
                  ? "此节点需先在终端运行一次一键安装命令，升级至 v0.2.1alpha 或更高版本。"
                  : "未检测到更新服务，请在服务器运行一键安装命令。",
              )}
            </small>
          )}
          {!running && state?.Supported && !canInstall && (
            <small>{tr("安装更新需要配置权限。")}</small>
          )}
          {!running && !release && job?.Phase && (
            <small className={job.Phase === "failed" ? "danger" : ""}>
              {new Date(job.Time * 1000).toLocaleString()} · v{job.Target} ·{" "}
              {job.Phase === "success" ? tr("更新成功") : job.Message}
            </small>
          )}
        </div>
      )}
    </section>
  );
}
