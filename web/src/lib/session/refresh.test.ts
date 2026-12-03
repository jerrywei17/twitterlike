import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const refreshToken = vi.fn();
vi.mock("@/lib/api/server", () => ({ serverClient: () => ({ refreshToken }) }));

const { refreshTokens } = await import("@/lib/session/refresh");

const tokens = (n: number) => ({ tokens: { accessToken: `at${n}`, refreshToken: `rt${n}` } });

describe("refreshTokens（single-flight）", () => {
  beforeEach(() => {
    refreshToken.mockReset();
    vi.useFakeTimers();
  });
  afterEach(() => vi.useRealTimers());

  it("同一個 refresh token 同時多次續期，只呼叫後端一次且共用結果", async () => {
    let resolve!: (v: unknown) => void;
    refreshToken.mockReturnValueOnce(new Promise((r) => (resolve = r)));
    const calls = Array.from({ length: 5 }, () => refreshTokens("rt-a", null));
    resolve(tokens(1));
    const results = await Promise.all(calls);
    expect(refreshToken).toHaveBeenCalledTimes(1);
    expect(new Set(results.map((r) => r?.accessToken))).toEqual(new Set(["at1"]));
  });

  it("稍晚才到、仍帶舊 refresh token 的請求在保留期間內拿到同一份結果（不重用舊 token）", async () => {
    refreshToken.mockResolvedValueOnce(tokens(2));
    await refreshTokens("rt-b", null);
    vi.advanceTimersByTime(5_000);
    expect((await refreshTokens("rt-b", null))?.accessToken).toBe("at2");
    expect(refreshToken).toHaveBeenCalledTimes(1);
  });

  it("保留期間過後會重新呼叫", async () => {
    refreshToken.mockResolvedValueOnce(tokens(3)).mockResolvedValueOnce(tokens(4));
    await refreshTokens("rt-c", null);
    vi.advanceTimersByTime(11_000);
    expect((await refreshTokens("rt-c", null))?.accessToken).toBe("at4");
    expect(refreshToken).toHaveBeenCalledTimes(2);
  });

  it("refresh token 無效（unauthenticated）時回傳 null", async () => {
    refreshToken.mockRejectedValueOnce(new ConnectError("revoked", Code.Unauthenticated));
    expect(await refreshTokens("rt-d", null)).toBeNull();
  });

  it("暫時性錯誤往外丟，且不保留，下一個請求可以重試", async () => {
    refreshToken.mockRejectedValueOnce(new ConnectError("down", Code.Unavailable)).mockResolvedValueOnce(tokens(5));
    await expect(refreshTokens("rt-e", null)).rejects.toThrow("down");
    expect((await refreshTokens("rt-e", null))?.accessToken).toBe("at5");
  });
});
