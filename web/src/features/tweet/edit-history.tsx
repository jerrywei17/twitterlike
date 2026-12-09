"use client";

import { useQuery } from "@connectrpc/connect-query";
import { useState } from "react";

import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorMessage } from "@/lib/api/errors";
import { Dialog } from "@/components/ui/dialog";
import { fullTime } from "@/features/tweet/format";
import { TweetMedia } from "@/features/tweet/tweet-media";

/** 編輯過的貼文顯示「已編輯」，點開列出所有版本。 */
export function EditedLabel({ tweet }: { tweet: Tweet }) {
  const [open, setOpen] = useState(false);
  if (tweet.editCount === 0) return null;
  return (
    <>
      <button
        type="button"
        className="shrink-0 text-muted-foreground hover:underline"
        title={`最後編輯於 ${fullTime(tweet.editTime)}`}
        onClick={() => setOpen(true)}
      >
        已編輯
      </button>
      {open && <EditHistoryDialog tweet={tweet} onClose={() => setOpen(false)} />}
    </>
  );
}

function EditHistoryDialog({ tweet, onClose }: { tweet: Tweet; onClose: () => void }) {
  // 每次開啟都重新取得：編輯後再打開要看到新的版本
  const versions = useQuery(TweetService.method.listTweetEdits, { tweetId: tweet.id }, { staleTime: 0 });
  return (
    <Dialog open title="編輯紀錄" onClose={onClose}>
      {versions.isPending ? (
        <p className="text-body text-muted-foreground">載入中…</p>
      ) : versions.isError ? (
        <p role="alert" className="text-body-sm text-destructive">
          {errorMessage(versions.error)}
        </p>
      ) : (
        <ol className="flex max-h-96 flex-col gap-3 overflow-y-auto" aria-label="貼文版本">
          {versions.data.versions.map((v, i) => (
            <li key={i} className="rounded-md border px-3 py-2">
              <p className="text-caption text-muted-foreground">
                {i === 0 ? "目前的版本" : i === versions.data.versions.length - 1 ? "原始版本" : "之前的版本"} · {fullTime(v.createTime)}
              </p>
              <p className="mt-1 text-body break-words whitespace-pre-wrap">{v.text || "（沒有文字）"}</p>
              {v.media.length > 0 && <TweetMedia media={v.media} className="mt-2" />}
            </li>
          ))}
        </ol>
      )}
    </Dialog>
  );
}
