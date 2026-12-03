"use client";

import { useInfiniteQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowUp } from "lucide-react";

import { TimelineService } from "@/gen/twitterlike/timeline/v1/timeline_pb";
import { errorMessage } from "@/lib/api/errors";
import { Button } from "@/components/ui/button";
import { LoadMore } from "@/components/load-more";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";
import { useHomeNewCount } from "@/features/realtime/realtime";
import { isHomeTimelineKey } from "@/features/timeline/composer";
import { SuggestedUsers } from "@/features/suggestions/suggested-users";

const HOME_INPUT = { pageSize: 20, pageToken: "" };

export function HomeTimeline() {
  const q = useInfiniteQuery(TimelineService.method.getHomeTimeline, HOME_INPUT, {
    pageParamKey: "pageToken",
    getNextPageParam: (last) => last.nextPageToken || undefined,
  });
  // 目前顯示的最新一則；載入完成前不訂閱
  const sinceId = q.isSuccess ? (q.data.pages[0]?.items[0]?.tweet?.id ?? 0n) : undefined;
  const newCount = useHomeNewCount(sinceId);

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
      <div>
        <NewItemsButton count={newCount} />
        <div className="p-8 text-center">
          <p className="text-title">歡迎來到 twitterlike</p>
          <p className="mt-2 text-body text-muted-foreground">追蹤其他人之後，他們的貼文會出現在這裡。</p>
        </div>
        {/* 寬螢幕的右側欄已有推薦追蹤 */}
        <SuggestedUsers limit={5} moreHref="/connect" className="border-t lg:hidden" />
      </div>
    );
  }

  return (
    <div>
      <NewItemsButton count={newCount} />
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

/** 「顯示 N 則新貼文」：回到頂端並從第一頁重新載入首頁。 */
function NewItemsButton({ count }: { count: number }) {
  const queryClient = useQueryClient();
  if (count <= 0) return null;
  const onClick = () => {
    window.scrollTo({ top: 0, behavior: "smooth" });
    // reset：只重新取得第一頁（refetch 會依序重抓所有已載入的頁）
    void queryClient.resetQueries({ predicate: (q) => isHomeTimelineKey(q.queryKey) });
  };
  return (
    <div className="sticky top-14 z-10 flex justify-center py-2" role="status">
      <Button size="sm" className="rounded-full shadow-popover" onClick={onClick}>
        <ArrowUp className="size-icon-sm" aria-hidden />
        顯示 {count >= 20 ? "20+" : count} 則新貼文
      </Button>
    </div>
  );
}
