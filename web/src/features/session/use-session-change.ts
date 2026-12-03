"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useEffect } from "react";

/** 登入、登出、驗證 email 等改變身分的操作完成後：清除查詢快取再導向，避免顯示上一個身分的資料。 */
export function useSessionChange(next: string | undefined) {
  const queryClient = useQueryClient();
  const router = useRouter();
  useEffect(() => {
    if (!next) return;
    queryClient.clear();
    router.replace(next);
    router.refresh();
  }, [next, queryClient, router]);
}
