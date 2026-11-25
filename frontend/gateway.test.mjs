import assert from "node:assert/strict";
import { createServer } from "node:http";
import { test } from "node:test";
import { gateway } from "./gateway.mjs";

async function listen(t, handler) {
  const server = createServer(handler);
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  t.after(() => new Promise((resolve) => server.close(resolve)));
  return "http://127.0.0.1:" + server.address().port;
}
test("only a loopback Go origin may receive the platform credential", () => {
  for (const origin of [
    "https://example.org",
    "http://192.0.2.1",
    "http://user:pass@localhost",
    "http://localhost/config",
  ]) {
    assert.throws(() => gateway(origin));
  }
});
test("validates identity, protects writes, rotates the cookie and invalidates logout", async (t) => {
  const seen = [];
  const go = await listen(t, (req, res) => {
    seen.push([req.url, req.headers.authorization]);
    const valid = req.headers.authorization === "Bearer fixture-token";
    res.writeHead(valid ? 200 : 401, { "Content-Type": "application/json" });
    res.end(
      JSON.stringify(
        valid ? { actor: "fixture-viewer" } : { code: "unauthenticated" },
      ),
    );
  });
  const handle = gateway(go);
  const origin = await listen(t, (req, res) =>
    handle(req, res, () => {
      res.writeHead(404);
      res.end();
    }),
  );
  const write = { "X-AEGIS-Workbench": "1" };
  const login = (headers = write) =>
    fetch(origin + "/workbench/session", {
      method: "POST",
      headers,
      body: "fixture-token",
    });
  assert.equal((await login({})).status, 403);
  assert.equal(
    (await login({ ...write, Origin: "https://unrelated.invalid" })).status,
    403,
  );
  assert.equal(
    (
      await fetch(origin + "/v1/identity", {
        headers: { Authorization: "Bearer fixture-token" },
      })
    ).status,
    401,
  );
  assert.equal(seen.length, 0);
  const first = await login();
  const set = first.headers.get("set-cookie");
  assert.equal(first.status, 200);
  assert.match(set, /HttpOnly/);
  assert.match(set, /SameSite=Strict/);
  assert(!set.includes("fixture-token"));
  const cookie = set.split(";")[0];
  const row = await fetch(origin + "/v1/identity", {
    headers: { Cookie: cookie, Authorization: "Bearer another-user" },
  });
  assert.equal(row.status, 200);
  assert.deepEqual(seen.at(-1), ["/v1/identity", "Bearer fixture-token"]);
  const second = await login({ ...write, Cookie: cookie });
  const replacement = second.headers.get("set-cookie").split(";")[0];
  assert.notEqual(replacement, cookie);
  assert.equal(
    (await fetch(origin + "/v1/identity", { headers: { Cookie: cookie } }))
      .status,
    401,
  );
  assert.equal(
    (
      await fetch(origin + "/workbench/session", {
        method: "DELETE",
        headers: { ...write, Cookie: replacement },
      })
    ).status,
    204,
  );
  assert.equal(
    (await fetch(origin + "/v1/identity", { headers: { Cookie: replacement } }))
      .status,
    401,
  );
});
