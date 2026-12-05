"use client";

import { useQuery } from "@connectrpc/connect-query";

import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { errorInfoReason, errorMessage } from "@/lib/api/errors";
import { REPLIES_PAGE_SIZE } from "@/features/status/shared";
import { StatusView } from "@/features/status/status-view";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/**
 * 受保護帳號的貼文：SSR 匿名看不到，改在瀏覽器以觀看者身分取得；追蹤者看到一般的貼文頁。
 */
export function ProtectedStatus({ id }: { id: bigint }) {
  const tweet = useQuery(TweetService.method.getTweet, { id }, { retry: (n, err) => errorInfoReason(err) !== "PROTECTED" && n < 3 });
  const replies = useQuery(TweetService.method.listReplies, { tweetId: id, pageSize: REPLIES_PAGE_SIZE }, { enabled: tweet.isSuccess });
  const authorIds = [...new Set([tweet.data?.tweet, ...(replies.data?.tweets ?? [])].filter((t) => !!t).map((t) => t.authorId))];
  const profiles = useQuery(UserService.method.batchGetProfiles, { userIds: authorIds }, { enabled: replies.isSuccess });

  if (tweet.isError) {
    return errorInfoReason(tweet.error) === "PROTECTED" ? (
      <div className="p-8 text-center">
        <p className="text-title">這則貼文受到保護</p>
        <p className="mt-2 text-body text-muted-foreground">只有作者核准的追蹤者才能看到。</p>
      </div>
    ) : (
      <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(tweet.error)}</p>
    );
  }
  if (!tweet.data?.tweet || !replies.data || !profiles.data) return <TweetSkeleton />;
  return (
    <StatusView
      initial={{
        kind: "tweet",
        tweet: tweet.data.tweet,
        ancestors: [],
        // 往上的討論串由 StatusView 以觀看者身分取得
        ancestorStop:
          tweet.data.tweet.inReplyToTweetId !== 0n ? { kind: "hidden", id: tweet.data.tweet.inReplyToTweetId } : { kind: "none" },
        replies: replies.data,
        authors: profiles.data.profiles,
      }}
    />
  );
}
