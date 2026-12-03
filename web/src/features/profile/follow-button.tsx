"use client";

import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useState } from "react";

import { GraphService } from "@/gen/twitterlike/graph/v1/graph_pb";
import { Button } from "@/components/ui/button";

/** 追蹤按鈕：需登入且不是自己時才顯示。onChange 讓上層即時調整追蹤者數。 */
export function FollowButton({ userId, onChange }: { userId: bigint; onChange?: (delta: 1 | -1) => void }) {
  const rel = useQuery(GraphService.method.getRelationships, { userIds: [userId] });
  const r = rel.data?.relationships.find((x) => x.userId === userId);
  const [override, setOverride] = useState<boolean | null>(null);
  const following = override ?? r?.following ?? false;
  const [hover, setHover] = useState(false);

  const revert = () => {
    setOverride(null);
    onChange?.(following ? 1 : -1);
  };
  const follow = useMutation(GraphService.method.follow, { onError: revert });
  const unfollow = useMutation(GraphService.method.unfollow, { onError: revert });

  if (!r) return <Button variant="outline" disabled className="w-24" aria-busy />;
  if (r.blocking || r.blockedBy) return null;

  const onClick = () => {
    const next = !following;
    setOverride(next);
    onChange?.(next ? 1 : -1);
    (next ? follow : unfollow).mutate({ userId });
  };

  return following ? (
    <Button
      variant="outline"
      className="w-28 hover:border-destructive hover:text-destructive"
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      onClick={onClick}
    >
      {hover ? "取消追蹤" : "追蹤中"}
    </Button>
  ) : (
    <Button variant="secondary" className="w-24 bg-foreground text-background hover:bg-foreground/90" onClick={onClick}>
      {r.followedBy ? "回追" : "追蹤"}
    </Button>
  );
}
