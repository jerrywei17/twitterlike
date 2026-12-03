"use client";

import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { GraphService } from "@/gen/twitterlike/graph/v1/graph_pb";
import { Button } from "@/components/ui/button";

type State = "none" | "following" | "requested";

/**
 * 追蹤按鈕：需登入且不是自己時才顯示。onChange 讓上層即時調整追蹤者數。
 * 對象是受保護的帳號時，追蹤改為送出追蹤請求（「已送出請求」，再按一次取消）。
 * @param target 對象的稱呼（例如 @handle）：列表中有很多追蹤按鈕時加進無障礙名稱（「追蹤 @handle」），讓按鈕可區分。
 */
export function FollowButton({ userId, onChange, target }: { userId: bigint; onChange?: (delta: 1 | -1) => void; target?: string }) {
  const queryClient = useQueryClient();
  const rel = useQuery(GraphService.method.getRelationships, { userIds: [userId] });
  const r = rel.data?.relationships.find((x) => x.userId === userId);
  const [override, setOverride] = useState<State | null>(null);
  const state: State = override ?? (r?.following ? "following" : r?.followRequested ? "requested" : "none");
  const [hover, setHover] = useState(false);

  // 追蹤關係改變後，依賴它的資料（受保護帳號的貼文、追蹤者清單）重新取得
  const refresh = () =>
    void queryClient.invalidateQueries({
      predicate: (q) => q.queryKey[0] === "connect-query" && REFRESH.has((q.queryKey[1] as { methodName?: string })?.methodName ?? ""),
    });
  const follow = useMutation(GraphService.method.follow, {
    onSuccess: (res) => {
      // 樂觀地當成追蹤了，結果只是送出請求：改回來
      if (res.requested && override === "following") {
        setOverride("requested");
        onChange?.(-1);
      }
    },
    onError: () => {
      if (override === "following") onChange?.(-1);
      setOverride(null);
    },
  });
  const unfollow = useMutation(GraphService.method.unfollow, {
    onSuccess: refresh,
    onError: () => {
      if (state === "none" && r?.following) onChange?.(1);
      setOverride(null);
    },
  });

  if (!r) return <Button variant="outline" disabled className="w-24" aria-busy />;
  if (r.blocking || r.blockedBy) return null;

  const label = (s: string) => (target ? `${s} ${target}` : undefined);

  if (state === "following" || state === "requested") {
    const idle = state === "following" ? "追蹤中" : "已送出請求";
    const cancel = state === "following" ? "取消追蹤" : "取消請求";
    return (
      <Button
        variant="outline"
        className="w-28 hover:border-destructive hover:text-destructive"
        onMouseEnter={() => setHover(true)}
        onMouseLeave={() => setHover(false)}
        onClick={() => {
          if (state === "following") onChange?.(-1);
          setOverride("none");
          setHover(false);
          unfollow.mutate({ userId });
        }}
        aria-label={label(hover ? cancel : idle)}
      >
        {hover ? cancel : idle}
      </Button>
    );
  }
  const idle = r.followedBy ? "回追" : "追蹤";
  return (
    <Button
      variant="secondary"
      className="w-24 bg-foreground text-background hover:bg-foreground/90"
      onClick={() => {
        if (r.protected) {
          setOverride("requested");
        } else {
          setOverride("following");
          onChange?.(1);
        }
        follow.mutate({ userId }, { onSuccess: (res) => !res.requested && refresh() });
      }}
      aria-label={label(idle)}
    >
      {idle}
    </Button>
  );
}

const REFRESH = new Set(["ListUserTweets", "ListFollowers", "ListFollowing", "ListLikedTweets", "GetHomeTimeline"]);
