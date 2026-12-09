"use client";

import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient, type InfiniteData } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";

import { GetHomeTimelineResponseSchema, TimelineItemSchema, type GetHomeTimelineResponse } from "@/gen/twitterlike/timeline/v1/timeline_pb";
import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage, isEmailNotVerified } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/input";
import { useCurrentUser } from "@/features/session/current-user";
import { MAX_TWEET_LENGTH, tweetLength } from "@/features/tweet/format";
import { AddImagesButton, AttachmentList, useAttachments } from "@/features/tweet/attachments";
import { QuotedTweet } from "@/features/tweet/quoted-tweet";
import { AddPollButton, emptyPoll, PollEditor, pollReady, type PollDraft } from "@/features/poll/poll-editor";

/** 首頁的發文框：發文後直接把新貼文放到首頁最上方。 */
export function HomeComposer() {
  return <Composer onPosted={useAddToHome()} />;
}

/**
 * 自己的貼文經 fan-out 非同步寫入首頁；發文後先直接放到（已載入的）首頁最上方。
 * @param quotedAuthor 引用時被引用貼文的作者
 */
export function useAddToHome() {
  const { profile } = useCurrentUser();
  const queryClient = useQueryClient();
  return (tweet: Tweet, quotedAuthor?: Profile) =>
    queryClient.setQueriesData<InfiniteData<GetHomeTimelineResponse>>({ predicate: (q) => isHomeTimelineKey(q.queryKey) }, (data) => {
      if (!data?.pages[0]) return data;
      const item = create(TimelineItemSchema, { tweet, author: profile, quotedTweetAuthor: quotedAuthor });
      const first = create(GetHomeTimelineResponseSchema, { ...data.pages[0], items: [item, ...data.pages[0].items] });
      return { ...data, pages: [first, ...data.pages.slice(1)] };
    });
}

/**
 * 發文框。給 inReplyToTweetId 時是回覆，給 quoteTweet 時是引用（下方顯示被引用的貼文）。
 * 需在 <CurrentUserProvider> 內且已登入。
 */
export function Composer({
  inReplyToTweetId = 0n,
  quoteTweet,
  quoteAuthor,
  placeholder = "有什麼新鮮事？",
  submitLabel = "發佈",
  onPosted,
  textareaId,
  autoFocus,
  className,
}: {
  textareaId?: string;
  inReplyToTweetId?: bigint;
  quoteTweet?: Tweet;
  quoteAuthor?: Profile;
  placeholder?: string;
  submitLabel?: string;
  onPosted?: (tweet: Tweet) => void;
  autoFocus?: boolean;
  className?: string;
}) {
  const { profile, account } = useCurrentUser();
  const [text, setText] = useState("");
  const attachments = useAttachments();
  // 投票與媒體不能同時附加
  const [poll, setPoll] = useState<PollDraft | null>(null);
  const create_ = useMutation(TweetService.method.createTweet, {
    onSuccess: (res) => {
      setText("");
      setPoll(null);
      attachments.reset();
      if (res.tweet) onPosted?.(res.tweet);
    },
  });

  const len = tweetLength(text);
  const over = len > MAX_TWEET_LENGTH;
  const hasContent = poll ? text.trim() !== "" && pollReady(poll) : text.trim() !== "" || attachments.items.length > 0;
  const canPost = hasContent && !over && !attachments.uploading && !attachments.failed && !create_.isPending;

  if (!account.emailVerified) {
    return (
      <div className="border-b px-4 py-3 text-body-sm text-muted-foreground">
        驗證 email 後就可以{inReplyToTweetId ? "回覆" : quoteTweet ? "引用" : "發文"}。
        <Link href="/verify-email" className="ml-1 text-link hover:underline">
          前往驗證
        </Link>
      </div>
    );
  }

  return (
    <form
      className={cn("flex gap-3 border-b px-4 py-3", className)}
      onSubmit={(e) => {
        e.preventDefault();
        if (!canPost) return;
        const media = attachments.items.map((a) => ({ mediaId: a.mediaId!, altText: a.alt }));
        create_.mutate({
          text,
          inReplyToTweetId,
          media,
          quoteTweetId: quoteTweet?.id ?? 0n,
          poll: poll ? { options: poll.options.map((o) => o.trim()), durationMinutes: poll.durationMinutes } : undefined,
        });
      }}
    >
      <Avatar src={profile.avatarUrl} name={profile.displayName || profile.handle} />
      <div className="flex flex-1 flex-col gap-2">
        <textarea
          id={textareaId}
          aria-label={inReplyToTweetId ? "回覆內容" : quoteTweet ? "引用內容" : "貼文內容"}
          placeholder={placeholder}
          autoFocus={autoFocus}
          rows={2}
          value={text}
          onChange={(e) => setText(e.target.value)}
          className="field-sizing-content min-h-12 w-full resize-none bg-transparent py-2 text-body-lg placeholder:text-muted-foreground focus-visible:outline-none"
        />
        <AttachmentList attachments={attachments} disabled={create_.isPending} />
        {poll && <PollEditor poll={poll} onChange={setPoll} onRemove={() => setPoll(null)} disabled={create_.isPending} />}
        {quoteTweet && <QuotedTweet tweet={quoteTweet} author={quoteAuthor} static className="mt-0" />}
        {attachments.notice && <FormError>{attachments.notice}</FormError>}
        {attachments.failed && <FormError>有檔案上傳失敗，請移除後再試一次。</FormError>}
        {create_.isError && !isEmailNotVerified(create_.error) && (
          <FormError>
            {createErrorMessage(create_.error, { target: inReplyToTweetId !== 0n || !!quoteTweet, hasMedia: attachments.items.length > 0 })}
          </FormError>
        )}
        <div className="flex items-center gap-3 border-t pt-2">
          <AddImagesButton attachments={attachments} disabled={create_.isPending || !!poll} />
          <AddPollButton onClick={() => setPoll(emptyPoll())} disabled={create_.isPending || !!poll || attachments.items.length > 0} />
          <span className="flex-1" />
          {len > 0 && (
            <span className={cn("text-caption tabular-nums", over ? "text-destructive" : "text-muted-foreground")}>
              {MAX_TWEET_LENGTH - len}
            </span>
          )}
          <Button type="submit" size="sm" disabled={!canPost}>
            {submitLabel}
          </Button>
        </div>
      </div>
    </form>
  );
}

/** @param ctx target：正在回覆或引用貼文；hasMedia：有附加媒體 */
function createErrorMessage(err: unknown, ctx: { target: boolean; hasMedia: boolean }): string {
  const e = ConnectError.from(err);
  if (e.code === Code.PermissionDenied) return "你無法回覆或引用這則貼文。";
  // 圖片已用在別的貼文、上傳太久或已被清除
  if (e.code === Code.FailedPrecondition) return "附加的檔案已失效，請移除後重新加入。";
  if (e.code === Code.NotFound) {
    if (!ctx.target) return "附加的檔案已失效，請移除後重新加入。";
    return ctx.hasMedia ? "附加的檔案已失效，或這則貼文已刪除。" : "這則貼文已刪除。";
  }
  return errorMessage(e);
}

export function isHomeTimelineKey(key: readonly unknown[]): boolean {
  const k = key[1] as { serviceName?: string; methodName?: string; cardinality?: string } | undefined;
  return key[0] === "connect-query" && k?.methodName === "GetHomeTimeline" && k.cardinality === "infinite";
}
