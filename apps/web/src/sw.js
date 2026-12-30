// Service worker of the installed app: it opens the UI without a network.
// It holds the built UI files only. Requests to /api/ never go through it, so
// no vault data, even encrypted, reaches its cache.
// The build (vite.config.ts) puts VERSION and SHELL above this code.
// A new version waits until every window is closed, or until the installed app
// asks for it (src/lib/app-update.ts).

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(VERSION).then((cache) => cache.addAll(SHELL.map((path) => new Request(path, { cache: "reload" })))),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) => Promise.all(names.filter((name) => name !== VERSION).map((name) => caches.delete(name)))),
  );
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const { origin, pathname } = new URL(request.url);
  if (request.method !== "GET" || origin !== self.location.origin || pathname.startsWith("/api/")) return;
  // Every page is the same index.html, stored under "/".
  const path = request.mode === "navigate" ? "/" : pathname;
  if (!SHELL.includes(path)) return;
  const cached = () => caches.open(VERSION).then((cache) => cache.match(path));
  event.respondWith(
    // Names under /assets/ carry a content hash. The rest asks the server
    // first, so an update shows on the next load.
    path.startsWith("/assets/")
      ? cached().then((response) => response ?? fetch(request))
      : fetch(request).catch(async () => (await cached()) ?? Response.error()),
  );
});

self.addEventListener("message", (event) => {
  const { kind, assets } = event.data;
  if (kind === "activate") self.skipWaiting();
  if (kind === "holds") event.ports[0].postMessage(assets.every((path) => SHELL.includes(path)));
});
