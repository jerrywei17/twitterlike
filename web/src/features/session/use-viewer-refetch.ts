"use client";

import { useEffect } from "react";

import { useOptionalCurrentUser } from "@/features/session/current-user";

/**
 * 公開頁的 SSR 資料是匿名取得的（liked、retweeted 等恆為 false）。
 * 確認登入身分後，以自己的身分重新取得一次。
 */
export function useViewerRefetch(...refetches: (() => unknown)[]) {
  const viewerId = useOptionalCurrentUser()?.profile.userId;
  useEffect(() => {
    if (viewerId !== undefined) for (const r of refetches) void r();
    // refetch 函式在 TanStack Query 中是穩定的；只在身分確定時觸發。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [viewerId]);
}
