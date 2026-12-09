import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { NextRequest } from "next/server";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { fakeJwt } from "../../../../test/jwt";

const refreshTokens = vi.fn();
vi.mock("@/lib/session/refresh", () => ({ refreshTokens: (...a: unknown[]) => refreshTokens(...a) }));

type Stream = (input: unknown, opts: { signal: AbortSignal }) => AsyncIterable<unknown>;
const empty: Stream = () => (async function* () {})();
const streams: { unread: Stream; home: Stream; inbox: Stream; list: Stream } = { unread: empty, home: empty, inbox: empty, list: empty };
/** 送出 values 後保持開啟，直到請求結束。 */
const openStream =
  (...values: unknown[]): Stream =>
  (_i, o) =>
    (async function* () {
      yield* values;
      await new Promise((resolve) => o.signal.addEventListener("abort", resolve));
    })();
const calls: { method: string; input: unknown; token?: string }[] = [];
vi.mock("@/lib/api/server", () => ({
  serverClient: (_svc: unknown, opts: { accessToken?: string }) => ({
    watchUnreadNotificationCount: (input: unknown, o: { signal: AbortSignal }) => {
      calls.push({ method: "unread", input, token: opts.accessToken });
      return streams.unread(input, o);
    },
    watchHomeTimeline: (input: unknown, o: { signal: AbortSignal }) => {
      calls.push({ method: "home", input, token: opts.accessToken });
      return streams.home(input, o);
    },
    watchListTimeline: (input: unknown, o: { signal: AbortSignal }) => {
      calls.push({ method: "list", input, token: opts.accessToken });
      return streams.list(input, o);
    },
    watchInbox: (input: unknown, o: { signal: AbortSignal }) => {
      calls.push({ method: "inbox", input, token: opts.accessToken });
      return streams.inbox(input, o);
    },
  }),
}));

const { GET } = await import("@/app/api/events/route");

const TOKEN = fakeJwt(10 * 60_000);

function get(query = "", init: { site?: string | null; cookie?: string | null } = {}) {
  const headers = new Headers({ host: "localhost:3000" });
  if (init.site !== null) headers.set("sec-fetch-site", init.site ?? "same-origin");
  if (init.cookie !== null) headers.set("cookie", init.cookie ?? `at=${TOKEN}; rt=refresh`);
  return GET(new NextRequest(`http://localhost:3000/api/events${query}`, { headers }));
}

async function readAll(res: Response) {
  return await new Response(res.body).text();
}

beforeEach(() => {
  calls.length = 0;
  refreshTokens.mockReset();
  streams.unread = () =>
    (async function* () {
      yield { count: 3n };
      yield { count: 4n };
    })();
  streams.home = () =>
    (async function* () {
      yield { newItemCount: 2 };
    })();
  streams.inbox = openStream();
});

describe("請求檢查", () => {
  it("跨站：403", async () => {
    expect((await get("", { site: "cross-site" })).status).toBe(403);
    expect(calls).toHaveLength(0);
  });

  it("沒有 Sec-Fetch-Site 也沒有同源 Origin：403", async () => {
    expect((await get("", { site: null })).status).toBe(403);
  });

  it("home_since 不是數字：400", async () => {
    expect((await get("?home_since=abc")).status).toBe(400);
  });

  it("未登入：401，不呼叫後端", async () => {
    expect((await get("", { cookie: null })).status).toBe(401);
    expect(calls).toHaveLength(0);
  });

  it("後端回 unauthenticated：401", async () => {
    streams.unread = () =>
      (async function* () {
        yield* [];
        throw new ConnectError("expired", Code.Unauthenticated);
      })();
    expect((await get()).status).toBe(401);
  });

  it("後端無法使用：503", async () => {
    streams.unread = () =>
      (async function* () {
        yield* [];
        throw new ConnectError("down", Code.Unavailable);
      })();
    vi.spyOn(console, "error").mockImplementationOnce(() => {});
    expect((await get()).status).toBe(503);
  });
});

