"use client";

import { useSyncExternalStore } from "react";

import type { Poll } from "@/gen/twitterlike/tweet/v1/tweet_pb";

/**
 * 這次瀏覽中取得的最新投票狀態（與 tweet/edited.ts 相同的作法）：
 * 同一則貼文可能同時出現在多張卡片（首頁、個人頁、引用、單則貼文頁），投票或重新取得結果後，各處都以較新的版本顯示。
 */
const latest = new Map<bigint, Poll>();
const listeners = new Set<() => void>();
let version = 0;

/** 記錄 tweetId 的投票狀態（比已記錄的新時才換上）。 */
export function markPoll(tweetId: bigint, poll: Poll) {
  const cur = latest.get(tweetId);
  if (cur && newerPoll(cur, poll) === cur) return;
  latest.set(tweetId, poll);
  version++;
  for (const l of listeners) l();
}

/**
 * 兩份同一則投票的狀態中較新的一份。票數只會增加、投過票與結束都不會回頭，
 * 依序比較：總票數、目前使用者是否已投、是否已結束、結果是否公開；都相同時取 a。
 */
export function newerPoll(a: Poll, b: Poll): Poll {
  const key = (p: Poll) => [p.totalVotes, p.votedOption !== 0 ? 1n : 0n, p.closed ? 1n : 0n, p.resultsHidden ? 0n : 1n];
  const ka = key(a);
  const kb = key(b);
  for (let i = 0; i < ka.length; i++) {
    if (ka[i]! !== kb[i]!) return ka[i]! > kb[i]! ? a : b;
  }
  return a;
}

/** poll 與這次瀏覽中記錄的版本中較新的一份；沒有投票時回傳 undefined。 */
export function useLatestPoll(tweetId: bigint, poll: Poll | undefined): Poll | undefined {
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => version,
    () => 0,
  );
  const stored = latest.get(tweetId);
  if (!poll || !stored) return poll;
  return newerPoll(poll, stored);
}
