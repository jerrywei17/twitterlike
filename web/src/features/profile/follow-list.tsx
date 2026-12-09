"use client";

import { useInfiniteQuery } from "@connectrpc/connect-query";

import { GraphService } from "@/gen/twitterlike/graph/v1/graph_pb";
import { LinkTabs } from "@/components/tabs";
import { UserIdPages } from "@/features/profile/user-list";

export type FollowKind = "followers" | "following";

const kinds = {
  followers: { method: GraphService.method.listFollowers, label: "跟隨者", empty: "還沒有人跟隨。" },
  following: { method: GraphService.method.listFollowing, label: "跟隨中", empty: "還沒有跟隨任何人。" },
} as const;

/** 某位使用者的跟隨者／跟隨中清單（最近的在前），上方是兩者之間切換的分頁。 */
export function FollowList({ handle, userId, kind }: { handle: string; userId: bigint; kind: FollowKind }) {
  // 兩個 RPC 的請求與回應形狀相同
  const q = useInfiniteQuery(
    kinds[kind].method as typeof GraphService.method.listFollowers,
    { userId, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  return (
    <>
      <LinkTabs
        label="跟隨"
        current={kind}
        tabs={(Object.keys(kinds) as FollowKind[]).map((k) => ({ key: k, href: `/${handle}/${k}`, label: kinds[k].label }))}
      />
      <UserIdPages query={q} empty={kinds[kind].empty} />
    </>
  );
}
