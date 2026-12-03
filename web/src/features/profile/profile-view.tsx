"use client";

import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useInfiniteQuery } from "@connectrpc/connect-query";
import { CalendarDays, Mail } from "lucide-react";
import Link from "next/link";
import { useMemo, useState } from "react";

import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorInfoReason, errorMessage } from "@/lib/api/errors";
import { Avatar } from "@/components/ui/avatar";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { useViewerRefetch } from "@/features/session/use-viewer-refetch";
import { FollowButton } from "@/features/profile/follow-button";
import { ProtectedBadge } from "@/features/profile/protected-badge";
import { blockMuteItems, useBlockMute, useRelationship } from "@/features/profile/relationship";
import { Button } from "@/components/ui/button";
import { MoreMenu } from "@/components/ui/menu";
import type { ProfilePageData } from "@/features/profile/data";
import { LoadMore } from "@/components/load-more";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";
import { useAuthors } from "@/features/tweet/use-authors";

const joinedFmt = new Intl.DateTimeFormat("zh-Hant", { year: "numeric", month: "long" });
const num = new Intl.NumberFormat("zh-Hant");

export function ProfileView({ initial }: { initial: ProfilePageData }) {
  const { profile } = initial;
  const viewer = useOptionalCurrentUser();
  const [followerDelta, setFollowerDelta] = useState(0);

  const tweets = useInfiniteQuery(
    TweetService.method.listUserTweets,
    { userId: profile.userId, pageSize: 20, pageToken: "" },
    {
      pageParamKey: "pageToken",
      getNextPageParam: (last) => last.nextPageToken || undefined,
      initialData: initial.tweets ? { pages: [initial.tweets], pageParams: [""] } : undefined,
      // 看不到受保護的貼文不是暫時性錯誤
      retry: (n, err) => errorInfoReason(err) !== "PROTECTED" && n < 3,
    },
  );
  const protectedHidden = tweets.isError && errorInfoReason(tweets.error) === "PROTECTED";

  useViewerRefetch(tweets.refetch);

  // 釘選的貼文只在第一頁提供；顯示在最上方，並從依時間排序的列表中略過
  const pinned = tweets.data?.pages[0]?.pinnedTweet;
  const list = useMemo(
    () => tweets.data?.pages.flatMap((p) => p.tweets).filter((t) => t.id !== pinned?.id) ?? [],
    [tweets.data, pinned?.id],
  );
  const authors = useAuthors(
    initial.authors,
    list.map((t) => t.retweetedTweet?.authorId ?? 0n),
  );

  const isSelf = viewer?.profile.userId === profile.userId;
  const rel = useRelationship(profile.userId, !!viewer && !isSelf);
  const { run, pending, dialog } = useBlockMute(profile.userId, profile.handle);
  // SSR 是匿名的：有封鎖關係時不顯示貼文（以觀看者身分查詢會被拒絕）
  const hidden = !!rel && (rel.blocking || rel.blockedBy);
  const name = profile.displayName || profile.handle;

  return (
    <>
      <section className="border-b px-4 pt-4 pb-3">
        <div className="flex items-start justify-between">
          <Avatar src={profile.avatarUrl} name={name} size="xl" />
          {viewer && !isSelf && (
            <div className="flex items-center gap-2">
              <MoreMenu label={`@${profile.handle} 的更多選項`} items={blockMuteItems(rel, profile.handle, run, pending)} />
              {rel && !rel.blocking && !rel.blockedBy && (
                <Link
                  href={`/messages/${profile.handle}`}
                  aria-label="傳送訊息"
                  title="傳送訊息"
                  className="inline-flex size-9 items-center justify-center rounded-full border border-input hover:bg-muted"
                >
                  <Mail className="size-icon-md" aria-hidden />
                </Link>
              )}
              {rel?.blocking ? (
                <Button variant="destructive" className="w-28" disabled={pending} onClick={() => run("unblock")}>
                  解除封鎖
                </Button>
              ) : (
                <FollowButton userId={profile.userId} onChange={(d) => setFollowerDelta((x) => x + d)} />
              )}
            </div>
          )}
        </div>
        <h2 className="mt-3 flex items-center gap-1 text-headline">
          {name}
          <ProtectedBadge profile={profile} className="size-icon-md" />
        </h2>
        <p className="text-body text-muted-foreground">@{profile.handle}</p>
        {profile.bio && <p className="mt-3 text-body whitespace-pre-wrap">{profile.bio}</p>}
        {profile.createTime && (
          <p className="mt-3 flex items-center gap-1 text-body text-muted-foreground">
            <CalendarDays className="size-icon-sm" aria-hidden />
            {joinedFmt.format(timestampDate(profile.createTime))} 加入
          </p>
        )}
        <p className="mt-3 flex gap-5 text-body">
          <Link href={`/${profile.handle}/following`} className="hover:underline">
            <strong>{num.format(initial.counts.followingCount)}</strong> <span className="text-muted-foreground">個跟隨中</span>
          </Link>
          <Link href={`/${profile.handle}/followers`} className="hover:underline">
            <strong>{num.format(initial.counts.followersCount + BigInt(followerDelta))}</strong>{" "}
            <span className="text-muted-foreground">位跟隨者</span>
          </Link>
        </p>
        {rel?.muting && !rel.blocking && (
          <p className="mt-3 rounded-md bg-muted px-3 py-2 text-body-sm">
            你已將 @{profile.handle} 靜音：首頁不會出現他的貼文，也不會收到他造成的通知。
          </p>
        )}
      </section>
      {dialog}

      {hidden ? (
        <div className="p-8 text-center">
          <p className="text-title">{rel?.blocking ? `你已封鎖 @${profile.handle}` : `@${profile.handle} 已封鎖你`}</p>
          <p className="mt-2 text-body text-muted-foreground">
            {rel?.blocking ? "你們互相看不到對方的貼文。解除封鎖後才能追蹤或查看。" : "你無法追蹤或查看他的貼文。"}
          </p>
        </div>
      ) : protectedHidden ? (
        <div className="p-8 text-center">
          <p className="text-title">這些貼文受到保護</p>
          <p className="mt-2 text-body text-muted-foreground">
            只有獲得 @{profile.handle} 核准的追蹤者才能看到這些貼文。{viewer ? "按「追蹤」送出追蹤請求。" : "登入後可以送出追蹤請求。"}
          </p>
        </div>
      ) : tweets.isPending ? (
        <TweetSkeleton />
      ) : (
        <>
          {list.length === 0 && !pinned && !tweets.isFetching && (
            <p className="p-8 text-center text-body text-muted-foreground">還沒有貼文。</p>
          )}
          {pinned && <TweetCard tweet={pinned} author={profile} pinned />}
          {list.map((t) => (
            <TweetCard key={String(t.id)} tweet={t} author={profile} originalAuthor={authors.get(t.retweetedTweet?.authorId ?? 0n)} />
          ))}
          {tweets.isFetchingNextPage && <TweetSkeleton />}
          {tweets.isError && <p className="p-4 text-center text-body-sm text-destructive">{errorMessage(tweets.error)}</p>}
          <LoadMore onVisible={() => void tweets.fetchNextPage()} disabled={!tweets.hasNextPage || tweets.isFetchingNextPage} />
        </>
      )}
    </>
  );
}
