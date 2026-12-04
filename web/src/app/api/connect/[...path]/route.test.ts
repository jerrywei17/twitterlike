import { NextRequest } from "next/server";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { fakeJwt } from "../../../../../test/jwt";

const refreshTokens = vi.fn();
vi.mock("@/lib/session/refresh", () => ({ refreshTokens: (...a: unknown[]) => refreshTokens(...a) }));

const { POST } = await import("@/app/api/connect/[...path]/route");

const ORIGIN = "http://localhost:3000";
const PROC = "twitterlike.timeline.v1.TimelineService/GetHomeTimeline";

function call(
  path: string,
  init: {
    origin?: string | null;
    contentType?: string;
    cookie?: string;
    body?: string;
    xff?: string;
    host?: string;
    forwardedHost?: string;
    url?: string;
  } = {},
) {
  const headers = new Headers({ "content-type": init.contentType ?? "application/json", host: init.host ?? "localhost:3000" });
  if (init.forwardedHost) headers.set("x-forwarded-host", init.forwardedHost);
  if (init.origin !== null) headers.set("origin", init.origin ?? ORIGIN);
  if (init.cookie) headers.set("cookie", init.cookie);
  if (init.xff) headers.set("x-forwarded-for", init.xff);
  headers.set("x-not-forwarded", "secret");
  const req = new NextRequest(`${init.url ?? ORIGIN}/api/connect/${path}`, { method: "POST", headers, body: init.body ?? "{}" });
  return POST(req, { params: Promise.resolve({ path: path.split("/") }) });
}

let upstream: ReturnType<typeof vi.fn>;
beforeEach(() => {
  refreshTokens.mockReset();
  upstream = vi.fn(
    async () => new Response('{"items":[]}', { status: 200, headers: { "content-type": "application/json", "set-cookie": "x=1" } }),
  );
  vi.stubGlobal("fetch", upstream);
});

const sentHeaders = () => upstream.mock.calls[0]![1].headers as Headers;

describe("請求檢查", () => {
  it("procedure 格式不對：404", async () => {
    expect((await call("../../admin")).status).toBe(404);
    expect(upstream).not.toHaveBeenCalled();
  });

  it.each(["Login", "Register", "RefreshToken", "Logout", "SignInWithGoogle", "LinkGoogle", "VerifyEmail", "DeleteAccount"])(
    "會收發 token 的 auth RPC（%s）不轉發",
    async (m) => {
      expect((await call(`twitterlike.auth.v1.AuthService/${m}`)).status).toBe(404);
      expect(upstream).not.toHaveBeenCalled();
    },
  );

  it("其他 auth RPC（例如 GetAccount）照常轉發", async () => {
    expect((await call("twitterlike.auth.v1.AuthService/GetAccount")).status).toBe(200);
  });

  it("跨來源或沒有 Origin：403（CSRF）", async () => {
    expect((await call(PROC, { origin: "https://evil.example" })).status).toBe(403);
    expect((await call(PROC, { origin: null })).status).toBe(403);
    expect(upstream).not.toHaveBeenCalled();
  });

  it("容器中監聽位址（0.0.0.0）與使用者看到的網址不同：以 Host 比對", async () => {
    // standalone server 的 req.url 是監聽位址，不是瀏覽器連到的網址
    expect((await call(PROC, { url: "http://0.0.0.0:3000" })).status).toBe(200);
    expect((await call(PROC, { url: "http://0.0.0.0:3000", origin: "http://0.0.0.0:3000" })).status).toBe(403);
  });

  it("經 ingress 時以 X-Forwarded-Host 比對", async () => {
    const behindProxy = { url: "http://0.0.0.0:3000", host: "web.default.svc:3000", forwardedHost: "twitterlike.example" };
    expect((await call(PROC, { ...behindProxy, origin: "https://twitterlike.example" })).status).toBe(200);
    expect((await call(PROC, { ...behindProxy, origin: "https://evil.example" })).status).toBe(403);
  });

  it("不支援的 content-type：415（避免表單送出的簡單請求繞過 CORS）", async () => {
    expect((await call(PROC, { contentType: "text/plain" })).status).toBe(415);
  });

  it("超過 1 MiB：413", async () => {
    expect((await call(PROC, { body: "x".repeat((1 << 20) + 1) })).status).toBe(413);
  });
});

