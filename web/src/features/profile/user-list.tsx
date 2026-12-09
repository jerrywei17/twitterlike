"use client";

import { useQuery } from "@connectrpc/connect-query";
import type { ReactNode } from "react";

import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { LoadMore } from "@/components/load-more";
import { UserRow } from "@/features/profile/user-row";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/** 回傳使用者 ID 分頁的 infinite query（按讚者、追蹤者…）中，這個元件用到的部分。 */
type UserIdPagesQuery = {
  data?: { pages: { userIds: bigint[] }[] };
  isPending: boolean;
  isError: boolean;
  error: unknown;
  isFetchingNextPage: boolean;
  hasNextPage: boolean;
  fetchNextPage: () => unknown;
};

/** 使用者清單：graph／tweet 的清單只回傳 ID，每頁再批次取得個人檔案；捲到底載入下一頁。 */
export function UserIdPages({
  query: q,
  empty,
  action,
}: {
  query: UserIdPagesQuery;
  empty: string;
  /** 每列右側的按鈕；未提供時為追蹤按鈕 */
  action?: (p: Profile) => ReactNode;
}) {
  const pages = q.data?.pages ?? [];
  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;
  if (pages.every((p) => p.userIds.length === 0)) return <p className="p-8 text-center text-body text-muted-foreground">{empty}</p>;
  return (
    <div>
      {pages.map((p, i) => (
        <UserPage key={i} userIds={p.userIds} action={action} />
      ))}
      {q.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </div>
  );
}

/** 一頁（最多 20 人）的個人檔案一次批次取得；BatchGetProfiles 一次最多 100 個。 */
function UserPage({ userIds, action }: { userIds: bigint[]; action?: (p: Profile) => ReactNode }) {
  const q = useQuery(UserService.method.batchGetProfiles, { userIds }, { enabled: userIds.length > 0 });
  if (q.isPending) return userIds.length ? <TweetSkeleton /> : null;
  const byId = new Map((q.data?.profiles ?? []).map((p) => [p.userId, p]));
  return userIds.map((id) => {
    const p = byId.get(id);
    return p ? <UserRow key={String(id)} profile={p} action={action?.(p)} /> : null;
  });
}
