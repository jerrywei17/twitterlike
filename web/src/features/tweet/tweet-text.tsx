import Link from "next/link";
import type { ReactNode } from "react";

import { cn } from "@/lib/cn";
import type { Mention } from "@/gen/twitterlike/tweet/v1/tweet_pb";

/**
 * 貼文內文，@提及 轉成連結。
 * mentions 的 start／end 是 Unicode code point 位置（不是 JS 字串的 UTF-16 索引），所以先轉成 code point 陣列再切。
 */
export function TweetText({ text, mentions, className }: { text: string; mentions: Mention[]; className?: string }) {
  if (!text) return null; // 只有圖片的貼文
  const cps = Array.from(text);
  const parts: ReactNode[] = [];
  let pos = 0;
  for (const m of [...mentions].sort((a, b) => a.start - b.start)) {
    if (m.start < pos || m.end > cps.length) continue;
    parts.push(cps.slice(pos, m.start).join(""));
    const label = cps.slice(m.start, m.end).join("");
    parts.push(
      // 連結用文字中的 handle；之後若對方改了 handle，可改以 user_id 查詢最新 handle。
      <Link key={m.start} href={`/${label.replace(/^@/, "")}`} className="text-link hover:underline" onClick={(e) => e.stopPropagation()}>
        {label}
      </Link>,
    );
    pos = m.end;
  }
  parts.push(cps.slice(pos).join(""));
  return <p className={cn("text-body whitespace-pre-wrap break-words", className)}>{parts}</p>;
}
