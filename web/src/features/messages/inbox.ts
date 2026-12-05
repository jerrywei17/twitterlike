"use client";

import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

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

const DM_METHODS = new Set(["ListConversations", "ListDirectMessages", "GetUnreadConversationCount", "GetGroup"]);

/** 重新取得所有私訊相關的查詢（對話列表、對話、未讀數）。 */
export function invalidateDm(queryClient: QueryClient) {
  return queryClient.invalidateQueries({
    predicate: (q) => {
      const k = q.queryKey[1] as { serviceName?: string; methodName?: string } | undefined;
      return q.queryKey[0] === "connect-query" && !!k?.methodName && DM_METHODS.has(k.methodName);
    },
  });
}

/**
 * 正在輸入給你的人（只在即時更新連線中時有）：一對一時只看 peerUserId，群組時是該群組中正在輸入的成員（依 user ID 排序）。
 * 每一位到期後自動移除。
 */
export function useTypingUsers(target: { peerUserId?: bigint; groupId?: bigint }): bigint[] {
  const rt = useRealtime(true);
  const groupKey = String(target.groupId ?? 0n);
  const entries = (rt.inbox?.typing ?? []).filter(
    (t) => t.groupId === groupKey && (target.groupId !== undefined || t.userId === String(target.peerUserId)),
  );
  // now：上次有人到期的時間（收到的項目都是收到時才開始計時，一定晚於它）
  const [now, setNow] = useState(() => Date.now());
  const next = Math.min(...entries.map((t) => t.expireAt).filter((at) => at > now));
  useEffect(() => {
    if (!Number.isFinite(next)) return;
    const id = setTimeout(() => setNow(Date.now()), Math.max(0, next - Date.now()) + 50);
    return () => clearTimeout(id);
  }, [next]);
  return entries.filter((t) => t.expireAt > now).map((t) => BigInt(t.userId));
}

/** 對方是否正在輸入要給你的訊息（一對一）。 */
export function usePeerTyping(peerUserId: bigint): boolean {
  return useTypingUsers({ peerUserId }).length > 0;
}

/** 對方能看到「正在輸入」的間隔：持續輸入時最多每 TYPING_REFRESH_MS 告知一次（後端有效 7 秒）。 */
export const TYPING_REFRESH_MS = 4_000;

/**
 * 輸入框使用：有內容且持續輸入時告知對方（群組時是其他成員）「正在輸入」；清空、停用或離開時清除。
 * 呼叫 sent() 表示訊息已送出（後端已清除，下次輸入重新告知）。失敗不影響輸入。
 */
export function useTypingSignal(target: { peerUserId?: bigint; groupId?: bigint }, text: string, enabled: boolean): { sent: () => void } {
  const { mutate } = useMutation(DirectMessageService.method.setTyping);
  const last = useRef(0); // 上次告知「正在輸入」的時間；0 表示目前沒有
  const active = enabled && text.trim() !== "";
  const { peerUserId, groupId } = target;
  useEffect(() => {
    if (active) {
      if (Date.now() - last.current >= TYPING_REFRESH_MS) {
        last.current = Date.now();
        mutate({ peerUserId, groupId, typing: true });
      }
    } else if (last.current !== 0) {
      last.current = 0;
      mutate({ peerUserId, groupId, typing: false });
    }
  }, [active, text, peerUserId, groupId, mutate]);
  useEffect(
    () => () => {
      if (last.current !== 0) mutate({ peerUserId, groupId, typing: false });
    },
    [peerUserId, groupId, mutate],
  );
  return { sent: () => (last.current = 0) };
}
