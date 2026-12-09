import { timestampMs } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { NextResponse, type NextRequest } from "next/server";

import { DirectMessageService } from "@/gen/twitterlike/dm/v1/dm_pb";
import { NotificationService } from "@/gen/twitterlike/notification/v1/notification_pb";
import { TimelineService } from "@/gen/twitterlike/timeline/v1/timeline_pb";
import { serverClient } from "@/lib/api/server";
import { forwardSession, isSameOrigin } from "@/lib/session/request";

// 即時更新（Server-Sent Events）：把後端的串流 RPC 轉成瀏覽器 EventSource 可讀的格式，一個分頁一條連線。
// - event: unread  data: {"count":N}            未讀通知數（WatchUnreadNotificationCount）
// - event: home    data: {"newItemCount":N}     有 home_since 時：首頁比它新的項目數（WatchHomeTimeline，20 表示 20 以上）
// - event: list    data: {"newItemCount":N}     有 list 與 list_since 時：該列表 timeline 比它新的項目數（WatchListTimeline）
// - event: list-closed                         列表串流失敗（例如看不到列表）：只停止這一項
// - event: inbox   data: {"unread":N,"latestMessageId":"…","readVersion":"…","changeVersion":"…","requests":N,
//                   "typing":[{"userId":"…","groupId":"…","ttlMs":N}]}  私訊收件匣（WatchInbox；ID 為字串；typing 以剩餘毫秒數表示，
//                   不受瀏覽器時鐘偏差影響；groupId 為 "0" 表示一對一）
// - event: inbox-closed                        私訊串流失敗：只停止這一項（客戶端改用輪詢），不中斷其他即時更新
// 後端約 4 分鐘後正常結束串流，這裡隨之結束回應；EventSource 自動重新連線（此時續期 access token）。

/** 上游串流的逾時：須大於後端的 WATCH_MAX_DURATION（4m），讓後端先正常結束。 */
const STREAM_TIMEOUT_MS = 6 * 60_000;
/** 註解行心跳：避免中間代理因閒置切斷連線。 */
const HEARTBEAT_MS = 20_000;
/** 串流正常結束後，EventSource 重新連線前的等待。 */
const RETRY_MS = 1_000;

