"use client";

import { useQuery } from "@connectrpc/connect-query";
import { createContext, use, useSyncExternalStore, type ReactNode } from "react";

import { AuthService, type GetAccountResponse } from "@/gen/twitterlike/auth/v1/auth_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { maybeSignedIn } from "@/lib/api/client";

export type CurrentUser = { account: GetAccountResponse; profile: Profile };

const Ctx = createContext<CurrentUser | null>(null);

/**
 * 提供目前使用者。
 * - required（需登入區）：取得前顯示 fallback；未登入時 API 回 unauthenticated，全域錯誤處理會導向登入頁。
 * - 非 required（公開頁）：有登入旗標才查詢，查詢期間與未登入時照常渲染內容（使用者為 null）。
 */
export function CurrentUserProvider({
  required = false,
  fallback,
  children,
}: {
  required?: boolean;
  fallback?: ReactNode;
  children: ReactNode;
}) {
  const flag = useSyncExternalStore(noopSubscribe, maybeSignedIn, () => false);
  const enabled = required || flag;
  const opts = { enabled, staleTime: 5 * 60_000 };
  const account = useQuery(AuthService.method.getAccount, {}, opts);
  // 剛註冊時個人檔案由事件非同步建立，GetMe 可能短暫回 unavailable（通常 1 秒內），由預設重試處理。
  const me = useQuery(UserService.method.getMe, {}, { ...opts, retryDelay: 500 });

  const value = account.data && me.data?.profile ? { account: account.data, profile: me.data.profile } : null;
  if (required && !value) return fallback;
  return <Ctx value={value}>{children}</Ctx>;
}

const noopSubscribe = () => () => {};

export function useCurrentUser(): CurrentUser {
  const v = use(Ctx);
  if (!v) throw new Error("useCurrentUser must be used within <CurrentUserProvider required>");
  return v;
}

/** 未登入或尚未取得時為 null。 */
export function useOptionalCurrentUser(): CurrentUser | null {
  return use(Ctx);
}
