import "server-only";

import { Code, ConnectError } from "@connectrpc/connect";
import { cacheLife } from "next/cache";

import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { serverClient } from "@/lib/api/server";
import { errorInfoReason } from "@/lib/api/errors";
import { fetchAncestors } from "@/features/status/ancestors";
import { REPLIES_PAGE_SIZE } from "@/features/status/shared";

/** Snowflake ID：網址中的十進位字串。不合法時回傳 null。 */
export function parseTweetId(s: string): bigint | null {
  if (!/^[1-9]\d{0,18}$/.test(s)) return null;
  const id = BigInt(s);
  return id <= 0x7fffffffffffffffn ? id : null;
}

/** 找不到時回傳 null；受保護帳號的貼文（匿名看不到）回傳 "protected"。 */
async function getTweetOrNull(id: bigint): Promise<Tweet | null | "protected"> {
  try {
    return (await serverClient(TweetService).getTweet({ id })).tweet ?? null;
  } catch (err) {
    if (ConnectError.from(err).code === Code.NotFound) return null;
    if (errorInfoReason(err) === "PROTECTED") return "protected";
    throw err;
  }
}

/**
 * 單則貼文頁 SSR 的資料：貼文本身、往上的討論串（停在受保護的貼文時由瀏覽器接著找）、第一頁回覆、所有作者。
 * 以匿名身分呼叫，結果與觀看者無關，所以可以快取（見 getProfilePage）。
 * 找不到貼文時回傳 null；受保護帳號的貼文回傳 { kind: "protected" }，由瀏覽器以觀看者身分取得。
 */
export async function getStatusPage(idStr: string) {
  "use cache";
  cacheLife("seconds");

  const id = parseTweetId(idStr);
  if (id === null) return null;
  const tweet = await getTweetOrNull(id);
  if (!tweet) return null;
  if (tweet === "protected") return { kind: "protected" as const, id };
  // 轉推本身沒有內容，由頁面導向原文。
  if (tweet.retweetOfTweetId !== 0n) return { kind: "retweet" as const, tweet };

  const [ancestors, replies] = await Promise.all([
    fetchAncestors(
      (id) =>
        serverClient(TweetService)
          .getTweet({ id })
          .then((r) => r.tweet),
      tweet.inReplyToTweetId,
    ),
    // 作者剛好在取得貼文之後改成受保護時，回覆會被拒絕：整頁改由瀏覽器以觀看者身分取得
    serverClient(TweetService)
      .listReplies({ tweetId: id, pageSize: REPLIES_PAGE_SIZE })
      .catch((err: unknown) => {
        if (errorInfoReason(err) === "PROTECTED") return "protected" as const;
        throw err;
      }),
  ]);
  if (replies === "protected") return { kind: "protected" as const, id };

  const authorIds = [...new Set([tweet, ...ancestors.tweets, ...replies.tweets].map((t) => t.authorId))];
  const { profiles } = await serverClient(UserService).batchGetProfiles({ userIds: authorIds });

  return { kind: "tweet" as const, tweet, ancestors: ancestors.tweets, ancestorStop: ancestors.stop, replies, authors: profiles };
}

export type StatusPageData = Extract<NonNullable<Awaited<ReturnType<typeof getStatusPage>>>, { kind: "tweet" }>;
