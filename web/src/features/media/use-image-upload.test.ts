import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";

import { UploadRejectedError } from "./upload";
import { checkTweetFile, TOO_LARGE, UNSUPPORTED, UNSUPPORTED_MEDIA, uploadErrorMessage } from "./use-image-upload";

const invalid = (msg: string) => new ConnectError(msg, Code.InvalidArgument);

describe("uploadErrorMessage", () => {
  it("頭像（沒有 kind）維持原本的訊息", () => {
    expect(uploadErrorMessage(invalid("bad"))).toBe(UNSUPPORTED);
    expect(uploadErrorMessage(new UploadRejectedError(413))).toBe(TOO_LARGE);
  });

  it("影片與 GIF 依服務端的原因代碼", () => {
    expect(uploadErrorMessage(invalid("invalid argument: TOO_LONG"), "video")).toBe("影片太長，最長 140 秒。");
    expect(uploadErrorMessage(invalid("invalid argument: TOO_LONG"), "gif")).toBe("GIF太長，最長 60 秒。");
    expect(uploadErrorMessage(invalid("invalid argument: TOO_LARGE: file is larger"), "video")).toMatch(/影片的檔案或解析度太大/);
    expect(uploadErrorMessage(invalid("invalid argument: PROCESSING_FAILED"), "gif")).toBe("GIF處理失敗，請再試一次。");
    expect(uploadErrorMessage(invalid("invalid argument: UNSUPPORTED"), "video")).toMatch(/無法處理這個影片/);
    expect(uploadErrorMessage(new UploadRejectedError(413), "video")).toMatch(/100 MB/);
    expect(uploadErrorMessage(invalid("x"), "image")).toBe(UNSUPPORTED_MEDIA);
  });
});

describe("checkTweetFile", () => {
  const file = (name: string, type: string, size: number) => new File([new Uint8Array(size)], name, { type });
  it("依種類檢查大小", () => {
    expect(checkTweetFile(file("a.mp4", "video/mp4", 10))).toEqual({ kind: "video" });
    expect(checkTweetFile(file("a.gif", "image/gif", 16 * 1024 * 1024))).toEqual({ error: expect.stringMatching(/15 MB/) });
    expect(checkTweetFile(file("a.png", "image/png", 6 * 1024 * 1024))).toEqual({ error: expect.stringMatching(/5 MB/) });
    expect(checkTweetFile(file("a.txt", "text/plain", 1))).toEqual({ error: UNSUPPORTED_MEDIA });
  });
});
