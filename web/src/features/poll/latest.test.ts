import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { PollSchema } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { newerPoll } from "@/features/poll/latest";

const poll = (p: { total?: bigint; voted?: number; closed?: boolean; hidden?: boolean }) =>
  create(PollSchema, { totalVotes: p.total ?? 0n, votedOption: p.voted ?? 0, closed: p.closed ?? false, resultsHidden: p.hidden ?? false });

describe("newerPoll", () => {
  it("票數多的較新", () => {
    const a = poll({ total: 3n });
    const b = poll({ total: 5n, hidden: true });
    expect(newerPoll(a, b)).toBe(b);
    expect(newerPoll(b, a)).toBe(b);
  });
  it("票數相同時：已投 > 已結束 > 結果公開", () => {
    const voted = poll({ total: 2n, voted: 1 });
    const notVoted = poll({ total: 2n, closed: true });
    expect(newerPoll(notVoted, voted)).toBe(voted);
    const closed = poll({ total: 2n, closed: true, hidden: false });
    const open = poll({ total: 2n, hidden: true });
    expect(newerPoll(open, closed)).toBe(closed);
    const shown = poll({ total: 2n });
    const hidden = poll({ total: 2n, hidden: true });
    expect(newerPoll(hidden, shown)).toBe(shown);
  });
  it("完全相同時取第一個", () => {
    const a = poll({ total: 1n });
    const b = poll({ total: 1n });
    expect(newerPoll(a, b)).toBe(a);
  });
});
