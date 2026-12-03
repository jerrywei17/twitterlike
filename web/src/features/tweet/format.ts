import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

export const MAX_TWEET_LENGTH = 280;

/** 後端以 Unicode code point 計算字數（Go 的 utf8.RuneCountInString）。 */
export function tweetLength(text: string): number {
  return Array.from(text).length;
}

const rtf = new Intl.RelativeTimeFormat("zh-Hant", { numeric: "auto", style: "narrow" });
const dateFmt = new Intl.DateTimeFormat("zh-Hant", { month: "short", day: "numeric" });
const yearDateFmt = new Intl.DateTimeFormat("zh-Hant", { year: "numeric", month: "short", day: "numeric" });
const fullFmt = new Intl.DateTimeFormat("zh-Hant", { dateStyle: "long", timeStyle: "short" });

/** 列表上的時間：一天內顯示相對時間，否則顯示日期。 */
export function shortTime(ts: Timestamp | undefined, now = Date.now()): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  const sec = Math.round((now - d.getTime()) / 1000);
  if (sec < 60) return rtf.format(-Math.max(sec, 0), "second");
  if (sec < 3600) return rtf.format(-Math.floor(sec / 60), "minute");
  if (sec < 86400) return rtf.format(-Math.floor(sec / 3600), "hour");
  return (d.getFullYear() === new Date(now).getFullYear() ? dateFmt : yearDateFmt).format(d);
}

export function fullTime(ts: Timestamp | undefined): string {
  return ts ? fullFmt.format(timestampDate(ts)) : "";
}

const compact = new Intl.NumberFormat("zh-Hant", { notation: "compact", maximumFractionDigits: 1 });

export function count(n: bigint): string {
  return n === 0n ? "" : compact.format(n);
}

/** 單則貼文頁的網址。 */
export function tweetHref(handle: string, id: bigint): string {
  return `/${handle}/status/${id}`;
}
