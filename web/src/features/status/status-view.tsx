"use client";

import { create } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import { useInfiniteQuery, useQuery, useTransport } from "@connectrpc/connect-query";
import { useQuery as useTanstackQuery } from "@tanstack/react-query";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useMemo, useState } from "react";

import { BatchGetTweetsResponseSchema, GetTweetResponseSchema, TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { useViewerRefetch } from "@/features/session/use-viewer-refetch";
import { fetchAncestors, MAX_ANCESTORS, type AncestorStop } from "@/features/status/ancestors";
import type { StatusPageData } from "@/features/status/data";
import { REPLIES_PAGE_SIZE, REPLY_TEXTAREA_ID } from "@/features/status/shared";
import { Composer } from "@/features/timeline/composer";
import { LoadMore } from "@/components/load-more";
import { fullTime, tweetHref } from "@/features/tweet/format";
import { useIsDeleted } from "@/features/tweet/deleted";
import { TweetActions } from "@/features/tweet/tweet-actions";
import { TweetMenu } from "@/features/tweet/tweet-menu";
import { useEdited } from "@/features/tweet/edited";
import { EditedLabel } from "@/features/tweet/edit-history";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";
import { TweetMedia } from "@/features/tweet/tweet-media";
import { QuotedTweet } from "@/features/tweet/quoted-tweet";
import { TweetText } from "@/features/tweet/tweet-text";
import { TweetPoll } from "@/features/poll/tweet-poll";
import { useAuthors } from "@/features/tweet/use-authors";

/**
 * 單則貼文頁：上方是被回覆的貼文鏈，中間是貼文本身（放大顯示），下方是回覆框與回覆（最早在前）。
 * 資料由 SSR 匿名取得；已登入時在瀏覽器以自己的身分重新取得，補上 liked／retweeted。
 */
export function StatusView({ initial }: { initial: StatusPageData }) {
  const id = initial.tweet.id;
  const viewer = useOptionalCurrentUser();

  const main = useQuery(TweetService.method.getTweet, { id }, { initialData: create(GetTweetResponseSchema, { tweet: initial.tweet }) });
  const ancestorIds = initial.ancestors.map((t) => t.id);
  const ancestors = useQuery(
    TweetService.method.batchGetTweets,
    { ids: ancestorIds },
    { initialData: create(BatchGetTweetsResponseSchema, { tweets: initial.ancestors }), enabled: ancestorIds.length > 0 },
  );
  const replies = useInfiniteQuery(
    TweetService.method.listReplies,
    { tweetId: id, pageSize: REPLIES_PAGE_SIZE, pageToken: "" },
    {
      pageParamKey: "pageToken",
      getNextPageParam: (last) => last.nextPageToken || undefined,
      initialData: { pages: [initial.replies], pageParams: [""] },
    },
  );
  // SSR（匿名）停在受保護的貼文：以觀看者身分接著往上找（追蹤者看得到）
  const transport = useTransport();
  const hiddenFrom = initial.ancestorStop.kind === "hidden" ? initial.ancestorStop.id : 0n;
  const above = useTanstackQuery({
    queryKey: ["status-ancestors", String(hiddenFrom), String(viewer?.profile.userId ?? 0n)],
    queryFn: () => {
      const client = createClient(TweetService, transport);
      return fetchAncestors((id) => client.getTweet({ id }).then((r) => r.tweet), hiddenFrom, MAX_ANCESTORS - initial.ancestors.length);
    },
    enabled: hiddenFrom !== 0n && !!viewer,
  });
  const aboveTweets = above.data?.tweets ?? [];
  const stop = above.data?.stop ?? initial.ancestorStop;
  useViewerRefetch(main.refetch, replies.refetch, ...(ancestorIds.length ? [ancestors.refetch] : []));

  // 剛送出的回覆：回覆列表最早在前，新回覆可能在還沒載入的頁面裡，所以先接在回覆框下方。
  const [posted, setPosted] = useState<Tweet[]>([]);
  const postedIds = new Set(posted.map((t) => t.id));
  const replyList = useMemo(() => replies.data?.pages.flatMap((p) => p.tweets) ?? [], [replies.data]);

  const tweet = main.data?.tweet ?? initial.tweet;
  const authors = useAuthors(viewer ? [...initial.authors, viewer.profile] : initial.authors, [
    ...replyList.map((t) => t.authorId),
    ...(ancestors.data?.tweets ?? []).map((t) => t.authorId),
    ...aboveTweets.map((t) => t.authorId),
  ]);
  const author = authors.get(tweet.authorId);
  const mainDeleted = useIsDeleted(tweet.id);
  if (!author) return null;

  return (
    <>
      {above.isLoading ? <TweetSkeleton /> : <AncestorStopNotice stop={stop} />}
      {[...aboveTweets, ...(ancestors.data?.tweets ?? initial.ancestors)].map((t) => (
        <TweetCard key={String(t.id)} tweet={t} author={authors.get(t.authorId)} thread />
      ))}

      <TweetDetail
        tweet={tweet}
        author={author}
        onReply={() => {
          const el = document.getElementById(REPLY_TEXTAREA_ID);
          if (el) el.focus();
        }}
      />

      <ReplyBox
        deleted={mainDeleted}
        tweet={tweet}
        author={author}
        onPosted={(t) => {
          setPosted((p) => [t, ...p]);
          void main.refetch();
        }}
      />

      {posted.map((t) => (
        <TweetCard key={String(t.id)} tweet={t} author={viewer?.profile} />
      ))}
      {replyList
        .filter((t) => !postedIds.has(t.id))
        .map((t) => (
          <TweetCard key={String(t.id)} tweet={t} author={authors.get(t.authorId)} />
        ))}
      {replies.isFetchingNextPage && <TweetSkeleton />}
      {replies.isError && <p className="p-4 text-center text-body-sm text-destructive">{errorMessage(replies.error)}</p>}
      <LoadMore onVisible={() => void replies.fetchNextPage()} disabled={!replies.hasNextPage || replies.isFetchingNextPage} />
    </>
  );
}

const num = new Intl.NumberFormat("zh-Hant");

/** 討論串往上停下的原因（已刪除、受保護而看不到）。 */
function AncestorStopNotice({ stop }: { stop: AncestorStop }) {
  if (stop.kind === "none") return null;
  return (
    <p className="border-b px-4 py-3 text-body text-muted-foreground">
      {stop.kind === "deleted" ? "這則貼文已刪除。" : "這則貼文受到保護，只有作者核准的追蹤者才能看到。"}
    </p>
  );
}

function TweetDetail({ tweet: original, author, onReply }: { tweet: Tweet; author: Profile; onReply: () => void }) {
  const tweet = useEdited(original);
  const deleted = useIsDeleted(tweet.id);
  const name = author.displayName || author.handle;
  if (deleted) return <p className="border-b px-4 py-6 text-body text-muted-foreground">這則貼文已刪除。</p>;
  const base = tweetHref(author.handle, tweet.id);
  const stats = [
    { n: tweet.retweetCount, label: "轉推", href: `${base}/retweets` },
    { n: tweet.quoteCount, label: "引用", href: `${base}/quotes` },
    { n: tweet.likeCount, label: "喜歡", href: `${base}/likes` },
  ].filter((s) => s.n > 0n);
  return (
    <article className="border-b px-4 pt-3" aria-label={`${name} 的貼文`}>
      <div className="flex items-center gap-3">
        <Link href={`/${author.handle}`} className="shrink-0">
          <Avatar src={author.avatarUrl} name={name} />
        </Link>
        <div className="min-w-0">
          <Link href={`/${author.handle}`} className="block truncate text-body-strong hover:underline">
            {name}
          </Link>
          <p className="truncate text-body text-muted-foreground">@{author.handle}</p>
        </div>
        <div className="ml-auto self-start">
          <TweetMenu tweet={tweet} authorHandle={author.handle} />
        </div>
      </div>
      <TweetText text={tweet.text} mentions={tweet.mentions} hashtags={tweet.hashtags} className="mt-3 text-body-lg" />
      <TweetMedia media={tweet.media} />
      <TweetPoll tweet={tweet} />
      {tweet.quotedTweetId !== 0n && <QuotedTweet tweet={tweet.quotedTweet} />}
      <p className="mt-3 flex gap-2 text-body text-muted-foreground">
        <time>{fullTime(tweet.createTime)}</time>
        <EditedLabel tweet={tweet} />
      </p>
      {stats.length > 0 && (
        <p className="mt-3 flex gap-5 border-t py-3 text-body">
          {stats.map((s) => (
            <Link key={s.label} href={s.href} className="hover:underline">
              <strong>{num.format(s.n)}</strong> <span className="text-muted-foreground">{s.label}</span>
            </Link>
          ))}
        </p>
      )}
      <div className="border-t py-1">
        <TweetActions tweet={tweet} author={author} onReply={onReply} />
      </div>
    </article>
  );
}

function ReplyBox({ tweet, author, deleted, onPosted }: { tweet: Tweet; author: Profile; deleted: boolean; onPosted: (t: Tweet) => void }) {
  const viewer = useOptionalCurrentUser();
  const pathname = usePathname();
  if (deleted) return null;
  if (!viewer) {
    return (
      <div className="flex items-center justify-between gap-3 border-b px-4 py-3">
        <p className="text-body text-muted-foreground">登入後就可以回覆。</p>
        <Link href={`/login?next=${encodeURIComponent(pathname)}`}>
          <Button size="sm">登入</Button>
        </Link>
      </div>
    );
  }
  return (
    <div>
      <p className="px-4 pt-3 text-body-sm text-muted-foreground">
        回覆 <span className="text-link">@{author.handle}</span>
      </p>
      <Composer
        inReplyToTweetId={tweet.id}
        placeholder="發佈你的回覆"
        submitLabel="回覆"
        textareaId={REPLY_TEXTAREA_ID}
        onPosted={onPosted}
      />
    </div>
  );
}
