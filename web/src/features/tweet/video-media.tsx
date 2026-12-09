"use client";

import { Pause, Play } from "lucide-react";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";

import { MediaType, type MediaAttachment } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { cn } from "@/lib/cn";

const REDUCED_MOTION = "(prefers-reduced-motion: reduce)";

function subscribeReducedMotion(cb: () => void) {
  const mq = window.matchMedia(REDUCED_MOTION);
  mq.addEventListener("change", cb);
  return () => mq.removeEventListener("change", cb);
}

/** 使用者是否要求減少動態效果（SSR 時視為否）。 */
function usePrefersReducedMotion() {
  return useSyncExternalStore(
    subscribeReducedMotion,
    () => window.matchMedia(REDUCED_MOTION).matches,
    () => false,
  );
}

/**
 * 貼文的影片或 GIF。
 * 影片：原生播放控制，只先載入 metadata（顯示封面）。
 * GIF：無聲循環自動播放、沒有播放控制；角落的按鈕可暫停（要求減少動態效果時預設暫停）。
 */
export function VideoMedia({ media: m, className }: { media: MediaAttachment; className?: string }) {
  const gif = m.type === MediaType.GIF;
  const ref = useRef<HTMLVideoElement>(null);
  const reduced = usePrefersReducedMotion();
  const [paused, setPaused] = useState(true);

  useEffect(() => {
    const v = ref.current;
    if (!gif || !v) return;
    if (reduced) v.pause();
    else v.play().catch(() => {}); // 瀏覽器不允許自動播放時保持暫停
  }, [gif, reduced]);

  const label = m.altText || (gif ? "GIF" : "影片");
  // 寬高比固定，載入前不跳版
  const aspect = m.width && m.height ? `${m.width} / ${m.height}` : "16 / 9";
  return (
    <div className={cn("relative mt-3 overflow-hidden rounded-xl border bg-black", className)}>
      <video
        ref={ref}
        src={m.url}
        poster={m.posterUrl || undefined}
        aria-label={label}
        controls={!gif}
        loop={gif}
        muted={gif}
        playsInline
        preload={gif ? "auto" : "metadata"}
        onPlay={() => setPaused(false)}
        onPause={() => setPaused(true)}
        style={{ aspectRatio: aspect }}
        className="mx-auto block max-h-[32rem] w-full object-contain"
      />
      {gif && (
        <>
          <span aria-hidden className="absolute bottom-2 left-2 rounded bg-foreground/70 px-1.5 text-caption font-bold text-background">
            GIF
          </span>
          <button
            type="button"
            aria-label={paused ? "播放 GIF" : "暫停 GIF"}
            title={paused ? "播放" : "暫停"}
            onClick={() => {
              const v = ref.current;
              if (!v) return;
              if (v.paused) void v.play().catch(() => {});
              else v.pause();
            }}
            className="absolute right-2 bottom-2 flex size-8 items-center justify-center rounded-full bg-foreground/70 text-background hover:bg-foreground/85"
          >
            {paused ? <Play className="size-icon-sm" aria-hidden /> : <Pause className="size-icon-sm" aria-hidden />}
          </button>
        </>
      )}
    </div>
  );
}
