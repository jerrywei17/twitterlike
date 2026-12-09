"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";

import type { Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { fullTime, shortTime, tweetHref } from "@/features/tweet/format";
import { TweetMedia } from "@/features/tweet/tweet-media";
import { TweetText } from "@/features/tweet/tweet-text";
import { pollTimeLeft } from "@/features/poll/tweet-poll";
import { useLatestPoll } from "@/features/poll/latest";
import { useAuthors } from "@/features/tweet/use-authors";

/**
 * 嵌在貼文中被引用的貼文。tweet 為空（已刪除、或與讀者有封鎖關係）時顯示無法顯示。
 * 作者沒有一起傳入時自行查詢。點擊進入被引用貼文的單則頁；static 時不可點（例如發文框中的預覽）。
 */
export function QuotedTweet({
  tweet,
  author: given,
  static: isStatic = false,
  className,
}: {
  tweet?: Tweet;
  author?: Profile;
  static?: boolean;
  className?: string;
}) {
  const router = useRouter();
  const authors = useAuthors(given ? [given] : [], tweet ? [tweet.authorId] : []);
  const poll = useLatestPoll(tweet?.id ?? 0n, tweet?.poll);
  const box = cn("mt-3 block rounded-xl border", className);
  if (!tweet) return <p className={cn(box, "px-3 py-3 text-body-sm text-muted-foreground")}>無法顯示這則貼文。</p>;
  const author = authors.get(tweet.authorId);
  if (!author) return <div className={cn(box, "h-20 animate-pulse bg-muted")} aria-busy aria-label="載入中" />;
  const name = author.displayName || author.handle;
  const href = tweetHref(author.handle, tweet.id);

  return (
    <div
      role="group"
      aria-label={`引用的貼文：${name}`}
      onClick={(e) => {
        e.stopPropagation(); // 不觸發外層貼文卡片
        if (isStatic || (e.target as HTMLElement).closest("a, button, video") || window.getSelection()?.toString()) return;
        router.push(href);
      }}
      className={cn(box, "overflow-hidden", !isStatic && "cursor-pointer hover:bg-muted/50")}
    >
      <div className="px-3 pt-2.5">
        <header className="flex items-center gap-1 text-body">
          <Avatar src={author.avatarUrl} name={name} size="sm" />
          <span className="ml-1 truncate text-body-strong">{name}</span>
          <span className="truncate text-muted-foreground">@{author.handle}</span>
          <span className="text-muted-foreground" aria-hidden>
            ·
          </span>
          {/* 鍵盤與螢幕閱讀器以時間連結進入 */}
          <Link href={href} className="shrink-0 text-muted-foreground hover:underline" tabIndex={isStatic ? -1 : undefined}>
            <time title={fullTime(tweet.createTime)} suppressHydrationWarning>
              {shortTime(tweet.createTime)}
            </time>
          </Link>
        </header>
        <TweetText text={tweet.text} mentions={tweet.mentions} hashtags={tweet.hashtags} className="mt-1 line-clamp-6" />
        {poll && (
          <p className="mt-1 text-body-sm text-muted-foreground">
            投票 · {poll.totalVotes.toString()} 票 · {pollTimeLeft(poll)}
          </p>
        )}
      </div>
      <TweetMedia media={tweet.media} className="mt-2 rounded-none border-x-0 border-b-0" />
      {tweet.media.length === 0 && <div className="h-2.5" />}
    </div>
  );
}
