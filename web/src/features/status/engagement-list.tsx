"use client";

import { useInfiniteQuery } from "@connectrpc/connect-query";

import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { LinkTabs } from "@/components/tabs";
import { UserIdPages } from "@/features/profile/user-list";

export type EngagementKind = "likes" | "retweets";

const kinds = {
  likes: { method: TweetService.method.listLikingUsers, label: "喜歡", empty: "還沒有人喜歡這則貼文。" },
  retweets: { method: TweetService.method.listRetweetingUsers, label: "轉推", empty: "還沒有人轉推這則貼文。" },
} as const;

/** 對某則貼文按讚／轉推的使用者（最近的在前），上方是兩者之間切換的分頁。 */
export function EngagementList({ basePath, tweetId, kind }: { basePath: string; tweetId: bigint; kind: EngagementKind }) {
  // 兩個 RPC 的請求與回應形狀相同
  const q = useInfiniteQuery(
    kinds[kind].method as typeof TweetService.method.listLikingUsers,
    { tweetId, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  return (
    <>
      <LinkTabs
        label="互動"
        current={kind}
        tabs={(Object.keys(kinds) as EngagementKind[]).map((k) => ({ key: k, href: `${basePath}/${k}`, label: kinds[k].label }))}
      />
      <UserIdPages query={q} empty={kinds[kind].empty} />
    </>
  );
}
