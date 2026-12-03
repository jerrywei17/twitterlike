import { describe, expect, it, vi } from "vitest";

vi.mock("@/lib/session/refresh", () => ({ refreshTokens: vi.fn() }));
const { safeNext } = await import("@/lib/session/session");

describe("safeNext（防 open redirect）", () => {
  it("接受站內相對路徑", () => {
    expect(safeNext("/alice/status/1?x=1")).toBe("/alice/status/1?x=1");
  });
  it.each(["https://evil.example", "//evil.example", "/\\evil.example", "javascript:alert(1)", "", null, undefined])("拒絕 %s", (v) => {
    expect(safeNext(v)).toBe("/home");
  });
});
