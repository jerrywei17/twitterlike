"use client";

import { useSyncExternalStore } from "react";

import type { Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";

/**
 * 這次瀏覽中編輯過的貼文（與 deleted.ts 相同的作法）：
 * 貼文可能同時出現在多個地方（Query 快取、SSR 的 initialData、元件的區域狀態），
 * 編輯後各處都以這裡的版本顯示，不必逐一修改每份資料。
 */
const edited = new Map<bigint, Tweet>();
const listeners = new Set<() => void>();
let version = 0;

export function markEdited(t: Tweet) {
  edited.set(t.id, t);
  version++;
  for (const l of listeners) l();
}

/** t 的最新版本：這次瀏覽中編輯過、且比 t 新時，換上編輯後的內容（保留 t 的按讚等讀者狀態與計數）。 */
export function useEdited<T extends Tweet | undefined>(t: T): T {
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => version,
    () => 0,
  );
  const e = t && edited.get(t.id);
  // 同一個版本也套用：只改替代文字時 editCount 不變
  if (!t || !e || e.editCount < t.editCount) return t;
  return {
    ...t,
    text: e.text,
    media: e.media,
    mentions: e.mentions,
    hashtags: e.hashtags,
    editCount: e.editCount,
    editTime: e.editTime,
    editableUntil: e.editableUntil,
  };
}
