"use client";

import { useMutation } from "@connectrpc/connect-query";
import { Heart, MessageCircle, Repeat2 } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useState } from "react";

import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { cn } from "@/lib/cn";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { count } from "@/features/tweet/format";

/**
 * 回覆、轉推、按讚。按讚與轉推採樂觀更新：先改畫面，失敗再還原。
 * 傳入的 tweet 必須是原文（對轉推按讚，後端也會改為原文）。
 * @param replyHref 回覆按鈕前往的頁面（單則貼文頁）；不給時點回覆呼叫 onReply。
 */
export function TweetActions({ tweet, replyHref, onReply }: { tweet: Tweet; replyHref?: string; onReply?: () => void }) {
  const signedIn = useOptionalCurrentUser() !== null;
  const router = useRouter();
  const pathname = usePathname();
  const toLogin = () => router.push(`/login?next=${encodeURIComponent(pathname)}`);
  const like = useToggle(tweet.liked, tweet.likeCount);
  const retweet = useToggle(tweet.retweeted, tweet.retweetCount);

  const likeMut = useMutation(TweetService.method.likeTweet, { onError: like.revert });
  const unlikeMut = useMutation(TweetService.method.unlikeTweet, { onError: like.revert });
  const rtMut = useMutation(TweetService.method.retweet, { onError: retweet.revert });
  const unrtMut = useMutation(TweetService.method.unretweet, { onError: retweet.revert });

  const onLike = () => {
    if (!signedIn) return toLogin();
    const next = like.toggle();
    (next ? likeMut : unlikeMut).mutate({ tweetId: tweet.id });
  };
  const onRetweet = () => {
    if (!signedIn) return toLogin();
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
      <ActionButton
        label={retweet.on ? "取消轉推" : "轉推"}
        icon={<Repeat2 className="size-icon-md" />}
        count={retweet.count}
        active={retweet.on}
        activeClass="text-retweet"
        onClick={onRetweet}
      />
      <ActionButton
        label={like.on ? "取消喜歡" : "喜歡"}
        icon={<Heart className={cn("size-icon-md", like.on && "fill-current")} />}
        count={like.count}
        active={like.on}
        activeClass="text-like"
        onClick={onLike}
      />
    </div>
  );
}

function ActionButton(props: {
  label: string;
  icon: React.ReactNode;
  count: bigint;
  active?: boolean;
  activeClass?: string;
  href?: string;
  onClick?: () => void;
}) {
  const className = cn(
    "group flex items-center gap-1 rounded-full p-2 text-caption transition-colors duration-(--duration-fast) hover:bg-muted",
    props.active && props.activeClass,
  );
  const content = (
    <>
      {props.icon}
      <span className="min-w-4 tabular-nums">{count(props.count)}</span>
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
