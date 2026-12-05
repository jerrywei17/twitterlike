"use client";

import { createQueryOptions, useMutation, useTransport } from "@connectrpc/connect-query";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { Ban, Volume2, VolumeX } from "lucide-react";
import { useState, type ReactNode } from "react";

import { GraphService, type Relationship } from "@/gen/twitterlike/graph/v1/graph_pb";
import { relationshipLoader } from "@/features/profile/relationship-loader";
import { errorMessage } from "@/lib/api/errors";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Dialog } from "@/components/ui/dialog";
import type { MenuItem } from "@/components/ui/menu";

/**
 * 封鎖、靜音後內容會改變的查詢：首頁與通知會隱藏對方、追蹤關係與數字會變。
 * 封鎖／靜音清單不在此列：在清單頁解除時保留該列（可再按回來），進入頁面時才重新取得。
 */
const AFFECTED = new Set([
  "GetRelationships",
  "GetHomeTimeline",
  "ListNotifications",
  "GetUnreadNotificationCount",
  "ListUserTweets",
  "ListReplies",
  "GetTweet",
  "ListFollowers",
  "ListFollowing",
  "GetFollowCounts",
]);

/**
 * 目前使用者與 userId 的關係。enabled=false 時不查詢。
 * 同一輪渲染的查詢會合併成一個請求（見 RelationshipLoader）；快取 key 與直接呼叫 GetRelationships({userIds:[userId]}) 相同，
 * 所以依方法名稱 invalidate 的地方照常生效。
 */
export function useRelationship(userId: bigint, enabled = true): Relationship | undefined {
  const transport = useTransport();
  const q = useQuery({
    ...createQueryOptions(GraphService.method.getRelationships, { userIds: [userId] }, { transport }),
    queryFn: () => relationshipLoader(transport).load(userId),
    enabled,
  });
  return q.data?.relationships.find((r) => r.userId === userId);
}

/**
 * userIds 中你封鎖的人（user ID 字串）。查詢方式與快取同 useRelationship（合併成一個請求），
 * 所以封鎖、解除封鎖後照常更新；還沒取得或查詢失敗的人視為沒有封鎖。
 */
export function useBlockedUsers(userIds: bigint[]): Set<string> {
  const transport = useTransport();
  const ids = [...new Set(userIds.filter((id) => id > 0n).map(String))].sort().map(BigInt);
  const results = useQueries({
    queries: ids.map((userId) => ({
      ...createQueryOptions(GraphService.method.getRelationships, { userIds: [userId] }, { transport }),
      queryFn: () => relationshipLoader(transport).load(userId),
    })),
  });
  const blocked = new Set<string>();
  results.forEach((r, i) => {
    if (r.data?.relationships.find((x) => x.userId === ids[i])?.blocking) blocked.add(String(ids[i]));
  });
  return blocked;
}

type Action = "block" | "unblock" | "mute" | "unmute";

/**
 * 封鎖／靜音操作。封鎖前先確認；結果以重新取得關係為準。
 * 回傳 run(action) 與要渲染的對話框（確認、錯誤）。
 */
export function useBlockMute(userId: bigint, handle: string): { run: (a: Action) => void; pending: boolean; dialog: ReactNode } {
  const queryClient = useQueryClient();
  const [confirmBlock, setConfirmBlock] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const opts = {
    onSuccess: () =>
      queryClient.invalidateQueries({
        predicate: (q) => q.queryKey[0] === "connect-query" && AFFECTED.has((q.queryKey[1] as { methodName?: string })?.methodName ?? ""),
      }),
    onError: (err: unknown) => setError(errorMessage(err)),
  };
  const block = useMutation(GraphService.method.block, {
    ...opts,
    onSuccess: async () => {
      setConfirmBlock(false);
      await opts.onSuccess();
    },
  });
  const unblock = useMutation(GraphService.method.unblock, opts);
  const mute = useMutation(GraphService.method.mute, opts);
  const unmute = useMutation(GraphService.method.unmute, opts);
  const pending = block.isPending || unblock.isPending || mute.isPending || unmute.isPending;

  const run = (a: Action) => {
    setError(null);
    if (a === "block") return setConfirmBlock(true);
    ({ unblock, mute, unmute })[a].mutate({ userId });
  };

  const dialog = (
    <>
      {confirmBlock && (
        <ConfirmDialog
          open
          title={`要封鎖 @${handle} 嗎？`}
          description="你們會互相取消追蹤，對方不能追蹤你、看不到你的貼文，也不能與你互動。對方不會收到通知。"
          confirmLabel="封鎖"
          destructive
          pending={block.isPending}
          error={block.isError ? errorMessage(block.error) : undefined}
          onConfirm={() => block.mutate({ userId })}
          onClose={() => setConfirmBlock(false)}
        />
      )}
      {error && !confirmBlock && (
        <Dialog open title="無法完成操作" onClose={() => setError(null)}>
          <p role="alert" className="text-body text-muted-foreground">
            {error}
          </p>
          <Button variant="outline" size="lg" className="mt-2" onClick={() => setError(null)}>
            關閉
          </Button>
        </Dialog>
      )}
    </>
  );
  return { run, pending, dialog };
}

/** 「更多」選單中的靜音／封鎖項目；關係尚未取得時回傳 null（選單顯示載入中）。 */
export function blockMuteItems(
  rel: Relationship | undefined,
  handle: string,
  run: (a: Action) => void,
  pending: boolean,
): MenuItem[] | null {
  if (!rel) return null;
  const items: MenuItem[] = [];
  // 被對方封鎖時仍可封鎖對方，但靜音沒有意義
  if (!rel.blocking && !rel.blockedBy)
    items.push(
      rel.muting
        ? { label: `解除靜音 @${handle}`, icon: Volume2, onSelect: () => run("unmute"), disabled: pending }
        : { label: `靜音 @${handle}`, icon: VolumeX, onSelect: () => run("mute"), disabled: pending },
    );
  items.push(
    rel.blocking
      ? { label: `解除封鎖 @${handle}`, icon: Ban, onSelect: () => run("unblock"), disabled: pending }
      : { label: `封鎖 @${handle}`, icon: Ban, onSelect: () => run("block"), destructive: true, disabled: pending },
  );
  return items;
}
