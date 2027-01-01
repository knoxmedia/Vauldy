/**
 * Runtime context path for sub-path deployments (server.context_path).
 *
 * The backend injects `window.__CONTEXT_PATH__` into index.html when the app
 * is mounted under e.g. `/powermedia`. Root deployments leave it unset and
 * every helper here degenerates to identity — no rebuild per environment.
 */
declare global {
  interface Window {
    __CONTEXT_PATH__?: string;
  }
}

/** Normalized prefix: "" (root) or "/powermedia" (no trailing slash). */
export function getContextPath(): string {
  if (typeof window === "undefined") return "";
  const raw = window.__CONTEXT_PATH__ ?? "";
  let cp = raw.trim();
  if (!cp || cp === "/") return "";
  if (!cp.startsWith("/")) cp = "/" + cp;
  while (cp.length > 1 && cp.endsWith("/")) cp = cp.slice(0, -1);
  return cp === "/" ? "" : cp;
}

/**
 * Prepend the context path to a root-absolute path (`/api/v1/...`).
 * Relative paths, hash URLs, and already-prefixed paths are returned as-is.
 */
export function withContext(path: string): string {
  const cp = getContextPath();
  if (!cp || !path) return path;
  if (!path.startsWith("/")) return path;
  if (path === cp || path.startsWith(cp + "/")) return path;
  return cp + path;
}
