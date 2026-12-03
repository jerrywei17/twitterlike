import Link from "next/link";
import { Repeat2 } from "lucide-react";

import type { Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { Avatar } from "@/components/ui/avatar";
import { fullTime, shortTime } from "@/features/tweet/format";
import { TweetActions } from "@/features/tweet/tweet-actions";
import { TweetText } from "@/features/tweet/tweet-text";

/**
 * 一則貼文。若 tweet 是轉推，顯示原文（retweetedTweet）與原作者，並在上方標示誰轉推的。
 * @param author tweet 本身的作者（轉推時為轉推者）
 * @param originalAuthor 轉推時原文的作者
 */
export function TweetCard({ tweet, author, originalAuthor }: { tweet: Tweet; author?: Profile; originalAuthor?: Profile }) {
  const isRetweet = tweet.retweetOfTweetId !== 0n;
  const shown = isRetweet ? tweet.retweetedTweet : tweet;
  const shownAuthor = isRetweet ? originalAuthor : author;
  if (!shown || !shownAuthor) return null;

  return (
    <article className="border-b px-4 py-3 transition-colors duration-(--duration-fast) hover:bg-muted/50">
      {isRetweet && author && (
        <p className="mb-1 ml-8 flex items-center gap-1 text-caption font-bold text-muted-foreground">
          <Repeat2 className="size-icon-sm" aria-hidden />
          <Link href={`/${author.handle}`} className="hover:underline">
            {author.displayName || author.handle} 已轉推
          </Link>
        </p>
      )}
      <div className="flex gap-3">
        <Link href={`/${shownAuthor.handle}`} className="shrink-0">
          <Avatar src={shownAuthor.avatarUrl} name={shownAuthor.displayName || shownAuthor.handle} />
        </Link>
        <div className="min-w-0 flex-1">
          <header className="flex items-baseline gap-1 text-body">
            <Link href={`/${shownAuthor.handle}`} className="truncate text-body-strong hover:underline">
              {shownAuthor.displayName || shownAuthor.handle}
            </Link>
            <span className="truncate text-muted-foreground">@{shownAuthor.handle}</span>
            <span className="text-muted-foreground" aria-hidden>
              ·
            </span>
            {/* 相對時間在 server 與瀏覽器算出的值可能不同 */}
            <time className="shrink-0 text-muted-foreground" title={fullTime(shown.createTime)} suppressHydrationWarning>
              {shortTime(shown.createTime)}
            </time>
          </header>
          <TweetText text={shown.text} mentions={shown.mentions} />
          <TweetActions tweet={shown} />
        </div>
      </div>
    </article>
  );
}

export function TweetSkeleton() {
  return (
    <div className="flex gap-3 border-b px-4 py-3" aria-hidden>
      <div className="size-avatar-md shrink-0 animate-pulse rounded-full bg-muted" />
      <div className="flex flex-1 flex-col gap-2 py-1">
        <div className="h-3 w-1/3 animate-pulse rounded-sm bg-muted" />
        <div className="h-3 w-full animate-pulse rounded-sm bg-muted" />
        <div className="h-3 w-2/3 animate-pulse rounded-sm bg-muted" />
      </div>
    </div>
  );
}
