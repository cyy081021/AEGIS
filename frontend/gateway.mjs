import { randomBytes } from "node:crypto";
import { Readable } from "node:stream";
import { pipeline } from "node:stream/promises";

const local = new Set(["localhost", "127.0.0.1", "[::1]"]);
const cookieName = "aegis_workbench";
const cookieFlags = "; HttpOnly; SameSite=Strict; Path=/";
const lifetime = 8 * 60 * 60 * 1000;

export function gateway(address = "http://127.0.0.1:8701") {
  const upstream = new URL(address);
  if (
    upstream.protocol !== "http:" ||
    !local.has(upstream.hostname) ||
    upstream.username ||
    upstream.password ||
    upstream.pathname !== "/" ||
    upstream.search ||
    upstream.hash
  ) {
    throw new Error("AEGIS_API_ORIGIN requires a loopback HTTP origin");
  }
  const sessions = new Map();
  return async function handle(req, res, next) {
    const raw = req.url ?? "/";
    if (!raw.startsWith("/v1/") && raw !== "/workbench/session") return next();
    const fail = (status, code) => {
      res.writeHead(status, {
        "Content-Type": "application/json",
        "Cache-Control": "no-store",
      });
      res.end(JSON.stringify({ code }));
    };
    const host = req.headers.host;
    if (!host || !/^(127\.0\.0\.1|localhost|\[::1\])(:[0-9]+)?$/i.test(host))
      return fail(403, "forbidden");
    if (
      req.headers["sec-fetch-site"] === "cross-site" ||
      (req.headers.origin && req.headers.origin !== "http://" + host)
    )
      return fail(403, "forbidden");
    if (
      !["GET", "HEAD"].includes(req.method) &&
      req.headers["x-aegis-workbench"] !== "1"
    )
      return fail(403, "forbidden");
    const cookie = (req.headers.cookie ?? "")
      .split(";")
      .map((x) => x.trim())
      .find((x) => x.startsWith(cookieName + "="))
      ?.slice(cookieName.length + 1);
    const now = Date.now();
    for (const [id, s] of sessions) if (s.until <= now) sessions.delete(id);
    const abort = new AbortController();
    res.once("close", () => {
      if (!res.writableEnded) abort.abort();
    });
    try {
      if (raw === "/workbench/session") {
        if (req.method === "DELETE") {
          sessions.delete(cookie);
          res.writeHead(204, {
            "Set-Cookie": cookieName + "=; Max-Age=0" + cookieFlags,
            "Cache-Control": "no-store",
          });
          res.end();
          return;
        }
        if (req.method !== "POST") return fail(405, "method_not_allowed");
        let token = "";
        for await (const part of req) {
          token += part.toString();
          if (token.length > 1024) return fail(400, "invalid_request");
        }
        if (!/^[!-~]{1,1024}$/.test(token)) return fail(400, "invalid_request");
        const verified = await fetch(new URL("/v1/identity", upstream), {
          headers: { Authorization: "Bearer " + token },
          redirect: "error",
          signal: AbortSignal.timeout(8000),
        });
        if (!verified.ok) {
          await verified.body?.cancel();
          return fail(
            verified.status === 401 ? 401 : 503,
            verified.status === 401 ? "unauthenticated" : "unavailable",
          );
        }
        const { actor } = await verified.json();
        if (typeof actor !== "string" || !actor)
          return fail(502, "unavailable");
        sessions.delete(cookie);
        if (sessions.size >= 256) return fail(429, "capacity_exceeded");
        const id = randomBytes(32).toString("hex");
        sessions.set(id, { token, until: now + lifetime });
        res.writeHead(200, {
          "Set-Cookie": cookieName + "=" + id + cookieFlags,
          "Content-Type": "application/json",
          "Cache-Control": "no-store",
        });
        res.end(JSON.stringify({ actor }));
        return;
      }
      const s = sessions.get(cookie);
      if (!s) return fail(401, "unauthenticated");
      const url = new URL(raw, upstream);
      if (url.origin !== upstream.origin || !url.pathname.startsWith("/v1/"))
        return fail(400, "invalid_request");
      const headers = { Authorization: "Bearer " + s.token };
      for (const key of ["content-type", "idempotency-key", "content-length"])
        if (req.headers[key]) headers[key] = req.headers[key];
      const options = {
        method: req.method,
        headers,
        redirect: "error",
        signal: abort.signal,
      };
      if (!["GET", "HEAD"].includes(req.method))
        Object.assign(options, { body: req, duplex: "half" });
      const response = await fetch(url, options);
      const privateRead = ["GET", "HEAD"].includes(req.method) && (
        /^\/v1\/projects\/[^/]+\/workflow-runs\/[^/]+\/fixed-inputs$/.test(url.pathname) ||
        /^\/v1\/projects\/[^/]+\/research-checks(?:\/[^/]+(?:\/review-brief)?)?$/.test(url.pathname)
      );
      const privateBody = privateRead ? Buffer.from(await response.arrayBuffer()) : null;
      if (privateRead && (sessions.get(cookie) !== s || s.until <= Date.now())) {
        return fail(401, "unauthenticated");
      }
      if (response.status === 401) sessions.delete(cookie);
      const outgoing = {
        "Cache-Control": privateRead ? "private, no-store" : "no-store",
        "X-Content-Type-Options": "nosniff",
      };
      for (const key of ["content-type", "x-aegis-api-version", "allow"])
        if (response.headers.has(key))
          outgoing[key] = response.headers.get(key);
      res.writeHead(response.status, outgoing);
      if (privateBody) res.end(privateBody);
      else if (response.body) await pipeline(Readable.fromWeb(response.body), res);
      else res.end();
    } catch {
      if (!res.headersSent && !res.destroyed) fail(503, "unavailable");
      else if (!res.writableEnded) res.destroy();
    }
  };
}
