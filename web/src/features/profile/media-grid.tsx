"use client";

import { Play } from "lucide-react";
import Link from "next/link";

import { MediaType, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { cn } from "@/lib/cn";
import { tweetHref } from "@/features/tweet/format";
import { useIsDeleted } from "@/features/tweet/deleted";

const BADGE = "absolute bottom-1 left-1 rounded-sm bg-media-badge px-1 text-caption font-bold text-media-badge-foreground";

/** 影片長度（「0:07」「12:34」）。 */
export function videoDuration(ms: number): string {
  const total = Math.round(ms / 1000);
  return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, "0")}`;
}

/** 個人頁「媒體」分頁：每個圖片、影片、GIF 一格正方形縮圖（每列 3 格），點了開啟所屬的貼文。 */
export function MediaGrid({ tweets, handle }: { tweets: Tweet[]; handle: string }) {
  return (
    <ul className="grid grid-cols-3 gap-0.5" aria-label="媒體">
      {tweets.map((t) => (
        <TweetThumbs key={String(t.id)} tweet={t} handle={handle} />
      ))}
    </ul>
  );
}

function TweetThumbs({ tweet, handle }: { tweet: Tweet; handle: string }) {
  const deleted = useIsDeleted(tweet.id);
  if (deleted) return null;
  const href = tweetHref(handle, tweet.id);
  return tweet.media.map((m, i) => {
    const video = m.type === MediaType.VIDEO || m.type === MediaType.GIF;
    const kind = m.type === MediaType.VIDEO ? "影片" : m.type === MediaType.GIF ? "GIF" : "圖片";
    return (
      <li key={String(m.mediaId)} className="relative aspect-square overflow-hidden bg-muted">
        <Link href={href} className="block size-full" aria-label={m.altText ? `${kind}：${m.altText}` : `${kind} ${i + 1}，開啟貼文`}>
          {/* 媒體 CDN 的網址，尺寸已由服務端處理過 */}
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src={video ? m.posterUrl : m.url} alt="" loading="lazy" className="size-full object-cover" />
          {m.type === MediaType.VIDEO && (
            <span className={cn(BADGE, "flex items-center gap-0.5")} aria-hidden>
              <Play className="size-icon-sm fill-current" />
              {m.durationMs > 0 && <span className="tabular-nums">{videoDuration(m.durationMs)}</span>}
            </span>
          )}
          {m.type === MediaType.GIF && (
            <span className={BADGE} aria-hidden>
              GIF
            </span>
          )}
        </Link>
      </li>
    );
  });
}
