// The service worker lets a phone install the panel as an app. It keeps
// nothing offline: every request goes to HelioDash, so the panel never
// shows stale data or an old version.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));
self.addEventListener("fetch", () => {});
