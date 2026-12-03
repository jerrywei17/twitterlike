"use client";

import { useInfiniteQuery, useQuery } from "@connectrpc/connect-query";
import Link from "next/link";

import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { LoadMore } from "@/components/load-more";
import { UserRow } from "@/features/profile/user-row";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

export type EngagementKind = "likes" | "retweets";

const kinds = {
  likes: { method: TweetService.method.listLikingUsers, label: "喜歡", empty: "還沒有人喜歡這則貼文。" },
  retweets: { method: TweetService.method.listRetweetingUsers, label: "轉推", empty: "還沒有人轉推這則貼文。" },
} as const;

/** 對某則貼文按讚／轉推的使用者（最近的在前），上方是兩者之間切換的分頁。 */
export function EngagementList({ basePath, tweetId, kind }: { basePath: string; tweetId: bigint; kind: EngagementKind }) {
  return (
    <>
      <nav className="flex border-b" aria-label="互動">
        {(Object.keys(kinds) as EngagementKind[]).map((k) => (
          <Link
            key={k}
            href={`${basePath}/${k}`}
            replace
            aria-current={k === kind ? "page" : undefined}
            className={cn(
              "flex-1 py-3 text-center text-body hover:bg-muted",
              k === kind ? "border-b-2 border-primary font-bold" : "text-muted-foreground",
            )}
          >
            {kinds[k].label}
          </Link>
        ))}
      </nav>
      <Users tweetId={tweetId} kind={kind} />
    </>
  );
}

function Users({ tweetId, kind }: { tweetId: bigint; kind: EngagementKind }) {
  // 兩個 RPC 的請求與回應形狀相同
  const q = useInfiniteQuery(
    kinds[kind].method as typeof TweetService.method.listLikingUsers,
    { tweetId, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const pages = q.data?.pages ?? [];

  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;
  if (pages.every((p) => p.userIds.length === 0))
    return <p className="p-8 text-center text-body text-muted-foreground">{kinds[kind].empty}</p>;
  return (
    <div>
      {pages.map((p, i) => (
        <UserPage key={i} userIds={p.userIds} />
      ))}
      {q.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </div>
  );
}

/** 一頁（最多 20 人）的個人檔案一次批次取得；BatchGetProfiles 一次最多 100 個。 */
function UserPage({ userIds }: { userIds: bigint[] }) {
  const q = useQuery(UserService.method.batchGetProfiles, { userIds }, { enabled: userIds.length > 0 });
  if (q.isPending) return userIds.length ? <TweetSkeleton /> : null;
  const byId = new Map((q.data?.profiles ?? []).map((p) => [p.userId, p]));
  return userIds.map((id) => {
    const p = byId.get(id);
    return p ? <UserRow key={String(id)} profile={p} /> : null;
  });
}