describe("轉發", () => {
  it("cookie 中的 access token 轉成 Authorization；只轉發白名單 header", async () => {
    const at = fakeJwt(10 * 60_000);
    const res = await call(PROC, { cookie: `at=${at}; rt=r1`, xff: "203.0.113.9" });
    expect(res.status).toBe(200);
    expect(upstream.mock.calls[0]![0]).toBe(`http://localhost:8080/${PROC}`);
    const h = sentHeaders();
    expect(h.get("authorization")).toBe(`Bearer ${at}`);
    expect(h.get("x-forwarded-for")).toBe("203.0.113.9");
    expect(h.get("cookie")).toBeNull();
    expect(h.get("x-not-forwarded")).toBeNull();
    // gateway 的 Set-Cookie 不傳給瀏覽器
    expect(res.headers.get("set-cookie")).toBeNull();
    expect(refreshTokens).not.toHaveBeenCalled();
  });

  it("沒有 cookie：匿名轉發", async () => {
    await call(PROC);
    expect(sentHeaders().get("authorization")).toBeNull();
  });

  it("access token 快過期：先續期，用新 token 轉發並更新 cookie", async () => {
    const fresh = fakeJwt(15 * 60_000);
    refreshTokens.mockResolvedValueOnce({ accessToken: fresh, refreshToken: "r2" });
    const res = await call(PROC, { cookie: `at=${fakeJwt(10_000)}; rt=r1` });
    expect(refreshTokens).toHaveBeenCalledWith("r1", null);
    expect(sentHeaders().get("authorization")).toBe(`Bearer ${fresh}`);
    expect(res.cookies.get("at")?.value).toBe(fresh);
    expect(res.cookies.get("rt")?.value).toBe("r2");
  });

  it("refresh token 已失效：清除 cookie，以匿名身分繼續", async () => {
    refreshTokens.mockResolvedValueOnce(null);
    const res = await call(PROC, { cookie: "rt=revoked" });
    expect(sentHeaders().get("authorization")).toBeNull();
    for (const name of ["at", "rt", "signed_in"]) expect(res.cookies.get(name)?.value).toBe("");
  });

  it("續期時後端暫時無法使用：503，不清除 cookie", async () => {
    refreshTokens.mockRejectedValueOnce(new Error("down"));
    const res = await call(PROC, { cookie: "rt=r1" });
    expect(res.status).toBe(503);
    expect(res.cookies.get("rt")).toBeUndefined();
    expect(upstream).not.toHaveBeenCalled();
  });

  it("沒有 refresh token 且 access token 過期：不送出過期的 token", async () => {
    await call(PROC, { cookie: `at=${fakeJwt(-60_000)}` });
    expect(sentHeaders().get("authorization")).toBeNull();
  });

  it("gateway 連不上：503", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    upstream.mockRejectedValueOnce(new TypeError("fetch failed"));
    const res = await call(PROC);
    expect(res.status).toBe(503);
    expect(await res.json()).toMatchObject({ code: "unavailable" });
  });

  describe("尚未到期的 access token 被 gateway 拒絕（例如帳號被停權）", () => {
    const unauthenticated = () =>
      new Response('{"code":"unauthenticated","message":"account is suspended"}', {
        status: 401,
        headers: { "content-type": "application/json" },
      });

    it("refresh token 也已失效：回傳 401 並清除 cookie（之後導向登入頁不會被導回首頁）", async () => {
      upstream.mockResolvedValueOnce(unauthenticated());
      refreshTokens.mockResolvedValueOnce(null);
      const res = await call(PROC, { cookie: `at=${fakeJwt(10 * 60_000)}; rt=revoked` });
      expect(res.status).toBe(401);
      expect(await res.json()).toMatchObject({ code: "unauthenticated" });
      expect(refreshTokens).toHaveBeenCalledWith("revoked", null);
      expect(upstream).toHaveBeenCalledTimes(1);
      for (const name of ["at", "rt", "signed_in"]) expect(res.cookies.get(name)?.value).toBe("");
    });

    it("換發成功：以新 token 重送一次並更新 cookie", async () => {
      const fresh = fakeJwt(15 * 60_000);
      upstream.mockResolvedValueOnce(unauthenticated());
      refreshTokens.mockResolvedValueOnce({ accessToken: fresh, refreshToken: "r2" });
      const res = await call(PROC, { cookie: `at=${fakeJwt(10 * 60_000)}; rt=r1`, body: '{"pageSize":5}' });
      expect(res.status).toBe(200);
      expect(upstream).toHaveBeenCalledTimes(2);
      const retried = upstream.mock.calls[1]![1];
      expect((retried.headers as Headers).get("authorization")).toBe(`Bearer ${fresh}`);
      expect(new TextDecoder().decode(retried.body as ArrayBuffer)).toBe('{"pageSize":5}');
      expect(res.cookies.get("at")?.value).toBe(fresh);
      expect(res.cookies.get("rt")?.value).toBe("r2");
    });

    it("換發時後端暫時無法使用：回傳原本的 401，不清除 cookie", async () => {
      upstream.mockResolvedValueOnce(unauthenticated());
      refreshTokens.mockRejectedValueOnce(new Error("down"));
      const res = await call(PROC, { cookie: `at=${fakeJwt(10 * 60_000)}; rt=r1` });
      expect(res.status).toBe(401);
      expect(res.cookies.get("rt")).toBeUndefined();
    });

    it("這次請求已經換發過：不再重試", async () => {
      upstream.mockResolvedValueOnce(unauthenticated());
      refreshTokens.mockResolvedValueOnce({ accessToken: fakeJwt(15 * 60_000), refreshToken: "r2" });
      const res = await call(PROC, { cookie: `at=${fakeJwt(10_000)}; rt=r1` });
      expect(res.status).toBe(401);
      expect(refreshTokens).toHaveBeenCalledTimes(1);
      expect(upstream).toHaveBeenCalledTimes(1);
    });
  });

  it("gateway 的錯誤狀態碼與內容原樣回傳", async () => {
    upstream.mockResolvedValueOnce(
      new Response('{"code":"unauthenticated"}', { status: 401, headers: { "content-type": "application/json" } }),
    );
    const res = await call(PROC);
    expect(res.status).toBe(401);
    expect(await res.json()).toEqual({ code: "unauthenticated" });
  });
});
