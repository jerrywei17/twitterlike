import Link from "next/link";
import type { ReactNode } from "react";

import { cn } from "@/lib/cn";
import type { Hashtag, Mention } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { searchHref } from "@/features/search/href";

type Entity = { start: number; end: number; href: (label: string) => string };

/**
 * 貼文內文，@提及 連到個人頁、#標籤 連到搜尋頁。
 * start／end 是 Unicode code point 位置（不是 JS 字串的 UTF-16 索引），所以先轉成 code point 陣列再切。
 */
export function TweetText({
  text,
  mentions,
  hashtags = [],
  className,
}: {
  text: string;
  mentions: Mention[];
  hashtags?: Hashtag[];
  className?: string;
}) {
  if (!text) return null; // 只有圖片的貼文
  const cps = Array.from(text);
  const entities: Entity[] = [
    // 連結用文字中的 handle：mentions 是讀取時擁有該 handle 的使用者，與 /<handle> 一致。
    ...mentions.map((m) => ({ start: m.start, end: m.end, href: (label: string) => `/${label.replace(/^@/, "")}` })),
    ...hashtags.map((h) => ({ start: h.start, end: h.end, href: () => searchHref(`#${h.tag}`) })),
  ].sort((a, b) => a.start - b.start);

  const parts: ReactNode[] = [];
  let pos = 0;
  for (const e of entities) {
    if (e.start < pos || e.end > cps.length) continue;
    parts.push(cps.slice(pos, e.start).join(""));
    const label = cps.slice(e.start, e.end).join("");
    parts.push(
      <Link key={e.start} href={e.href(label)} className="text-link hover:underline" onClick={(ev) => ev.stopPropagation()}>
        {label}
      </Link>,
    );
    pos = e.end;
  }
  parts.push(cps.slice(pos).join(""));
  return <p className={cn("text-body whitespace-pre-wrap break-words", className)}>{parts}</p>;
}
