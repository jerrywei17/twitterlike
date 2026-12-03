"use client";

import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useMutation } from "@connectrpc/connect-query";
import { Check } from "lucide-react";
import { useState } from "react";

import { TweetService, type Poll, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { useOptionalCurrentUser } from "@/features/session/current-user";

const num = new Intl.NumberFormat("zh-Hant");

/** 剩餘時間（「剩下 3 天」）；已結束時為「已結束」。 */
export function pollTimeLeft(poll: Poll, now = Date.now()): string {
  if (poll.closed || !poll.endTime) return "已結束";
  const ms = timestampDate(poll.endTime).getTime() - now;
  if (ms <= 0) return "已結束";
  const min = Math.ceil(ms / 60_000);
  if (min < 60) return `剩下 ${min} 分鐘`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `剩下 ${hr} 小時`;
  return `剩下 ${Math.floor(hr / 24)} 天`;
}

/**
 * 貼文的投票：可以投票時顯示選項按鈕；投過、作者本人或已結束時顯示各選項的比例。
 * 投票結果放在元件狀態（同一則貼文在其他地方要重新取得才會更新）。
 */
export function TweetPoll({ tweet }: { tweet: Tweet }) {
  const viewer = useOptionalCurrentUser();
  const [updated, setUpdated] = useState<Poll | null>(null);
  const vote = useMutation(TweetService.method.votePoll, { onSuccess: (res) => res.poll && setUpdated(res.poll) });
  const poll = updated ?? tweet.poll;
  if (!poll) return null;

  const isAuthor = viewer?.profile.userId === tweet.authorId;
  // 結束時間剛過但頁面還沒重新取得時，送出會得到 POLL_CLOSED 並顯示訊息
  const ended = poll.closed;
  const canVote = !!viewer && !isAuthor && poll.votedOption === 0 && !ended && viewer.account.emailVerified;
  const total = Number(poll.totalVotes);
  const showResults = !poll.resultsHidden && !canVote;
  const top = Math.max(...poll.options.map((o) => Number(o.voteCount)));

  return (
    <div className="mt-3 flex flex-col gap-2" role="group" aria-label="投票">
      {poll.options.map((o, i) => {
        const n = Number(o.voteCount);
        const pct = total > 0 ? Math.round((n / total) * 100) : 0;
        const mine = poll.votedOption === i + 1;
        return canVote ? (
          <button
            key={i}
            type="button"
            disabled={vote.isPending}
            onClick={() => vote.mutate({ tweetId: tweet.id, option: i + 1 })}
            className="rounded-full border border-primary px-4 py-1.5 text-body-strong text-primary hover:bg-primary/10 disabled:opacity-50"
          >
            {o.label}
          </button>
        ) : (
          <div
            key={i}
            className="relative overflow-hidden rounded-md px-3 py-1.5"
            aria-label={showResults ? `${o.label}：${pct}%` : o.label}
          >
            {showResults && (
              <div
                aria-hidden
                className={cn("absolute inset-y-0 left-0 rounded-md", n === top && n > 0 ? "bg-primary/30" : "bg-muted")}
                // 寬度是資料（比例），不是設計值
                style={{ width: `${pct}%` }}
              />
            )}
            <div className="relative flex items-center justify-between gap-3 text-body">
              <span className={cn("flex min-w-0 items-center gap-1", n === top && n > 0 && "font-bold")}>
                <span className="truncate">{o.label}</span>
                {mine && <Check className="size-icon-sm shrink-0" aria-label="你的選擇" />}
              </span>
              {showResults && <span className="shrink-0 tabular-nums">{pct}%</span>}
            </div>
          </div>
        );
      })}
      {vote.isError && (
        <p role="alert" className="text-body-sm text-destructive">
          {errorMessage(vote.error)}
        </p>
      )}
      <p className="text-body-sm text-muted-foreground">
        {num.format(total)} 票 · {pollTimeLeft(poll)}
      </p>
    </div>
  );
}
