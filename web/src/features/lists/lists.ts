"use client";

import { useQueryClient } from "@tanstack/react-query";

/** 列表或其成員改變時要重新取得的查詢。 */
const LIST_METHODS = new Set(["GetList", "ListUserLists", "ListOwnListsForUser", "ListListMembers", "GetListTimeline"]);

export function useInvalidateLists() {
  const queryClient = useQueryClient();
  return () =>
    queryClient.invalidateQueries({
      predicate: (q) => q.queryKey[0] === "connect-query" && LIST_METHODS.has((q.queryKey[1] as { methodName?: string })?.methodName ?? ""),
    });
}

// 與後端一致
export const MAX_LIST_NAME = 25;
export const MAX_LIST_DESC = 100;
