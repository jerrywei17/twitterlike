import { describe, expect, it } from "vitest";

import { parseTab, searchHref } from "./href";

describe("searchHref", () => {
  it("encodes the query and omits the default tab", () => {
    expect(searchHref("  go 語言 #1 ")).toBe("/search?q=go+%E8%AA%9E%E8%A8%80+%231");
    expect(searchHref("@alice", "users")).toBe("/search?q=%40alice&f=users");
  });
  it("parses unknown tabs as tweets", () => {
    expect(parseTab("users")).toBe("users");
    expect(parseTab("people")).toBe("tweets");
    expect(parseTab(null)).toBe("tweets");
  });
});
