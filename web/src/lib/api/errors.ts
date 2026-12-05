import { BinaryReader, WireType } from "@bufbuild/protobuf/wire";
import { Code, ConnectError } from "@connectrpc/connect";

/** gateway 對未驗證 email 的帳號呼叫寫入 RPC 時，錯誤 details 中 google.rpc.ErrorInfo 的 reason。 */
const EMAIL_NOT_VERIFIED = "EMAIL_NOT_VERIFIED";

/** 取出錯誤 details 中 google.rpc.ErrorInfo 的 reason（欄位 1）。contracts 沒有 ErrorInfo 的型別，直接解碼。 */
export function errorInfoReason(err: unknown): string | null {
  for (const d of ConnectError.from(err).details) {
    if (!("type" in d) || d.type !== "google.rpc.ErrorInfo") continue;
    const r = new BinaryReader(d.value);
    while (r.pos < r.len) {
      const [field, wire] = r.tag();
      if (field === 1 && wire === WireType.LengthDelimited) return r.string();
      r.skip(wire);
    }
  }
  return null;
}

/** 取出 google.rpc.ErrorInfo 的 metadata（欄位 3，map<string, string>）中 key 的值。 */
export function errorInfoMetadata(err: unknown, key: string): string | null {
  for (const d of ConnectError.from(err).details) {
    if (!("type" in d) || d.type !== "google.rpc.ErrorInfo") continue;
    const r = new BinaryReader(d.value);
    while (r.pos < r.len) {
      const [field, wire] = r.tag();
      if (field !== 3 || wire !== WireType.LengthDelimited) {
        r.skip(wire);
        continue;
      }
      const entry = new BinaryReader(r.bytes());
      let k = "";
      let v = "";
      while (entry.pos < entry.len) {
        const [f, w] = entry.tag();
        if (f === 1 && w === WireType.LengthDelimited) k = entry.string();
        else if (f === 2 && w === WireType.LengthDelimited) v = entry.string();
        else entry.skip(w);
      }
      if (k === key) return v;
    }
  }
  return null;
}

export function isEmailNotVerified(err: unknown): boolean {
  return ConnectError.from(err).code === Code.PermissionDenied && errorInfoReason(err) === EMAIL_NOT_VERIFIED;
}

export function isUnauthenticated(err: unknown): boolean {
  return ConnectError.from(err).code === Code.Unauthenticated;
}

/** resource_exhausted 時的 Retry-After（秒）。 */
export function retryAfterSeconds(err: unknown): number | null {
  const v = ConnectError.from(err).metadata.get("Retry-After");
  const n = v ? Number(v) : NaN;
  return Number.isFinite(n) ? n : null;
}

/** 給使用者看的通用錯誤訊息；個別畫面可先處理自己認得的情況再退回這裡。 */
export function errorMessage(err: unknown): string {
  const e = ConnectError.from(err);
  switch (e.code) {
    case Code.Unauthenticated:
      return "登入已失效，請重新登入。";
    case Code.PermissionDenied:
      if (isEmailNotVerified(e)) return "請先驗證 email 才能執行此操作。";
      // 受保護的帳號（私人帳號）：不是追蹤者
      if (errorInfoReason(e) === "PROTECTED") return "這個帳號受到保護，只有獲得核准的追蹤者才能查看。";
      if (errorInfoReason(e) === "ACCOUNT_SUSPENDED") return "這個帳號已被停權。";
      return "你沒有權限執行此操作。";
    case Code.FailedPrecondition:
      if (errorInfoReason(e) === "EDIT_WINDOW_CLOSED") return "已超過可以編輯的時間（發文後 30 分鐘內）。";
      if (errorInfoReason(e) === "EDIT_LIMIT_REACHED") return "這則貼文已達編輯次數上限。";
      if (errorInfoReason(e) === "POLL_CLOSED") return "投票已結束。";
      if (errorInfoReason(e) === "ALREADY_VOTED") return "你已經投過票了。";
      if (errorInfoReason(e) === "CASE_RESOLVED") return "這個案件已經處理過了。";
      return "發生錯誤，請稍後再試。";
    case Code.ResourceExhausted: {
      const s = retryAfterSeconds(e);
      return s ? `操作太頻繁，請 ${s} 秒後再試。` : "操作太頻繁，請稍後再試。";
    }
    case Code.NotFound:
      return "找不到資料。";
    case Code.Unavailable:
    case Code.DeadlineExceeded:
      return "服務暫時無法使用，請稍後再試。";
    default:
      return "發生錯誤，請稍後再試。";
  }
}
