// Keep management responses, user credentials and subscription URLs out of Cache Storage.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", event => event.waitUntil(self.clients.claim()));
self.addEventListener("fetch", event => {
  if (event.request.mode !== "navigate" || event.request.url !== self.registration.scope) return;
  event.respondWith(fetch(event.request).catch(() => new Response(
    '<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>SingUI</title><body style="color-scheme:dark;background:#0b0e14;color:#eee;display:grid;place-items:center;min-height:90vh;font-family:system-ui"><main><h1>SingUI</h1><p>无法连接服务器，请检查网络。</p><a style="color:#70baff" href="./">重新连接</a></main></body></html>',
    {status:503, headers:{"Content-Type":"text/html; charset=utf-8","Cache-Control":"no-store"}}
  )));
});
