"use client";

import { useQuery } from "@connectrpc/connect-query";

import { NotificationService } from "@/gen/twitterlike/notification/v1/notification_pb";

/** 導覽列的未讀通知數。每分鐘、切回分頁時更新；未登入時不查詢。 */
export function useUnreadCount(enabled: boolean): number {
  const q = useQuery(
    NotificationService.method.getUnreadNotificationCount,
    {},
    { enabled, refetchInterval: 60_000, refetchOnWindowFocus: true },
  );
  return Number(q.data?.count ?? 0n);
}

export function isUnreadCountKey(key: readonly unknown[]): boolean {
  const k = key[1] as { methodName?: string } | undefined;
  return key[0] === "connect-query" && k?.methodName === "GetUnreadNotificationCount";
}
