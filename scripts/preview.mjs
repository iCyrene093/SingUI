// Generate an offline, read-only walkthrough from a fresh, isolated demo.
import fs from "node:fs";
import { spawn } from "node:child_process";
import { once } from "node:events";
const preview = spawn("./singui", ["-demo", "-listen", "127.0.0.1:0"]);
try {
  const line = String((await once(preview.stderr, "data"))[0]);
  const port = line.match(/127\.0\.0\.1:(\d+)/)?.[1];
  if (!port) throw Error(line);
  const root = "http://127.0.0.1:" + port;
  const get = async (path) => {
    const r = await fetch(root + path);
    if (!r.ok) throw Error("Preview unavailable");
    return r.json();
  };
  const state = await get("/api/state");
  if (!state.Demo) throw Error("Demo mode required");
  const series = {};
  for (const h of [1, 24, 168])
    series[h] = (await get("/api/metrics?hours=" + h)).Series;
  const config = await get("/api/config");
  const defaults = await get("/api/inbound-defaults");
  const logs = await get("/api/logs");
  const links = {};
  for (const u of state.Config.Users) {
    const r = await fetch(root + "/sub/" + u.Token + "?format=raw");
    if (r.ok) links[u.Token] = await r.text();
  }
  function offline({ state, series, logs, config, links, defaults }) {
    const now = () => Math.floor(Date.now() / 1000);
    const ago = state.Metric.Time - state.Started;
    window.fetch = async (url, options) => {
      const path = new URL(url, "https://preview.invalid/");
      const part = path.pathname.split("/").pop();
      if (options?.method === "POST")
        return new Response("离线预览为只读模式", { status: 403 });
      if (path.pathname.startsWith("/sub/")) {
        if (!links[part] || !path.search)
          return new Response("", { status: 404 });
        return new Response(links[part]);
      }
      if (part === "inbound-defaults") return Response.json(defaults);
      if (part === "health")
        return Response.json({
          Samples: [],
          Platform: "linux / amd64",
          CPUs: 4,
        });
      if (part === "activity") return Response.json({});
      if (part === "logs") return Response.json(logs);
      if (part === "config") return Response.json(config);
      state.Started = now() - ago;
      state.Series = series[path.searchParams.get("hours") || 24];
      return Response.json(state);
    };
  }
  const assets = fs.readdirSync("dist/assets");
  const read = (n) =>
    fs.readFileSync("dist/assets/" + assets.find((f) => f.endsWith(n)));
  const logo =
    "data:image/svg+xml;base64," +
    fs.readFileSync("dist/logo.svg").toString("base64");
  const css = String(read(".css")).replace(
    /url\([^)]*\.woff2[^)]*\)/g,
    "url(data:font/woff2;base64," + read(".woff2").toString("base64") + ")",
  );
  // Keep the on-demand YAML parser available in the single-file offline preview.
  const entry = String(fs.readFileSync("dist/index.html")).match(
    /src="\.\/assets\/([^"]+\.js)"/,
  )[1];
  const js = String(read(entry))
    .replace(
      /import\(["'`]\.\/([\w.-]+\.js)["'`]\)/g,
      (_, file) =>
        'import("data:text/javascript;base64,' +
        read(file).toString("base64") +
        '")',
    )
    .replaceAll("./logo.svg", logo)
    .replaceAll("演示模式", "离线预览")
    .replaceAll("仅临时保存", "只读");
  const data = JSON.stringify({
    state,
    series,
    logs,
    config,
    links,
    defaults,
  }).replaceAll("<", "\\u003c");
  const html =
    '<!DOCTYPE html><html lang="zh-CN"><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="Content-Security-Policy" content="connect-src \'none\';img-src data:;font-src data:"><title>SingUI</title><style>' +
    css +
    '</style><body style="margin:0"><div id="root"></div><script>(' +
    offline.toString() +
    ")(" +
    data +
    ')</script><script type="module">' +
    js.replaceAll("</script", "<\\/script") +
    "</script></body></html>";
  fs.writeFileSync(process.argv[2] || "release/SingUI-preview.html", html);
} finally {
  preview.kill();
}
