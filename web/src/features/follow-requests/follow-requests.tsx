"use client";

import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { UserPlus } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { GraphService } from "@/gen/twitterlike/graph/v1/graph_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { Button } from "@/components/ui/button";
import { UserIdPages } from "@/features/profile/user-list";

/** 別人送給你的追蹤請求：核准或拒絕。 */
export function FollowRequestList() {
  const q = useInfiniteQuery(
    GraphService.method.listFollowRequests,
    { pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  return (
    <>
      <p className="border-b px-4 py-3 text-body-sm text-muted-foreground">
        受保護的帳號才會收到追蹤請求。可以在
        <Link href="/settings" className="mx-1 text-link hover:underline">
          設定
        </Link>
        中保護你的貼文。
      </p>
      <UserIdPages query={q} empty="目前沒有追蹤請求。" action={(p) => <RequestActions profile={p} />} />
    </>
  );
}

function RequestActions({ profile }: { profile: Profile }) {
  const queryClient = useQueryClient();
  const [done, setDone] = useState<"accepted" | "declined" | null>(null);
  const refresh = () =>
    void queryClient.invalidateQueries({
      predicate: (q) =>
        q.queryKey[0] === "connect-query" &&
        ["GetRelationships", "ListFollowers", "GetFollowCounts"].includes((q.queryKey[1] as { methodName?: string })?.methodName ?? ""),
    });
  const accept = useMutation(GraphService.method.acceptFollowRequest, {
    onSuccess: () => {
      setDone("accepted");
      refresh();
    },
  });
  const decline = useMutation(GraphService.method.declineFollowRequest, { onSuccess: () => setDone("declined") });
  const target = `@${profile.handle}`;
  if (done) {
    return (
      <span role="status" className="text-body-sm text-muted-foreground">
        {done === "accepted" ? "已核准" : "已拒絕"}
      </span>
    );
  }
  const err = accept.error ?? decline.error;
  const pending = accept.isPending || decline.isPending;
  return (
    <div className="flex flex-col items-end gap-1">
      <div className="flex gap-2">
        <Button size="sm" disabled={pending} onClick={() => accept.mutate({ userId: profile.userId })} aria-label={`核准 ${target}`}>
          核准
        </Button>
        <Button
          size="sm"
          variant="outline"
          disabled={pending}
          onClick={() => decline.mutate({ userId: profile.userId })}
          aria-label={`拒絕 ${target}`}
        >
          拒絕
        </Button>
      </div>
      {err && <span className="text-caption text-destructive">{errorMessage(err)}</span>}
    </div>
  );
}

/** 通知頁上方：有追蹤請求時顯示入口。 */
export function FollowRequestsBanner() {
  const q = useQuery(GraphService.method.listFollowRequests, { pageSize: 20 });
  const n = q.data?.userIds.length ?? 0;
  if (n === 0) return null;
  return (
    <Link href="/follow-requests" className="flex items-center gap-3 border-b px-4 py-3 text-body hover:bg-muted">
      <UserPlus className="size-icon-md text-primary" aria-hidden />
      <span className="flex-1">追蹤請求</span>
      <span className="text-body-strong">{q.data?.nextPageToken ? `${n}+` : n}</span>
    </Link>
  );
}
