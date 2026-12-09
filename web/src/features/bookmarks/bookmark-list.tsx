"use client";

import { useInfiniteQuery } from "@connectrpc/connect-query";
import { useMemo } from "react";

import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorMessage } from "@/lib/api/errors";
import { LoadMore } from "@/components/load-more";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";
import { useAuthors } from "@/features/tweet/use-authors";

/** 目前使用者的書籤，最近加入的在前。書籤一律是原文（後端把轉推改為原文），不會有轉推列。 */
export function BookmarkList() {
  const q = useInfiniteQuery(
    TweetService.method.listBookmarkedTweets,
    { pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const list = useMemo(() => q.data?.pages.flatMap((p) => p.tweets) ?? [], [q.data]);
  const authors = useAuthors(
    [],
    list.flatMap((t) => [t.authorId, t.quotedTweet?.authorId ?? 0n]),
  );
  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;
  if (list.length === 0 && !q.hasNextPage) {
    return (
      <div className="p-8 text-center">
        <p className="text-title">儲存貼文以便之後查看</p>
        <p className="mt-2 text-body text-muted-foreground">點貼文下方的書籤圖示加入書籤，只有你看得到。</p>
      </div>
    );
  }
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
