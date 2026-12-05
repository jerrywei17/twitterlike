"use client";

import { useQuery } from "@connectrpc/connect-query";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { DirectMessageService } from "@/gen/twitterlike/dm/v1/dm_pb";
import { useRealtime } from "@/features/realtime/realtime";

/**
 * 導覽列的未讀對話數；未登入時不查詢。
 * 即時更新連線中時用串流的值；否則每分鐘、切回分頁時輪詢。
 */
export function useUnreadConversations(enabled: boolean): number {
  const rt = useRealtime(enabled);
  const live = rt.connected && rt.inbox !== null;
  const q = useQuery(
    DirectMessageService.method.getUnreadConversationCount,
    {},
    { enabled, refetchInterval: live ? false : 60_000, refetchOnWindowFocus: !live },
  );
  return live ? rt.inbox!.unread : Number(q.data?.count ?? 0n);
}

/** 別人傳給你、還沒接受的訊息請求數（不算在未讀中）。即時更新連線中時用串流的值；否則每分鐘輪詢。 */
export function useRequestCount(): number {
  const rt = useRealtime(true);
  const live = rt.connected && rt.inbox !== null;
  const q = useQuery(DirectMessageService.method.getUnreadConversationCount, {}, { refetchInterval: live ? false : 60_000 });
  return live ? rt.inbox!.requests : Number(q.data?.requestCount ?? 0n);
}

/**
 * 私訊頁使用：收件匣有變動（收到或送出訊息、對方已讀、在其他裝置讀過、收回或刪除）時重新取得對話列表與對話。
 * 回傳 live：串流可用；不可用時呼叫端自行輪詢。
 */
export function useInboxSync(): { live: boolean } {
  const rt = useRealtime(true);
  const queryClient = useQueryClient();
  const key = rt.inbox
    ? `${rt.inbox.latestMessageId}:${rt.inbox.readVersion}:${rt.inbox.changeVersion}:${rt.inbox.unread}:${rt.inbox.requests}`
    : null;
  const prev = useRef<string | null>(null);
  useEffect(() => {
    if (key === null) return;
    if (prev.current !== null && prev.current !== key) invalidateDm(queryClient);
    prev.current = key;
  }, [key, queryClient]);
  return { live: rt.connected && rt.inbox !== null };
}

const DM_METHODS = new Set(["ListConversations", "ListDirectMessages", "GetUnreadConversationCount"]);

/** 重新取得所有私訊相關的查詢（對話列表、對話、未讀數）。 */
export function invalidateDm(queryClient: QueryClient) {
  return queryClient.invalidateQueries({
    predicate: (q) => {
      const k = q.queryKey[1] as { serviceName?: string; methodName?: string } | undefined;
      return q.queryKey[0] === "connect-query" && !!k?.methodName && DM_METHODS.has(k.methodName);
    },
  });
}
