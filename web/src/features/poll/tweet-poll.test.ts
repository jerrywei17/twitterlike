import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import { PollSchema } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { pollReady } from "@/features/poll/poll-editor";
import { pollEnded, pollNextTick, pollTimeLeft } from "@/features/poll/tweet-poll";

describe("pollTimeLeft", () => {
  const now = Date.UTC(2026, 0, 1);
  const at = (ms: number) => create(PollSchema, { endTime: timestampFromMs(now + ms) });
  it("依剩餘時間選單位", () => {
    expect(pollTimeLeft(at(4 * 60_000 + 1), now)).toBe("剩下 5 分鐘");
    expect(pollTimeLeft(at(3 * 3600_000), now)).toBe("剩下 3 小時");
    expect(pollTimeLeft(at(2 * 86400_000 + 5), now)).toBe("剩下 2 天");
  });
  it("已結束", () => {
    expect(pollTimeLeft(at(-1), now)).toBe("已結束");
    expect(pollTimeLeft(create(PollSchema, { closed: true, endTime: timestampFromMs(now + 1e9) }), now)).toBe("已結束");
  });
});

describe("pollEnded／pollNextTick", () => {
  const now = Date.UTC(2026, 0, 1);
  const at = (ms: number) => create(PollSchema, { endTime: timestampFromMs(now + ms) });
  it("結束時間一到就算結束，不等伺服器標示", () => {
    expect(pollEnded(at(1), now)).toBe(false);
    expect(pollEnded(at(0), now)).toBe(true);
    expect(pollEnded(create(PollSchema, { closed: true, endTime: timestampFromMs(now + 1e9) }), now)).toBe(true);
  });
  it("在結束時或剩餘分鐘數改變時重新計算，最多等 1 分鐘", () => {
    expect(pollNextTick(at(1500), now)).toBe(1500);
    expect(pollNextTick(at(3 * 60_000 + 500), now)).toBe(500);
    expect(pollNextTick(at(3 * 60_000), now)).toBe(60_000);
    expect(pollNextTick(at(-1), now)).toBeNull();
  });
});

describe("pollReady", () => {
  it("每個選項都要有內容且不超過 25 字", () => {
    expect(pollReady({ options: ["a", "b"], durationMinutes: 60 })).toBe(true);
    expect(pollReady({ options: ["a", "  "], durationMinutes: 60 })).toBe(false);
    expect(pollReady({ options: ["a", "字".repeat(26)], durationMinutes: 60 })).toBe(false);
  });
});
