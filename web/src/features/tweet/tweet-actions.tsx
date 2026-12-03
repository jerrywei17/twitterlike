"use client";

import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { Bookmark, Heart, MessageCircle, PenLine, Repeat2 } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useState } from "react";

import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { MoreMenu } from "@/components/ui/menu";
import { Composer, useAddToHome } from "@/features/timeline/composer";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { count, tweetHref } from "@/features/tweet/format";

/**
 * 回覆、轉推（選單：轉推／引用）、按讚、書籤。按讚、轉推與書籤採樂觀更新：先改畫面，失敗再還原。
 * 傳入的 tweet 必須是原文（對轉推按讚，後端也會改為原文）。
 * @param author tweet 的作者（引用對話框中的預覽用；不給時自行查詢）
 * @param replyHref 回覆按鈕前往的頁面（單則貼文頁）；不給時點回覆呼叫 onReply。
 */
export function TweetActions({
  tweet,
  author,
  replyHref,
  onReply,
}: {
  tweet: Tweet;
  author?: Profile;
  replyHref?: string;
  onReply?: () => void;
}) {
  const [quoting, setQuoting] = useState(false);
  const viewer = useOptionalCurrentUser();
  const signedIn = viewer !== null;
  // 受保護帳號的貼文不能轉推或引用（作者本人除外）
  const locked = !!author?.protected && author.userId !== viewer?.profile.userId;
  const router = useRouter();
  const pathname = usePathname();
  const toLogin = () => router.push(`/login?next=${encodeURIComponent(pathname)}`);
  const like = useToggle(tweet.liked, tweet.likeCount);
  const retweet = useToggle(tweet.retweeted, tweet.retweetCount);
  const bookmark = useToggle(tweet.bookmarked, 0n);
  const queryClient = useQueryClient();
  // 書籤頁下次顯示時重新取得（移除的書籤消失、新加入的出現）
  const bookmarkDone = {
    onError: bookmark.revert,
    onSuccess: () =>
      queryClient.invalidateQueries({
        predicate: (q) =>
          q.queryKey[0] === "connect-query" && (q.queryKey[1] as { methodName?: string })?.methodName === "ListBookmarkedTweets",
      }),
  };

  const likeMut = useMutation(TweetService.method.likeTweet, { onError: like.revert });
  const unlikeMut = useMutation(TweetService.method.unlikeTweet, { onError: like.revert });
  const rtMut = useMutation(TweetService.method.retweet, { onError: retweet.revert });
  const unrtMut = useMutation(TweetService.method.unretweet, { onError: retweet.revert });
  const bmMut = useMutation(TweetService.method.bookmarkTweet, bookmarkDone);
  const unbmMut = useMutation(TweetService.method.unbookmarkTweet, bookmarkDone);

  const onLike = () => {
    if (!signedIn) return toLogin();
    const next = like.toggle();
    (next ? likeMut : unlikeMut).mutate({ tweetId: tweet.id });
  };
  const onBookmark = () => {
    if (!signedIn) return toLogin();
    const next = bookmark.toggle();
    (next ? bmMut : unbmMut).mutate({ tweetId: tweet.id });
  };
  const onRetweet = () => {
    const next = retweet.toggle();
    (next ? rtMut : unrtMut).mutate({ tweetId: tweet.id });
  };

  return (
    <div className="mt-1 -ml-2 flex max-w-md justify-between text-muted-foreground" onClick={(e) => e.stopPropagation()}>
      <ActionButton
        label="回覆"
        icon={<MessageCircle className="size-icon-md" />}
        count={tweet.replyCount}
        href={replyHref}
        onClick={onReply}
      />
      {locked ? (
        <span
          role="img"
          aria-label="受保護的貼文無法轉推"
          title="受保護的貼文無法轉推"
          className={cn(actionClass, "cursor-not-allowed opacity-50 hover:bg-transparent")}
        >
          <Repeat2 className="size-icon-md" aria-hidden />
          <span className="min-w-4 tabular-nums">{count(retweet.count)}</span>
        </span>
      ) : signedIn ? (
        <MoreMenu
          label={retweet.on ? "已轉推，更多轉推選項" : "轉推或引用"}
          align="start"
          className={cn(actionClass, "hover:text-current", retweet.on && "text-retweet")}
          items={[
            { label: retweet.on ? "取消轉推" : "轉推", icon: Repeat2, onSelect: onRetweet },
            { label: "引用", icon: PenLine, onSelect: () => setQuoting(true) },
          ]}
        >
          <Repeat2 className="size-icon-md" aria-hidden />
          <span className="min-w-4 tabular-nums">{count(retweet.count)}</span>
        </MoreMenu>
      ) : (
        <ActionButton label="轉推" icon={<Repeat2 className="size-icon-md" />} count={retweet.count} onClick={toLogin} />
      )}
      {quoting && <QuoteDialog tweet={tweet} author={author} onClose={() => setQuoting(false)} />}
      <ActionButton
        label={like.on ? "取消喜歡" : "喜歡"}
        icon={<Heart className={cn("size-icon-md", like.on && "fill-current")} />}
        count={like.count}
        active={like.on}
        activeClass="text-like"
        onClick={onLike}
      />
      <ActionButton
        label={bookmark.on ? "移除書籤" : "加入書籤"}
        icon={<Bookmark className={cn("size-icon-md", bookmark.on && "fill-current")} />}
        active={bookmark.on}
        activeClass="text-primary"
        onClick={onBookmark}
      />
    </div>
  );
}

