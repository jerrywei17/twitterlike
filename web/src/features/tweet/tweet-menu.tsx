"use client";

import { useMutation } from "@connectrpc/connect-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { useQueryClient } from "@tanstack/react-query";
import { MoreHorizontal, Trash2 } from "lucide-react";
import { useState } from "react";

import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorMessage } from "@/lib/api/errors";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { markDeleted } from "@/features/tweet/deleted";

/** 有計數或內容會因刪除而改變的查詢：刪除後重新取得。 */
const AFFECTED = new Set(["GetTweet", "BatchGetTweets", "ListReplies", "ListUserTweets", "GetHomeTimeline"]);

/** 貼文右上角的「更多」選單；目前只有自己的貼文能刪除，所以只對作者顯示。 */
export function TweetMenu({ tweet, onDeleted }: { tweet: Tweet; onDeleted?: () => void }) {
  const viewer = useOptionalCurrentUser();
  const queryClient = useQueryClient();
  const [menuOpen, setMenuOpen] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const del = useMutation(TweetService.method.deleteTweet);

  if (!viewer || viewer.profile.userId !== tweet.authorId) return null;

  const onConfirm = () =>
    del.mutate(
      { id: tweet.id },
      {
        // 已不存在也視為刪除成功（例如在另一個分頁刪過）
        onSettled: (_, err) => {
          if (err && ConnectError.from(err).code !== Code.NotFound) return;
          setConfirming(false);
          markDeleted(tweet.id);
          void queryClient.invalidateQueries({
            predicate: (q) =>
              q.queryKey[0] === "connect-query" && AFFECTED.has((q.queryKey[1] as { methodName?: string })?.methodName ?? ""),
          });
          onDeleted?.();
        },
      },
    );

  return (
    <div className="relative" onClick={(e) => e.stopPropagation()}>
      <button
        type="button"
        aria-label="更多"
        aria-haspopup="menu"
        aria-expanded={menuOpen}
        onClick={() => setMenuOpen((o) => !o)}
        className="-my-1 rounded-full p-1.5 text-muted-foreground hover:bg-muted hover:text-primary"
      >
        <MoreHorizontal className="size-icon-md" aria-hidden />
      </button>
      {menuOpen && (
        <>
          <div className="fixed inset-0 z-20" onClick={() => setMenuOpen(false)} aria-hidden />
          <div role="menu" className="absolute top-full right-0 z-30 mt-1 w-48 rounded-lg border bg-background p-1 shadow-popover">
            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setMenuOpen(false);
                del.reset();
                setConfirming(true);
              }}
              className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-body font-bold text-destructive hover:bg-muted"
            >
              <Trash2 className="size-icon-md" aria-hidden />
              刪除
            </button>
          </div>
        </>
      )}
      {confirming && (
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
      )}
    </div>
  );
}
