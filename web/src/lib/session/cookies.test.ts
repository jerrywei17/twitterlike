import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import { clearTokens, jwtExpiryMs, needsRefresh, writeTokens, type CookieWriter } from "@/lib/session/cookies";
import { fakeJwt } from "../../../test/jwt";

function recorder() {
  const set: Record<string, { value: string; httpOnly?: boolean; maxAge?: number }> = {};
  const store: CookieWriter = { set: (name, value, o) => (set[name] = { value, httpOnly: o.httpOnly, maxAge: o.maxAge }) };
  return { store, set };
}

describe("jwtExpiryMs", () => {
  it("讀出 exp", () => {
    const now = Date.UTC(2026, 0, 1);
    expect(jwtExpiryMs(fakeJwt(60_000, now))).toBe(now + 60_000);
  });
  it("格式不對時回傳 null", () => {
    expect(jwtExpiryMs("garbage")).toBeNull();
    expect(jwtExpiryMs("a.!!!.c")).toBeNull();
    expect(jwtExpiryMs(`x.${Buffer.from('{"exp":"soon"}').toString("base64url")}.y`)).toBeNull();
  });
});

describe("needsRefresh", () => {
  it("沒有 token、無法解析、或剩不到 60 秒時需要續期", () => {
    expect(needsRefresh(undefined)).toBe(true);
    expect(needsRefresh("garbage")).toBe(true);
    expect(needsRefresh(fakeJwt(30_000))).toBe(true);
    expect(needsRefresh(fakeJwt(-1_000))).toBe(true);
  });
  it("還有足夠時間時不需要", () => {
    expect(needsRefresh(fakeJwt(10 * 60_000))).toBe(false);
  });
});

describe("writeTokens / clearTokens", () => {
  it("token 寫成 httpOnly；signed_in 旗標 JS 可讀；maxAge 依到期時間", () => {
    const { store, set } = recorder();
    writeTokens(store, {
      accessToken: "at1",
      accessTokenExpireTime: timestampFromMs(Date.now() + 15 * 60_000),
      refreshToken: "rt1",
      refreshTokenExpireTime: timestampFromMs(Date.now() + 30 * 86400_000),
    });
    expect(set.at).toMatchObject({ value: "at1", httpOnly: true });
    expect(set.at!.maxAge).toBeGreaterThan(14 * 60);
    expect(set.rt).toMatchObject({ value: "rt1", httpOnly: true });
    expect(set.signed_in).toMatchObject({ value: "1", httpOnly: false });
  });

  it("只換 access token 時（VerifyEmail、LinkGoogle）不動 refresh token", () => {
    const { store, set } = recorder();
    writeTokens(store, { accessToken: "at2" });
    expect(Object.keys(set)).toEqual(["at"]);
  });

  it("clearTokens 讓三個 cookie 都立即過期", () => {
    const { store, set } = recorder();
    clearTokens(store);
    for (const name of ["at", "rt", "signed_in"]) expect(set[name]).toMatchObject({ value: "", maxAge: 0 });
  });
});
