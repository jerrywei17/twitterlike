"use client";

import { useSyncExternalStore } from "react";

/**
 * 這次瀏覽中刪除的貼文。
 * 貼文可能同時出現在多個地方（Query 快取、SSR 的 initialData、元件的區域狀態），
 * 刪除後各處的 TweetCard 都查這裡，立即隱藏，不必逐一修改每份資料。
 */
const deleted = new Set<bigint>();
const listeners = new Set<() => void>();
let version = 0;

export function markDeleted(id: bigint) {
  deleted.add(id);
  version++;
  for (const l of listeners) l();
}

export function useIsDeleted(id: bigint | undefined): boolean {
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => version,
    () => 0,
  );
  return id !== undefined && deleted.has(id);
}
