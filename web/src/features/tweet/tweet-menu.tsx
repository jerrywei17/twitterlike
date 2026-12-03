"use client";

import { useMutation } from "@connectrpc/connect-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { useQueryClient } from "@tanstack/react-query";
import { Flag, Pencil, Pin, PinOff, Trash2 } from "lucide-react";
import { useState } from "react";

import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorMessage } from "@/lib/api/errors";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { MoreMenu } from "@/components/ui/menu";
import { blockMuteItems, useBlockMute, useRelationship } from "@/features/profile/relationship";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { markDeleted } from "@/features/tweet/deleted";
import { canEdit, EditTweetDialog } from "@/features/tweet/edit-dialog";
import { ReportDialog } from "@/features/moderation/report-dialog";

/** 有計數或內容會因刪除而改變的查詢：刪除後重新取得。 */
const AFFECTED = new Set(["GetTweet", "BatchGetTweets", "ListReplies", "ListUserTweets", "GetHomeTimeline", "ListBookmarkedTweets"]);

/** 刪除、釘選後重新取得受影響的查詢。 */
function useInvalidateAffected() {
  const queryClient = useQueryClient();
  return () =>
    queryClient.invalidateQueries({
      predicate: (q) => q.queryKey[0] === "connect-query" && AFFECTED.has((q.queryKey[1] as { methodName?: string })?.methodName ?? ""),
    });
}

/** 貼文右上角的「更多」選單：自己的貼文可以編輯（30 分鐘內）、釘選、刪除；別人的貼文可以靜音、封鎖作者。需登入。 */
export function TweetMenu({ tweet, authorHandle, onDeleted }: { tweet: Tweet; authorHandle: string; onDeleted?: () => void }) {
  const viewer = useOptionalCurrentUser();
  if (!viewer) return null;
  return viewer.profile.userId === tweet.authorId ? (
    <OwnTweetMenu tweet={tweet} onDeleted={onDeleted} />
  ) : (
    <OthersTweetMenu tweetId={tweet.id} authorId={tweet.authorId} authorHandle={authorHandle} />
  );
}

function OwnTweetMenu({ tweet, onDeleted }: { tweet: Tweet; onDeleted?: () => void }) {
  const invalidate = useInvalidateAffected();
  const [confirming, setConfirming] = useState(false);
  const [editing, setEditing] = useState(false);
  const del = useMutation(TweetService.method.deleteTweet);
  const pin = useMutation(TweetService.method.pinTweet, { onSuccess: invalidate });
  const unpin = useMutation(TweetService.method.unpinTweet, { onSuccess: invalidate });

  const onConfirm = () =>
    del.mutate(
      { id: tweet.id },
      {
        // 已不存在也視為刪除成功（例如在另一個分頁刪過）
        onSettled: (_, err) => {
          if (err && ConnectError.from(err).code !== Code.NotFound) return;
          setConfirming(false);
          markDeleted(tweet.id);
          void invalidate();
          onDeleted?.();
        },
      },
    );

  return (
    <>
      <MoreMenu
        className="-my-1"
        items={[
          ...(canEdit(tweet) ? [{ label: "編輯", icon: Pencil, onSelect: () => setEditing(true) }] : []),
          tweet.pinned
            ? {
                label: "從個人檔案取消釘選",
                icon: PinOff,
                disabled: unpin.isPending,
                onSelect: () => unpin.mutate({ tweetId: tweet.id }),
              }
            : {
                label: "釘選到個人檔案",
                icon: Pin,
                disabled: pin.isPending,
                onSelect: () => pin.mutate({ tweetId: tweet.id }),
              },
          {
            label: "刪除",
            icon: Trash2,
            destructive: true,
            onSelect: () => {
              del.reset();
              setConfirming(true);
            },
          },
        ]}
      />
      {editing && <EditTweetDialog tweet={tweet} onClose={() => setEditing(false)} />}
      {confirming && (
        <div onClick={(e) => e.stopPropagation()}>
          <ConfirmDialog
            open
            title="要刪除貼文嗎？"
            description="刪除後無法復原，這則貼文會從你的個人檔案和追蹤你的人的時間軸中移除。"
            confirmLabel="刪除"
            destructive
            pending={del.isPending}
            error={del.isError && ConnectError.from(del.error).code !== Code.NotFound ? errorMessage(del.error) : undefined}
            onConfirm={onConfirm}
            onClose={() => setConfirming(false)}
          />
        </div>
      )}
    </>
  );
}

function OthersTweetMenu({ tweetId, authorId, authorHandle }: { tweetId: bigint; authorId: bigint; authorHandle: string }) {
  // 關係只在打開選單時才查詢，避免時間軸上每則貼文各打一次
  const [opened, setOpened] = useState(false);
  const rel = useRelationship(authorId, opened);
  const { run, pending, dialog } = useBlockMute(authorId, authorHandle);
  const [reporting, setReporting] = useState(false);
  const items = blockMuteItems(rel, authorHandle, run, pending);
  return (
    <div onClick={(e) => e.stopPropagation()}>
      <MoreMenu
        className="-my-1"
        onOpenChange={(o) => o && setOpened(true)}
        items={items && [...items, { label: "檢舉貼文", icon: Flag, onSelect: () => setReporting(true) }]}
      />
      {dialog}
      {reporting && <ReportDialog target={{ kind: "tweet", tweetId }} onClose={() => setReporting(false)} />}
    </div>
  );
}
