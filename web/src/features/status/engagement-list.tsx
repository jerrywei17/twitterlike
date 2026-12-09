"use client";

import { useInfiniteQuery } from "@connectrpc/connect-query";
import { useMemo } from "react";

import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { LinkTabs } from "@/components/tabs";
import { errorMessage } from "@/lib/api/errors";
import { LoadMore } from "@/components/load-more";
import { UserIdPages } from "@/features/profile/user-list";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";
import { useAuthors } from "@/features/tweet/use-authors";

export type EngagementKind = "likes" | "retweets" | "quotes";

const labels: Record<EngagementKind, string> = { likes: "喜歡", retweets: "轉推", quotes: "引用" };

const userLists = {
  likes: { method: TweetService.method.listLikingUsers, empty: "還沒有人喜歡這則貼文。" },
  retweets: { method: TweetService.method.listRetweetingUsers, empty: "還沒有人轉推這則貼文。" },
} as const;

/** 對某則貼文按讚／轉推的使用者、或引用它的貼文（最近的在前），上方是三者之間切換的分頁。 */
export function EngagementList({ basePath, tweetId, kind }: { basePath: string; tweetId: bigint; kind: EngagementKind }) {
  return (
    <>
      <LinkTabs
        label="互動"
        current={kind}
        tabs={(Object.keys(labels) as EngagementKind[]).map((k) => ({ key: k, href: `${basePath}/${k}`, label: labels[k] }))}
      />
      {kind === "quotes" ? <QuoteTweets tweetId={tweetId} /> : <Users tweetId={tweetId} kind={kind} />}
    </>
  );
}

function Users({ tweetId, kind }: { tweetId: bigint; kind: keyof typeof userLists }) {
  // 兩個 RPC 的請求與回應形狀相同
  const q = useInfiniteQuery(
    userLists[kind].method as typeof TweetService.method.listLikingUsers,
    { tweetId, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  return <UserIdPages query={q} empty={userLists[kind].empty} />;
}

function QuoteTweets({ tweetId }: { tweetId: bigint }) {
  const q = useInfiniteQuery(
    TweetService.method.listQuoteTweets,
    { tweetId, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const list = useMemo(() => q.data?.pages.flatMap((p) => p.tweets) ?? [], [q.data]);
  // 被引用的都是同一則，作者一併查詢
  const authors = useAuthors(
    [],
    list.flatMap((t) => [t.authorId, t.quotedTweet?.authorId ?? 0n]),
  );
  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;
  if (list.length === 0 && !q.hasNextPage) return <p className="p-8 text-center text-body text-muted-foreground">還沒有人引用這則貼文。</p>;
  return (
    <div>
      {list.map((t) => {
        const author = authors.get(t.authorId);
        return author ? (
          <TweetCard key={String(t.id)} tweet={t} author={author} quotedAuthor={authors.get(t.quotedTweet?.authorId ?? 0n)} />
        ) : (
          <TweetSkeleton key={String(t.id)} />
        );
      })}
      {q.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </div>
  );
}
