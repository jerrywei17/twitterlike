"use client";

import { useQuery } from "@connectrpc/connect-query";

import { NotificationService } from "@/gen/twitterlike/notification/v1/notification_pb";
import { useRealtime } from "@/features/realtime/realtime";

/**
 * 導覽列的未讀通知數；未登入時不查詢。
 * 即時更新連線中時用串流的值（標示已讀後約 1 秒內更新）；否則每分鐘、切回分頁時輪詢。
 */
export function useUnreadCount(enabled: boolean): number {
  const rt = useRealtime(enabled);
  const live = rt.connected && rt.unread !== null;
  const q = useQuery(
    NotificationService.method.getUnreadNotificationCount,
    {},
    { enabled, refetchInterval: live ? false : 60_000, refetchOnWindowFocus: !live },
  );
  return live ? rt.unread! : Number(q.data?.count ?? 0n);
}

export function isUnreadCountKey(key: readonly unknown[]): boolean {
  const k = key[1] as { methodName?: string } | undefined;
  return key[0] === "connect-query" && k?.methodName === "GetUnreadNotificationCount";
}
