"use client";

import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useInfiniteQuery } from "@connectrpc/connect-query";
import { CalendarDays } from "lucide-react";
import Link from "next/link";
import { useMemo, useState } from "react";

import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorMessage } from "@/lib/api/errors";
import { Avatar } from "@/components/ui/avatar";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { useViewerRefetch } from "@/features/session/use-viewer-refetch";
import { FollowButton } from "@/features/profile/follow-button";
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
      initialData: { pages: [initial.tweets], pageParams: [""] },
    },
  );

  useViewerRefetch(tweets.refetch);

  const list = useMemo(() => tweets.data?.pages.flatMap((p) => p.tweets) ?? [], [tweets.data]);
  const authors = useAuthors(
    initial.authors,
    list.map((t) => t.retweetedTweet?.authorId ?? 0n),
  );

  const isSelf = viewer?.profile.userId === profile.userId;
  const name = profile.displayName || profile.handle;

  return (
    <>
      <section className="border-b px-4 pt-4 pb-3">
        <div className="flex items-start justify-between">
          <Avatar src={profile.avatarUrl} name={name} size="xl" />
          {viewer && !isSelf && <FollowButton userId={profile.userId} onChange={(d) => setFollowerDelta((x) => x + d)} />}
        </div>
        <h2 className="mt-3 text-headline">{name}</h2>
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
      </section>

      {list.length === 0 && !tweets.isFetching && <p className="p-8 text-center text-body text-muted-foreground">還沒有貼文。</p>}
      {list.map((t) => (
        <TweetCard key={String(t.id)} tweet={t} author={profile} originalAuthor={authors.get(t.retweetedTweet?.authorId ?? 0n)} />
      ))}
      {tweets.isFetchingNextPage && <TweetSkeleton />}
      {tweets.isError && <p className="p-4 text-center text-body-sm text-destructive">{errorMessage(tweets.error)}</p>}
      <LoadMore onVisible={() => void tweets.fetchNextPage()} disabled={!tweets.hasNextPage || tweets.isFetchingNextPage} />
    </>
  );
}
