"use client";

import { useInfiniteQuery } from "@connectrpc/connect-query";

import { TimelineService } from "@/gen/twitterlike/timeline/v1/timeline_pb";
import { errorMessage } from "@/lib/api/errors";
import { Button } from "@/components/ui/button";
import { LoadMore } from "@/components/load-more";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";

export function HomeTimeline() {
  const q = useInfiniteQuery(
    TimelineService.method.getHomeTimeline,
    { pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );

  if (q.isPending) return <Skeletons />;
  if (q.isError) {
    return (
      <div className="flex flex-col items-center gap-3 p-8 text-center">
        <p className="text-body text-muted-foreground">{errorMessage(q.error)}</p>
        <Button variant="outline" onClick={() => q.refetch()}>
          重試
        </Button>
      </div>
    );
  }

  const items = q.data.pages.flatMap((p) => p.items);
  if (items.length === 0) {
    return (
      <div className="p-8 text-center">
        <p className="text-title">歡迎來到 twitterlike</p>
        <p className="mt-2 text-body text-muted-foreground">追蹤其他人之後，他們的貼文會出現在這裡。</p>
      </div>
    );
  }

  return (
    <div>
      {items.map((it) => (
        <TweetCard
          key={String(it.tweet?.id)}
          tweet={it.tweet!}
          author={it.author}
          originalAuthor={it.retweetedTweetAuthor}
          quotedAuthor={it.quotedTweetAuthor}
        />
      ))}
      {q.isFetchingNextPage && <Skeletons count={2} />}
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </div>
  );
}

function Skeletons({ count = 5 }: { count?: number }) {
  return (
    <div aria-busy aria-label="載入中">
      {Array.from({ length: count }, (_, i) => (
        <TweetSkeleton key={i} />
      ))}
    </div>
  );
}
