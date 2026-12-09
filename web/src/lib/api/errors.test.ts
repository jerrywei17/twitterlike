import { BinaryWriter } from "@bufbuild/protobuf/wire";
import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";

import { errorInfoMetadata, errorInfoReason, errorMessage, isEmailNotVerified, retryAfterSeconds } from "@/lib/api/errors";

/** 以 wire format 編出 google.rpc.ErrorInfo{reason, domain}，模擬 gateway 回傳的 details。 */
function withErrorInfo(code: Code, reason: string): ConnectError {
  const value = new BinaryWriter().tag(1, 2).string(reason).tag(2, 2).string("twitterlike.dev").finish();
  const err = new ConnectError("denied", code);
  err.details.push({ type: "google.rpc.ErrorInfo", value });
  return err;
}

describe("errorInfoReason", () => {
  it("從 details 解出 ErrorInfo.reason", () => {
    expect(errorInfoReason(withErrorInfo(Code.PermissionDenied, "EMAIL_NOT_VERIFIED"))).toBe("EMAIL_NOT_VERIFIED");
  });

  it("沒有 ErrorInfo 時回傳 null", () => {
    expect(errorInfoReason(new ConnectError("x", Code.Internal))).toBeNull();
    expect(errorInfoReason(new Error("plain"))).toBeNull();
  });
});

describe("errorInfoMetadata", () => {
  it("從 ErrorInfo.metadata 取出指定的值", () => {
    const entry = (k: string, v: string) => new BinaryWriter().tag(1, 2).string(k).tag(2, 2).string(v).finish();
    const value = new BinaryWriter()
      .tag(1, 2)
      .string("DM_DENIED_REASON_BLOCKED")
      .tag(3, 2)
      .bytes(entry("other", "x"))
      .tag(3, 2)
      .bytes(entry("user_id", "42"))
      .finish();
    const err = new ConnectError("denied", Code.PermissionDenied);
    err.details.push({ type: "google.rpc.ErrorInfo", value });
    expect(errorInfoMetadata(err, "user_id")).toBe("42");
    expect(errorInfoMetadata(err, "missing")).toBeNull();
    expect(errorInfoReason(err)).toBe("DM_DENIED_REASON_BLOCKED");
  });
});

describe("isEmailNotVerified", () => {
  it("只有 permission_denied 且 reason 相符才成立", () => {
    expect(isEmailNotVerified(withErrorInfo(Code.PermissionDenied, "EMAIL_NOT_VERIFIED"))).toBe(true);
    expect(isEmailNotVerified(withErrorInfo(Code.PermissionDenied, "OTHER"))).toBe(false);
    expect(isEmailNotVerified(withErrorInfo(Code.InvalidArgument, "EMAIL_NOT_VERIFIED"))).toBe(false);
  });
});

describe("errorMessage", () => {
  it("rate limit 時帶上 Retry-After 秒數", () => {
    const err = new ConnectError("slow down", Code.ResourceExhausted, { "Retry-After": "42" });
    expect(retryAfterSeconds(err)).toBe(42);
    expect(errorMessage(err)).toBe("操作太頻繁，請 42 秒後再試。");
  });

  it("各種錯誤對應到使用者看得懂的訊息", () => {
    expect(errorMessage(new ConnectError("", Code.Unavailable))).toBe("服務暫時無法使用，請稍後再試。");
    expect(errorMessage(withErrorInfo(Code.PermissionDenied, "EMAIL_NOT_VERIFIED"))).toBe("請先驗證 email 才能執行此操作。");
    expect(errorMessage(withErrorInfo(Code.PermissionDenied, "ACCOUNT_SUSPENDED"))).toBe("這個帳號已被停權。");
    expect(errorMessage(withErrorInfo(Code.FailedPrecondition, "CASE_RESOLVED"))).toBe("這個案件已經處理過了。");
    expect(errorMessage(new TypeError("boom"))).toBe("發生錯誤，請稍後再試。");
  });
});