export async function GET(req: NextRequest) {
  // CSRF：EventSource 的同源 GET 不一定帶 Origin，以 Sec-Fetch-Site 判斷；兩者都沒有時拒絕。
  const site = req.headers.get("sec-fetch-site");
  if (site ? site !== "same-origin" : !isSameOrigin(req)) return error(403, "cross-origin request");

  const homeParam = req.nextUrl.searchParams.get("home_since");
  let homeSince: bigint | null = null;
  if (homeParam !== null) {
    if (!/^\d{1,19}$/.test(homeParam)) return error(400, "invalid home_since");
    homeSince = BigInt(homeParam);
  }

  const listParam = req.nextUrl.searchParams.get("list");
  const listSinceParam = req.nextUrl.searchParams.get("list_since");
  let list: { id: bigint; since: bigint } | null = null;
  if (listParam !== null || listSinceParam !== null) {
    if (!/^\d{1,19}$/.test(listParam ?? "") || !/^\d{1,19}$/.test(listSinceParam ?? "")) return error(400, "invalid list or list_since");
    list = { id: BigInt(listParam!), since: BigInt(listSinceParam!) };
  }

  const session = await forwardSession(req);
  if (!session) return error(503, "session refresh failed");
  if (!session.accessToken) {
    const res = error(401, "not signed in");
    session.applyCookies?.(res);
    return res;
  }

  const abort = new AbortController();
  req.signal.addEventListener("abort", () => abort.abort());
  const opts = { signal: abort.signal, timeoutMs: STREAM_TIMEOUT_MS };
  const client = { accessToken: session.accessToken, forwardedFor: session.forwardedFor };

  const unread = serverClient(NotificationService, client).watchUnreadNotificationCount({}, opts)[Symbol.asyncIterator]();
  // 先等第一則：後端拒絕（例如 token 失效）或無法使用時回傳錯誤狀態碼，EventSource 不會無限快速重連
  let first;
  try {
    first = await unread.next();
  } catch (err) {
    abort.abort();
    const code = ConnectError.from(err).code;
    if (code === Code.Unauthenticated) return error(401, "unauthenticated");
    if (code !== Code.Canceled) console.error("events: upstream stream failed", err);
    return error(503, "upstream unavailable");
  }

  const encoder = new TextEncoder();
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      let closed = false;
      const write = (s: string) => {
        if (!closed) controller.enqueue(encoder.encode(s));
      };
      const close = () => {
        if (closed) return;
        closed = true;
        clearInterval(heartbeat);
        abort.abort();
        try {
          controller.close();
        } catch {
          // 瀏覽器已離開（stream 已被 cancel）
        }
      };
      const send = (event: string, data: object) => write(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`);
      const heartbeat = setInterval(() => write(": ping\n\n"), HEARTBEAT_MS);
      abort.signal.addEventListener("abort", close);

      write(`retry: ${RETRY_MS}\n\n`);
      if (!first.done) send("unread", { count: Number(first.value.count) });

      // 必要的上游串流結束（正常結束或錯誤）就結束整個回應，由 EventSource 重新連線。
      // 非必要的（私訊）出錯時只通知客戶端，避免它故障時整條連線不斷重連；正常結束時一樣結束整個回應。
      const pump = async <T>(it: AsyncIterator<T>, fn: (v: T) => void, onError?: () => void) => {
        let failed = false;
        try {
          for (let r = await it.next(); !r.done; r = await it.next()) fn(r.value);
        } catch (err) {
          const code = ConnectError.from(err).code;
          if (code !== Code.Canceled && !abort.signal.aborted) {
            console.warn("events: upstream stream ended with error", code);
            failed = true;
          }
        } finally {
          if (failed && onError) onError();
          else close();
        }
      };
      void pump(unread, (m) => send("unread", { count: Number(m.count) }));
      const inbox = serverClient(DirectMessageService, client).watchInbox({}, opts)[Symbol.asyncIterator]();
      void pump(
        inbox,
        (m) =>
          send("inbox", {
            unread: Number(m.unreadConversationCount),
            latestMessageId: String(m.latestMessageId),
            readVersion: String(m.readVersion),
            changeVersion: String(m.changeVersion),
            requests: Number(m.requestCount),
            typing: m.typing
              .map((t) => ({
                userId: String(t.userId),
                groupId: String(t.groupId),
                ttlMs: t.expireTime ? timestampMs(t.expireTime) - Date.now() : 0,
              }))
              .filter((t) => t.ttlMs > 0),
          }),
        () => send("inbox-closed", {}),
      );
      if (homeSince !== null) {
        const home = serverClient(TimelineService, client).watchHomeTimeline({ sinceTweetId: homeSince }, opts)[Symbol.asyncIterator]();
        void pump(home, (m) => send("home", { newItemCount: m.newItemCount }));
      }
      if (list !== null) {
        const it = serverClient(TimelineService, client)
          .watchListTimeline({ listId: list.id, sinceTweetId: list.since }, opts)
          [Symbol.asyncIterator]();
        void pump(
          it,
          (m) => send("list", { newItemCount: m.newItemCount }),
          () => send("list-closed", {}),
        );
      }
    },
    cancel() {
      abort.abort();
    },
  });

  const res = new NextResponse(body, {
    headers: {
      "content-type": "text/event-stream; charset=utf-8",
      "cache-control": "no-cache, no-transform",
      // nginx（ingress）不要緩衝
      "x-accel-buffering": "no",
    },
  });
  session.applyCookies?.(res);
  return res;
}

function error(status: number, message: string) {
  return NextResponse.json({ message }, { status });
}
