import createClient, { type Client } from "openapi-fetch";
import type { components, paths } from "./schema";

export type { components, operations, paths } from "./schema";
export type Session = components["schemas"]["SessionView"];
export type ApiClient = Client<paths>;

/** Same-origin browser client. Keep the active session view in memory (e.g.
 * the result of GET /me on startup, or POST /sessions after login/rotation).
 * Read it at dispatch time so a logout or binding change takes effect at once.
 * Do not use this client for signed S3 URLs; those must not receive API headers.
 */
export function createApiClient(getSession: () => Pick<Session, "csrfToken"> | null | undefined): ApiClient {
  const baseUrl = new URL("/api/v1", window.location.origin);
  const client = createClient<paths>({
    baseUrl: baseUrl.href,
    credentials: "same-origin",
    mode: "same-origin",
    redirect: "error",
  });
  client.use({
    onRequest({ request }) {
      const url = new URL(request.url);
      if (url.origin !== baseUrl.origin || !url.pathname.startsWith(`${baseUrl.pathname}/`)) {
        throw new TypeError("The API client only sends requests to its same-origin API.");
      }
      if (request.method !== "GET" && request.method !== "HEAD" && request.method !== "OPTIONS") {
        const token = getSession()?.csrfToken;
        if (token) request.headers.set("X-CSRF-Token", token);
      }
    },
  });
  return client;
}

/** EventSource reconnects automatically. On both initial/reconnect sync and
 * change hints, fetch GET /me/notifications again; no resource data is in SSE.
 * Close the returned stream on logout or when its consumer unmounts.
 */
export function watchInbox(refresh: () => void): EventSource {
  const path = "/me/notifications/stream" satisfies keyof paths;
  const events = new EventSource(`/api/v1${path}`);
  events.addEventListener("inbox.sync", refresh);
  events.addEventListener("inbox.changed", refresh);
  return events;
}
