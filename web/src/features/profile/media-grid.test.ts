import { describe, expect, it } from "vitest";

import { videoDuration } from "@/features/profile/media-grid";

describe("videoDuration", () => {
  it("分:秒，秒補兩位", () => {
    expect(videoDuration(7_000)).toBe("0:07");
    expect(videoDuration(59_600)).toBe("1:00");
    expect(videoDuration(754_000)).toBe("12:34");
  });
});
