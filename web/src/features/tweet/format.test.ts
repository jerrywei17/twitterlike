import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import { count, shortTime, tweetHref, tweetLength } from "@/features/tweet/format";

describe("tweetLength", () => {
  it("以 Unicode code point 計算（與後端一致），不是 UTF-16 長度", () => {
    expect(tweetLength("abc")).toBe(3);
    expect(tweetLength("你好")).toBe(2);
    expect("👋".length).toBe(2);
    expect(tweetLength("👋")).toBe(1);
    expect(tweetLength("𠮷野家")).toBe(3);
  });
});

describe("shortTime", () => {
  const now = Date.UTC(2026, 11, 3, 12, 0, 0);
  const ago = (ms: number) => timestampFromMs(now - ms);

  it("一天內顯示相對時間", () => {
    expect(shortTime(ago(5_000), now)).toMatch(/5.*秒/);
    expect(shortTime(ago(3 * 60_000), now)).toMatch(/3.*分/);
    expect(shortTime(ago(2 * 3600_000), now)).toMatch(/2.*小時/);
  });

  it("時鐘誤差造成的未來時間顯示為 0 秒，而不是負數", () => {
    expect(shortTime(timestampFromMs(now + 3_000), now)).not.toMatch(/-/);
  });

  it("超過一天顯示日期；不同年份加上年份", () => {
    expect(shortTime(timestampFromMs(Date.UTC(2026, 0, 5)), now)).not.toMatch(/2026/);
    expect(shortTime(timestampFromMs(Date.UTC(2025, 0, 5)), now)).toMatch(/2025/);
  });

  it("沒有時間時回傳空字串", () => {
    expect(shortTime(undefined, now)).toBe("");
  });
});

describe("count", () => {
  it("0 不顯示，大數字縮寫", () => {
    expect(count(0n)).toBe("");
    expect(count(7n)).toBe("7");
    expect(count(12_345n)).toMatch(/萬/);
  });
});

it("tweetHref", () => {
  expect(tweetHref("alice", 123n)).toBe("/alice/status/123");
});
