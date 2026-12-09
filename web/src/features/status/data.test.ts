import { describe, expect, it, vi } from "vitest";

vi.mock("next/cache", () => ({ cacheLife: () => {} }));
const { parseTweetId } = await import("@/features/status/data");

describe("parseTweetId", () => {
  it("接受 int64 範圍內的十進位字串", () => {
    expect(parseTweetId("1")).toBe(1n);
    expect(parseTweetId("9223372036854775807")).toBe(9223372036854775807n);
  });
  it.each(["0", "-1", "01", "1.5", "abc", "", "9223372036854775808", "99999999999999999999"])("拒絕 %s", (s) => {
    expect(parseTweetId(s)).toBeNull();
  });
});
