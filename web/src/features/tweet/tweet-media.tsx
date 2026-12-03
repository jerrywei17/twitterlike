"use client";

import { ChevronLeft, ChevronRight, X } from "lucide-react";
import { useState } from "react";

import { MediaType, type MediaAttachment } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { cn } from "@/lib/cn";
import { Dialog } from "@/components/ui/dialog";
import { VideoMedia } from "@/features/tweet/video-media";

/**
 * 貼文的圖片：1 張依原比例（限制高度），2–4 張排成 16:9 的格子（3 張時第一張佔左半）。
 * 點圖片以大圖檢視。影片與 GIF（一則只有一個）以 <video> 播放。
 */
export function TweetMedia({ media, className }: { media: MediaAttachment[]; className?: string }) {
  const [open, setOpen] = useState<number | null>(null);
  if (media.length === 0) return null;
  const first = media[0]!;
  if (first.type === MediaType.VIDEO || first.type === MediaType.GIF) return <VideoMedia media={first} className={className} />;
  const n = media.length;
  return (
    <>
      <div
        className={cn(
          "mt-3 overflow-hidden rounded-xl border",
          n > 1 && "grid aspect-video grid-cols-2 gap-0.5",
          n > 2 && "grid-rows-2",
          className,
        )}
      >
        {media.map((m, i) => (
          <button
            key={String(m.mediaId)}
            type="button"
            onClick={() => setOpen(i)}
            className={cn("block min-h-0 overflow-hidden bg-muted", n === 3 && i === 0 && "row-span-2")}
          >
            {/* 媒體 CDN 的網址，尺寸已由服務端處理過 */}
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img
              src={m.url}
              alt={m.altText || `圖片 ${i + 1}`}
              width={m.width || undefined}
              height={m.height || undefined}
              loading="lazy"
              className={cn("w-full object-cover", n === 1 ? "h-auto max-h-[32rem]" : "h-full")}
            />
          </button>
        ))}
      </div>
      {open !== null && <MediaViewer media={media} index={open} onIndex={setOpen} onClose={() => setOpen(null)} />}
    </>
  );
}

function MediaViewer({
  media,
  index,
  onIndex,
  onClose,
}: {
  media: MediaAttachment[];
  index: number;
  onIndex: (i: number) => void;
  onClose: () => void;
}) {
  const m = media[index];
  const n = media.length;
  const go = (d: number) => onIndex((index + d + n) % n);
  if (!m) return null;
  return (
    <Dialog
      open
      title={n > 1 ? `圖片 ${index + 1} / ${n}` : "圖片"}
      onClose={onClose}
      className="w-auto max-w-[min(64rem,calc(100vw-2rem))]"
    >
      <div
        className="relative flex flex-col items-center gap-3"
        onKeyDown={(e) => {
          if (n > 1 && e.key === "ArrowLeft") go(-1);
          if (n > 1 && e.key === "ArrowRight") go(1);
        }}
      >
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src={m.url} alt={m.altText || `圖片 ${index + 1}`} className="max-h-[75dvh] w-auto max-w-full rounded-lg object-contain" />
        {m.altText && <p className="max-w-prose text-body-sm text-muted-foreground">{m.altText}</p>}
        <div className="flex items-center gap-2">
          {n > 1 && (
            <ViewerButton label="上一張" onClick={() => go(-1)}>
              <ChevronLeft className="size-icon-md" aria-hidden />
            </ViewerButton>
          )}
          <ViewerButton label="關閉" onClick={onClose} autoFocus>
            <X className="size-icon-md" aria-hidden />
          </ViewerButton>
          {n > 1 && (
            <ViewerButton label="下一張" onClick={() => go(1)}>
              <ChevronRight className="size-icon-md" aria-hidden />
            </ViewerButton>
          )}
        </div>
      </div>
    </Dialog>
  );
}

function ViewerButton({
  label,
  onClick,
  autoFocus,
  children,
}: {
  label: string;
  onClick: () => void;
  autoFocus?: boolean;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      autoFocus={autoFocus}
      className="flex size-10 items-center justify-center rounded-full border hover:bg-muted"
    >
      {children}
    </button>
  );
}
