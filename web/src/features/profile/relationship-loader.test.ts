import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";

import { GraphService, RelationshipSchema } from "@/gen/twitterlike/graph/v1/graph_pb";
import { MAX_BATCH, RelationshipLoader } from "@/features/profile/relationship-loader";

/** 假的 graph：記錄每次請求的 userIds；skip 中的使用者不回傳（模擬缺漏）。 */
function fakeGraph(opts: { fail?: boolean; skip?: bigint[] } = {}) {
  const calls: bigint[][] = [];
  const transport = createRouterTransport(({ service }) =>
    service(GraphService, {
      getRelationships(req) {
        calls.push([...req.userIds]);
        if (opts.fail) throw new ConnectError("down", Code.Unavailable);
        return {
          relationships: [...new Set(req.userIds)]
            .filter((id) => !opts.skip?.includes(id))
            .map((id) => create(RelationshipSchema, { userId: id, following: id % 2n === 0n })),
        };
      },
    }),
  );
  return { transport, calls };
}

describe("RelationshipLoader", () => {
  it("同一輪的查詢合併成一個請求，重複的使用者只查一次", async () => {
    const { transport, calls } = fakeGraph();
    const l = new RelationshipLoader(transport);
    const [a, b, a2] = await Promise.all([l.load(1n), l.load(2n), l.load(1n)]);
    expect(calls).toEqual([[1n, 2n]]);
    expect(a.relationships.map((r) => [r.userId, r.following])).toEqual([[1n, false]]);
    expect(b.relationships.map((r) => [r.userId, r.following])).toEqual([[2n, true]]);
    expect(a2.relationships.map((r) => r.userId)).toEqual([1n]);
  });

  it("下一輪另發請求", async () => {
    const { transport, calls } = fakeGraph();
    const l = new RelationshipLoader(transport);
    await l.load(1n);
    await l.load(2n);
    expect(calls).toEqual([[1n], [2n]]);
  });

  it("超過上限時分批", async () => {
    const { transport, calls } = fakeGraph();
    const l = new RelationshipLoader(transport);
    const ids = Array.from({ length: MAX_BATCH + 5 }, (_, i) => BigInt(i + 1));
    await Promise.all(ids.map((id) => l.load(id)));
    expect(calls.map((c) => c.length)).toEqual([MAX_BATCH, 5]);
  });

  it("請求失敗時同一批都失敗", async () => {
    const { transport } = fakeGraph({ fail: true });
    const l = new RelationshipLoader(transport);
    const results = await Promise.allSettled([l.load(1n), l.load(2n)]);
    expect(results.map((r) => r.status)).toEqual(["rejected", "rejected"]);
  });

  it("回應缺少某人時只有他失敗", async () => {
    const { transport } = fakeGraph({ skip: [2n] });
    const l = new RelationshipLoader(transport);
    const [a, b] = await Promise.allSettled([l.load(1n), l.load(2n)]);
    expect(a.status).toBe("fulfilled");
    expect(b.status).toBe("rejected");
  });
});