const actionClass =
  "group flex items-center gap-1 rounded-full p-2 text-caption text-muted-foreground transition-colors duration-(--duration-fast) hover:bg-muted";

/** 引用貼文：對話框中的發文框；發佈後顯示連到新貼文的連結。 */
function QuoteDialog({ tweet, author, onClose }: { tweet: Tweet; author?: Profile; onClose: () => void }) {
  const addToHome = useAddToHome();
  const me = useOptionalCurrentUser();
  const [posted, setPosted] = useState<Tweet | null>(null);
  return (
    <Dialog open title={posted ? "已發佈" : "引用貼文"} onClose={onClose} className="w-[36rem]">
      {posted ? (
        <div role="status" className="flex flex-col gap-4">
          <p className="text-body">你的引用已發佈。</p>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" size="sm" onClick={onClose} autoFocus>
              關閉
            </Button>
            {me && (
              <Link href={tweetHref(me.profile.handle, posted.id)} onClick={onClose}>
                <Button size="sm">查看</Button>
              </Link>
            )}
          </div>
        </div>
      ) : (
        <Composer
          quoteTweet={tweet}
          quoteAuthor={author}
          placeholder="加上你的看法"
          autoFocus
          className="border-b-0 p-0"
          onPosted={(t) => {
            addToHome(t, author);
            setPosted(t);
          }}
        />
      )}
    </Dialog>
  );
}

function ActionButton(props: {
  label: string;
  icon: React.ReactNode;
  /** 不給時不顯示計數（書籤只有自己看得到，沒有計數）。 */
  count?: bigint;
  active?: boolean;
  activeClass?: string;
  href?: string;
  onClick?: () => void;
}) {
  const className = cn(actionClass, props.active && props.activeClass);
  const content = (
    <>
      {props.icon}
      {props.count !== undefined && <span className="min-w-4 tabular-nums">{count(props.count)}</span>}
    </>
  );
  if (props.href) {
    return (
      <Link href={props.href} aria-label={props.label} className={className}>
        {content}
      </Link>
    );
  }
  return (
    <button
      type="button"
      aria-label={props.label}
      aria-pressed={props.activeClass ? !!props.active : undefined}
      onClick={props.onClick}
      className={className}
    >
      {content}
    </button>
  );
}

/** 開關狀態加計數的樂觀更新；props 變動（重新取得資料）時以伺服器的值為準。 */
function useToggle(serverOn: boolean, serverCount: bigint) {
  const [state, setState] = useState({ on: serverOn, count: serverCount, base: [serverOn, serverCount] as const });
  if (state.base[0] !== serverOn || state.base[1] !== serverCount) {
    setState({ on: serverOn, count: serverCount, base: [serverOn, serverCount] });
  }
  return {
    on: state.on,
    count: state.count,
    toggle(): boolean {
      const next = !state.on;
      setState((s) => ({ ...s, on: next, count: s.count + (next ? 1n : -1n) }));
      return next;
    },
    revert() {
      setState((s) => ({ ...s, on: !s.on, count: s.count + (s.on ? -1n : 1n) }));
    },
  };
}
