import { Code, ConnectError } from "@connectrpc/connect";

import type { Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorInfoReason } from "@/lib/api/errors";

/** 往上最多顯示幾則被回覆的貼文。 */
export const MAX_ANCESTORS = 10;

/**
 * 討論串往上找到哪裡停下：none（到頂或達上限）、deleted（被回覆的貼文已刪除）、
 * hidden（被回覆的貼文受保護，目前身分看不到；id 是那則貼文）。
 */
export type AncestorStop = { kind: "none" } | { kind: "deleted" } | { kind: "hidden"; id: bigint };

export type Ancestors = { tweets: Tweet[]; stop: AncestorStop };

/**
 * 從 parentId 往上取得被回覆的貼文鏈（最早的在前），最多 limit 則。
 * SSR 以匿名身分、瀏覽器以觀看者身分呼叫（從 SSR 停下的受保護貼文接著找）；getTweet 是 TweetService.GetTweet。
 */
export async function fetchAncestors(
  getTweet: (id: bigint) => Promise<Tweet | undefined>,
  parentId: bigint,
  limit = MAX_ANCESTORS,
): Promise<Ancestors> {
  const tweets: Tweet[] = [];
  let stop: AncestorStop = { kind: "none" };
  while (parentId !== 0n && tweets.length < limit) {
    let parent: Tweet | undefined;
    try {
      parent = await getTweet(parentId);
    } catch (err) {
      if (errorInfoReason(err) === "PROTECTED") stop = { kind: "hidden", id: parentId };
      else if (ConnectError.from(err).code === Code.NotFound) stop = { kind: "deleted" };
      else throw err;
      break;
    }
    if (!parent) {
      stop = { kind: "deleted" };
      break;
    }
    tweets.push(parent);
    parentId = parent.inReplyToTweetId;
  }
  return { tweets: tweets.reverse(), stop };
}
