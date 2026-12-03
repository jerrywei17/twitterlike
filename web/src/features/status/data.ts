import "server-only";

import { Code, ConnectError } from "@connectrpc/connect";
import { cacheLife } from "next/cache";

import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { serverClient } from "@/lib/api/server";
import { errorInfoReason } from "@/lib/api/errors";
import { REPLIES_PAGE_SIZE } from "@/features/status/shared";

/** 往上最多顯示幾則被回覆的貼文。 */
const MAX_ANCESTORS = 10;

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
 * 單則貼文頁 SSR 的資料：貼文本身、往上的討論串、第一頁回覆、所有作者。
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
    getAncestors(tweet),
    serverClient(TweetService).listReplies({ tweetId: id, pageSize: REPLIES_PAGE_SIZE }),
  ]);

  const authorIds = [...new Set([tweet, ...ancestors.tweets, ...replies.tweets].map((t) => t.authorId))];
  const { profiles } = await serverClient(UserService).batchGetProfiles({ userIds: authorIds });

  return { kind: "tweet" as const, tweet, ancestors: ancestors.tweets, parentDeleted: ancestors.parentDeleted, replies, authors: profiles };
}

/** 被回覆的貼文鏈，最早的在前。鏈上有貼文已刪除（或是受保護的貼文）時停在那裡，並回報 parentDeleted。 */
async function getAncestors(tweet: Tweet): Promise<{ tweets: Tweet[]; parentDeleted: boolean }> {
  const tweets: Tweet[] = [];
  let parentId = tweet.inReplyToTweetId;
  while (parentId !== 0n && tweets.length < MAX_ANCESTORS) {
    const parent = await getTweetOrNull(parentId);
    if (!parent || parent === "protected") return { tweets: tweets.reverse(), parentDeleted: true };
    tweets.push(parent);
    parentId = parent.inReplyToTweetId;
  }
  return { tweets: tweets.reverse(), parentDeleted: false };
}

export type StatusPageData = Extract<NonNullable<Awaited<ReturnType<typeof getStatusPage>>>, { kind: "tweet" }>;
