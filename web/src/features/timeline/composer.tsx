"use client";

import { create } from "@bufbuild/protobuf";
import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient, type InfiniteData } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";

import { GetHomeTimelineResponseSchema, TimelineItemSchema, type GetHomeTimelineResponse } from "@/gen/twitterlike/timeline/v1/timeline_pb";
import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorMessage, isEmailNotVerified } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/input";
import { useCurrentUser } from "@/features/session/current-user";
import { MAX_TWEET_LENGTH, tweetLength } from "@/features/tweet/format";

/** 首頁的發文框：發文後直接把新貼文放到首頁最上方。 */
export function HomeComposer() {
  const { profile } = useCurrentUser();
  const queryClient = useQueryClient();
  return (
    <Composer
      onPosted={(tweet) => {
        // 自己的貼文經 fan-out 非同步寫入首頁，先直接放到首頁最上方。
        queryClient.setQueriesData<InfiniteData<GetHomeTimelineResponse>>({ predicate: (q) => isHomeTimelineKey(q.queryKey) }, (data) => {
          if (!data?.pages[0]) return data;
          const item = create(TimelineItemSchema, { tweet, author: profile });
          const first = create(GetHomeTimelineResponseSchema, { ...data.pages[0], items: [item, ...data.pages[0].items] });
          return { ...data, pages: [first, ...data.pages.slice(1)] };
        });
      }}
    />
  );
}

/**
 * 發文框。給 inReplyToTweetId 時是回覆。
 * 需在 <CurrentUserProvider> 內且已登入。
 */
export function Composer({
  inReplyToTweetId = 0n,
  placeholder = "有什麼新鮮事？",
  submitLabel = "發佈",
  onPosted,
  textareaId,
}: {
  textareaId?: string;
  inReplyToTweetId?: bigint;
  placeholder?: string;
  submitLabel?: string;
  onPosted?: (tweet: Tweet) => void;
}) {
  const { profile, account } = useCurrentUser();
  const [text, setText] = useState("");
  const create_ = useMutation(TweetService.method.createTweet, {
    onSuccess: (res) => {
      setText("");
      if (res.tweet) onPosted?.(res.tweet);
    },
  });

  const len = tweetLength(text);
  const over = len > MAX_TWEET_LENGTH;
  const canPost = text.trim() !== "" && !over && !create_.isPending;

  if (!account.emailVerified) {
    return (
      <div className="border-b px-4 py-3 text-body-sm text-muted-foreground">
        驗證 email 後就可以{inReplyToTweetId ? "回覆" : "發文"}。
        <Link href="/verify-email" className="ml-1 text-link hover:underline">
          前往驗證
        </Link>
      </div>
    );
  }

  return (
    <form
      className="flex gap-3 border-b px-4 py-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (canPost) create_.mutate({ text, inReplyToTweetId });
      }}
    >
      <Avatar src={profile.avatarUrl} name={profile.displayName || profile.handle} />
      <div className="flex flex-1 flex-col gap-2">
        <textarea
          id={textareaId}
          aria-label={inReplyToTweetId ? "回覆內容" : "貼文內容"}
          placeholder={placeholder}
          rows={2}
          value={text}
          onChange={(e) => setText(e.target.value)}
          className="field-sizing-content min-h-12 w-full resize-none bg-transparent py-2 text-body-lg placeholder:text-muted-foreground focus-visible:outline-none"
        />
        {create_.isError && !isEmailNotVerified(create_.error) && <FormError>{errorMessage(create_.error)}</FormError>}
        <div className="flex items-center justify-end gap-3 border-t pt-2">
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

function isHomeTimelineKey(key: readonly unknown[]): boolean {
  const k = key[1] as { serviceName?: string; methodName?: string; cardinality?: string } | undefined;
  return key[0] === "connect-query" && k?.methodName === "GetHomeTimeline" && k.cardinality === "infinite";
}