describe("串流", () => {
  it("轉成 SSE：未讀數；上游結束時結束回應", async () => {
    const res = await get();
    expect(res.status).toBe(200);
    expect(res.headers.get("content-type")).toMatch(/^text\/event-stream/);
    const text = await readAll(res);
    expect(text).toContain("retry: 1000\n\n");
    expect(text).toContain('event: unread\ndata: {"count":3}\n\n');
    expect(text).toContain('event: unread\ndata: {"count":4}\n\n');
    expect(text).not.toContain("event: home");
    expect(calls).toEqual([
      { method: "unread", input: {}, token: TOKEN },
      { method: "inbox", input: {}, token: TOKEN },
    ]);
  });

  it("有 home_since 時也轉發首頁新貼文數", async () => {
    // 未讀串流保持開啟，首頁串流結束時整個回應結束
    streams.unread = openStream({ count: 0n });
    const text = await readAll(await get("?home_since=123456789012345678"));
    expect(text).toContain('event: home\ndata: {"newItemCount":2}\n\n');
    expect(calls[2]).toEqual({ method: "home", input: { sinceTweetId: 123456789012345678n }, token: TOKEN });
  });

  it("list 與 list_since 要一起給且是數字：否則 400", async () => {
    expect((await get("?list=5")).status).toBe(400);
    expect((await get("?list_since=5")).status).toBe(400);
    expect((await get("?list=x&list_since=5")).status).toBe(400);
  });

  it("有 list 時轉發列表新貼文數", async () => {
    streams.unread = openStream({ count: 0n });
    streams.list = () =>
      (async function* () {
        yield { newItemCount: 3 };
      })();
    const text = await readAll(await get("?list=42&list_since=123456789012345678"));
    expect(text).toContain('event: list\ndata: {"newItemCount":3}\n\n');
    expect(calls.find((c) => c.method === "list")).toEqual({
      method: "list",
      input: { listId: 42n, sinceTweetId: 123456789012345678n },
      token: TOKEN,
    });
  });

  it("列表串流失敗（看不到列表）：只送 list-closed，不中斷其他項目", async () => {
    streams.unread = openStream({ count: 0n });
    streams.inbox = () =>
      (async function* () {
        yield { unreadConversationCount: 1n, latestMessageId: 1n, readVersion: 1n, typing: [] };
      })();
    streams.list = () =>
      (async function* () {
        throw new ConnectError("no list", Code.NotFound);
      })();
    const text = await readAll(await get("?list=42&list_since=0"));
    expect(text).toContain("event: list-closed");
    expect(text).toContain("event: inbox");
  });

  it("正在輸入以剩餘毫秒數轉發，已過期的略過", async () => {
    streams.unread = openStream({ count: 0n });
    const now = Date.now();
    streams.inbox = () =>
      (async function* () {
        yield {
          unreadConversationCount: 0n,
          latestMessageId: 0n,
          readVersion: 0n,
          changeVersion: 0n,
          requestCount: 0n,
          typing: [
            { userId: 7n, expireTime: timestampFromMs(now + 7_000), groupId: 9n },
            { userId: 8n, expireTime: timestampFromMs(now - 1_000) },
          ],
        };
      })();
    const text = await readAll(await get());
    const data = JSON.parse(/event: inbox\ndata: (.*)\n/.exec(text)![1]!) as {
      typing: { userId: string; groupId: string; ttlMs: number }[];
    };
    expect(data.typing).toHaveLength(1);
    expect(data.typing[0]!.userId).toBe("7");
    expect(data.typing[0]!.groupId).toBe("9");
    expect(data.typing[0]!.ttlMs).toBeGreaterThan(5_000);
    expect(data.typing[0]!.ttlMs).toBeLessThanOrEqual(7_000);
  });

  it("轉發私訊收件匣（ID 為字串）", async () => {
    streams.unread = openStream({ count: 0n });
    streams.inbox = () =>
      (async function* () {
        yield {
          unreadConversationCount: 2n,
          latestMessageId: 123456789012345678n,
          readVersion: 5n,
          changeVersion: 7n,
          requestCount: 3n,
          typing: [],
        };
      })();
    const text = await readAll(await get());
    expect(text).toContain(
      'event: inbox\ndata: {"unread":2,"latestMessageId":"123456789012345678","readVersion":"5","changeVersion":"7","requests":3,"typing":[]}\n\n',
    );
  });

  it("私訊串流失敗：送出 inbox-closed，其他串流繼續", async () => {
    vi.spyOn(console, "warn").mockImplementationOnce(() => {});
    streams.unread = (_i, o) =>
      (async function* () {
        yield { count: 1n };
        await new Promise((resolve) => setTimeout(resolve, 50));
        yield { count: 2n };
        await new Promise((resolve) => o.signal.addEventListener("abort", resolve));
      })();
    streams.inbox = () =>
      (async function* () {
        yield* [];
        throw new ConnectError("down", Code.Unavailable);
      })();
    const res = await get();
    const reader = res.body!.getReader();
    const decoder = new TextDecoder();
    let text = "";
    while (!text.includes('{"count":2}')) {
      const r = await reader.read();
      if (r.done) break;
      text += decoder.decode(r.value);
    }
    await reader.cancel();
    expect(text).toContain("event: inbox-closed\n");
    expect(text).toContain('event: unread\ndata: {"count":2}\n\n');
  });
});
