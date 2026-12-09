"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { Pin, Repeat2 } from "lucide-react";

import type { Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { fullTime, shortTime, tweetHref } from "@/features/tweet/format";
import { useIsDeleted } from "@/features/tweet/deleted";
import { useEdited } from "@/features/tweet/edited";
import { EditedLabel } from "@/features/tweet/edit-history";
import { TweetActions } from "@/features/tweet/tweet-actions";
import { TweetMenu } from "@/features/tweet/tweet-menu";
import { TweetMedia } from "@/features/tweet/tweet-media";
import { QuotedTweet } from "@/features/tweet/quoted-tweet";
import { TweetText } from "@/features/tweet/tweet-text";
import { TweetPoll } from "@/features/poll/tweet-poll";
import { ProtectedBadge } from "@/features/profile/protected-badge";

/**
 * 一則貼文。若 tweet 是轉推，顯示原文（retweetedTweet）與原作者，並在上方標示誰轉推的。
 * 點空白處進入單則貼文頁；時間是同一個連結（給鍵盤與螢幕閱讀器用）。
 * @param author tweet 本身的作者（轉推時為轉推者）
 * @param originalAuthor 轉推時原文的作者
 * @param quotedAuthor 呈現的貼文引用了別則貼文時，被引用貼文的作者（不給時自行查詢）
 * @param thread 討論串中還有下一則：頭像下方畫一條連接線，且不畫分隔線
 * @param pinned 在上方標示「已釘選」（個人頁最上方的釘選貼文）
 */
export function TweetCard({
  tweet,
  author,
  originalAuthor,
  quotedAuthor,
  thread = false,
  pinned = false,
}: {
  tweet: Tweet;
  author?: Profile;
  originalAuthor?: Profile;
  quotedAuthor?: Profile;
  thread?: boolean;
  pinned?: boolean;
}) {
  const router = useRouter();
  const isRetweet = tweet.retweetOfTweetId !== 0n;
  const shown = useEdited(isRetweet ? tweet.retweetedTweet : tweet);
  const shownAuthor = isRetweet ? originalAuthor : author;
  // 轉推列本身或原文被刪除時都不顯示
  const deleted = useIsDeleted(shown?.id);
  const rowDeleted = useIsDeleted(tweet.id);
  if (!shown || !shownAuthor || deleted || rowDeleted) return null;
  const href = tweetHref(shownAuthor.handle, shown.id);

  const onClick = (e: React.MouseEvent) => {
    // 點到連結、按鈕、影片，或正在選取文字時不跳頁。
    if ((e.target as HTMLElement).closest("a, button, video") || window.getSelection()?.toString()) return;
    if (e.metaKey || e.ctrlKey) window.open(href, "_blank", "noopener");
    else router.push(href);
  };

  return (
    <article
      onClick={onClick}
      className={cn(
        "cursor-pointer px-4 pt-3 transition-colors duration-(--duration-fast) hover:bg-muted/50",
        thread ? "pb-0" : "border-b pb-3",
      )}
    >
      {pinned && (
        <p className="mb-1 ml-8 flex items-center gap-1 text-caption font-bold text-muted-foreground">
          <Pin className="size-icon-sm" aria-hidden />
          已釘選
        </p>
      )}
      {isRetweet && author && (
        <p className="mb-1 ml-8 flex items-center gap-1 text-caption font-bold text-muted-foreground">
          <Repeat2 className="size-icon-sm" aria-hidden />
          <Link href={`/${author.handle}`} className="hover:underline">
            {author.displayName || author.handle} 已轉推
          </Link>
        </p>
      )}
      <div className="flex gap-3">
        <div className="flex shrink-0 flex-col items-center">
          <Link href={`/${shownAuthor.handle}`}>
            <Avatar src={shownAuthor.avatarUrl} name={shownAuthor.displayName || shownAuthor.handle} />
          </Link>
          {thread && <div className="mt-1 w-0.5 flex-1 bg-border" aria-hidden />}
        </div>
        <div className={cn("min-w-0 flex-1", thread && "pb-3")}>
          <header className="flex items-baseline gap-1 text-body">
            <Link href={`/${shownAuthor.handle}`} className="truncate text-body-strong hover:underline">
              {shownAuthor.displayName || shownAuthor.handle}
            </Link>
            <ProtectedBadge profile={shownAuthor} />
            <span className="truncate text-muted-foreground">@{shownAuthor.handle}</span>
            <span className="text-muted-foreground" aria-hidden>
              ·
            </span>
            <Link href={href} className="shrink-0 text-muted-foreground hover:underline">
              {/* 相對時間在 server 與瀏覽器算出的值可能不同 */}
              <time title={fullTime(shown.createTime)} suppressHydrationWarning>
                {shortTime(shown.createTime)}
              </time>
            </Link>
            <EditedLabel tweet={shown} />
            <div className="ml-auto self-start">
              <TweetMenu tweet={shown} authorHandle={shownAuthor.handle} />
            </div>
          </header>
          <TweetText text={shown.text} mentions={shown.mentions} hashtags={shown.hashtags} />
          <TweetMedia media={shown.media} />
          <TweetPoll tweet={shown} />
          {shown.quotedTweetId !== 0n && <QuotedTweet tweet={shown.quotedTweet} author={quotedAuthor} />}
          <TweetActions tweet={shown} author={shownAuthor} replyHref={href} />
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
