"use client";

import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { Check } from "lucide-react";
import { useEffect, useState } from "react";

import { markPoll, newerPoll, useLatestPoll } from "@/features/poll/latest";

import { PollSchema, TweetService, type Poll, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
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

/** 是否已結束：伺服器標示結束，或結束時間已過（頁面還沒重新取得）。 */
export function pollEnded(poll: Poll, now = Date.now()): boolean {
  return poll.closed || !poll.endTime || timestampDate(poll.endTime).getTime() <= now;
}

/** 下一次要重新計算的毫秒數（結束時，或剩餘時間的文字可能改變時，最多 1 分鐘）；已結束時為 null。 */
export function pollNextTick(poll: Poll, now = Date.now()): number | null {
  if (pollEnded(poll, now)) return null;
  const ms = timestampDate(poll.endTime!).getTime() - now;
  return Math.min(ms, ms % 60_000 || 60_000);
}

/** 目前時間：在結束時與剩餘時間的文字改變時更新。 */
function usePollNow(poll: Poll): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const ms = pollNextTick(poll, now);
    if (ms === null) return;
    const t = setTimeout(() => setNow(Date.now()), ms);
    return () => clearTimeout(t);
  }, [poll, now]);
  return now;
}

/**
 * 貼文的投票：可以投票時顯示選項按鈕；投過、作者本人或已結束時顯示各選項的比例。
 * 投票結果與重新取得的狀態記在 latest.ts，同一則貼文的其他卡片也跟著更新。
 * 結束時間一到就不再顯示投票按鈕；結果原本隱藏時重新取得貼文以顯示結果。
 */
export function TweetPoll({ tweet }: { tweet: Tweet }) {
  const viewer = useOptionalCurrentUser();
  const vote = useMutation(TweetService.method.votePoll, { onSuccess: (res) => res.poll && markPoll(tweet.id, res.poll) });
  const original = useLatestPoll(tweet.id, tweet.poll);
  const now = usePollNow(original ?? EMPTY);
  const ended = !!original && pollEnded(original, now);
  // 時間到了但手上的資料是結束前的：結果隱藏時重新取得（伺服器結束後才公開結果）
  const refetch = useQuery(
    TweetService.method.getTweet,
    { id: tweet.id },
    {
      enabled: ended && !original?.closed && !!original?.resultsHidden,
      // 伺服器的時鐘可能稍慢：還沒標示結束就再取一次
      refetchInterval: (q) => (q.state.data?.tweet?.poll?.closed === false ? 2_000 : false),
    },
  );
  const refetched = ended && !original?.closed ? refetch.data?.tweet?.poll : undefined;
  useEffect(() => {
    if (refetched) markPoll(tweet.id, refetched);
  }, [refetched, tweet.id]);
  const poll = refetched && original ? newerPoll(original, refetched) : original;
  if (!poll) return null;

  const isAuthor = viewer?.profile.userId === tweet.authorId;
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
        {num.format(total)} 票 · {pollTimeLeft(poll, now)}
      </p>
    </div>
  );
}

const EMPTY = create(PollSchema);
