import { create } from "@bufbuild/protobuf";
import { BinaryWriter } from "@bufbuild/protobuf/wire";
import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";

import { TweetSchema, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { fetchAncestors } from "@/features/status/ancestors";

function protectedError(): ConnectError {
  const err = new ConnectError("protected", Code.PermissionDenied);
  const value = new BinaryWriter().tag(1, 2).string("PROTECTED").tag(2, 2).string("twitterlike.dev").finish();
  err.details.push({ type: "google.rpc.ErrorInfo", value });
  return err;
}

/** 5 → 4 → 3 → 2 → 1 的回覆鏈；hidden 中的貼文回傳 PROTECTED，missing 中的回傳 NOT_FOUND。 */
function chain(opts: { hidden?: bigint[]; missing?: bigint[] } = {}) {
  const calls: bigint[] = [];
  const getTweet = async (id: bigint): Promise<Tweet | undefined> => {
    calls.push(id);
    if (opts.hidden?.includes(id)) throw protectedError();
    if (opts.missing?.includes(id)) throw new ConnectError("gone", Code.NotFound);
    return create(TweetSchema, { id, inReplyToTweetId: id - 1n });
  };
  return { getTweet, calls };
}

describe("fetchAncestors", () => {
  it("往上找到頂，最早的在前", async () => {
    const { getTweet } = chain();
    const r = await fetchAncestors(getTweet, 4n);
    expect(r.tweets.map((t) => t.id)).toEqual([1n, 2n, 3n, 4n]);
    expect(r.stop).toEqual({ kind: "none" });
  });
  it("最多 limit 則", async () => {
    const { getTweet, calls } = chain();
    const r = await fetchAncestors(getTweet, 4n, 2);
    expect(r.tweets.map((t) => t.id)).toEqual([3n, 4n]);
    expect(calls).toEqual([4n, 3n]);
  });
  it("停在受保護的貼文並回報它的 ID（之後由觀看者身分接著找）", async () => {
    const { getTweet } = chain({ hidden: [2n] });
    const r = await fetchAncestors(getTweet, 4n);
    expect(r.tweets.map((t) => t.id)).toEqual([3n, 4n]);
    expect(r.stop).toEqual({ kind: "hidden", id: 2n });
  });
  it("停在已刪除的貼文", async () => {
    const { getTweet } = chain({ missing: [3n] });
    const r = await fetchAncestors(getTweet, 4n);
    expect(r.tweets.map((t) => t.id)).toEqual([4n]);
    expect(r.stop).toEqual({ kind: "deleted" });
  });
  it("其他錯誤往外丟", async () => {
    const getTweet = async () => {
      throw new ConnectError("down", Code.Unavailable);
    };
    await expect(fetchAncestors(getTweet, 4n)).rejects.toThrow("down");
  });
});
