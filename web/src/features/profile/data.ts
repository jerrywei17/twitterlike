import "server-only";

import { Code, ConnectError } from "@connectrpc/connect";
import { cacheLife } from "next/cache";

import { GraphService } from "@/gen/twitterlike/graph/v1/graph_pb";
import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { serverClient } from "@/lib/api/server";

export const PROFILE_PAGE_SIZE = 20;

/**
 * 個人頁 SSR 的資料。以匿名身分呼叫（不帶使用者 token），結果與觀看者無關，所以可以快取。
 * 觀看者相關的狀態（liked、追蹤關係）由瀏覽器以自己的身分補上。
 * 找不到使用者時回傳 null。
 */
export async function getProfilePage(handle: string) {
  "use cache";
  cacheLife("seconds");

  const users = serverClient(UserService);
  const profile = await getProfile(handle);
  if (!profile) return null;

  // 受保護的帳號：匿名看不到貼文，由瀏覽器以觀看者身分取得（追蹤者看得到）；停權的帳號不顯示貼文
  const [counts, tweets] = await Promise.all([
    serverClient(GraphService).getFollowCounts({ userId: profile.userId }),
    profile.protected || profile.suspended
      ? null
      : serverClient(TweetService).listUserTweets({ userId: profile.userId, pageSize: PROFILE_PAGE_SIZE }),
  ]);

  // 轉推的原文作者
  const ids = [
    ...new Set((tweets?.tweets ?? []).map((t) => t.retweetedTweet?.authorId).filter((id): id is bigint => !!id && id !== profile.userId)),
  ];
  const others = ids.length ? (await users.batchGetProfiles({ userIds: ids })).profiles : [];

  return { profile, counts, tweets, authors: [profile, ...others] };
}

export type ProfilePageData = NonNullable<Awaited<ReturnType<typeof getProfilePage>>>;

/** 以 handle 取得個人檔案（匿名、短暫快取）；找不到時回傳 null。 */
export async function getProfile(handle: string) {
  "use cache";
  cacheLife("seconds");
  try {
    return (await serverClient(UserService).getProfileByHandle({ handle })).profile ?? null;
  } catch (err) {
    if ([Code.NotFound, Code.InvalidArgument].includes(ConnectError.from(err).code)) return null;
    throw err;
  }
}
