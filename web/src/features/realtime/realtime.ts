"use client";

import { useEffect, useSyncExternalStore } from "react";

/**
 * 即時更新：每個分頁一條 EventSource（/api/events），由需要它的元件共用（參照計數）。
 * - 未讀通知數：useRealtime().unread
 * - 首頁新貼文數：useHomeNewCount(sinceId)，在首頁時才訂閱（連線網址帶 home_since，改變時重新連線）
 * - 列表新貼文數：useListNewCount(listId, sinceId)，在列表頁時才訂閱（連線網址帶 list、list_since）
 * - 私訊收件匣：useRealtime().inbox（私訊串流失敗時為 null，呼叫端改用輪詢）
 * 連不上（未登入、後端故障、瀏覽器不支援）時 connected 為 false，呼叫端改用輪詢。
 */
export type RealtimeState = {
  connected: boolean;
  /** 尚未收到時為 null。 */
  unread: number | null;
  /** 首頁比 sinceId 新的項目數；20 表示 20 以上。 */
  homeNew: number;
  /** 目前訂閱的列表比 sinceId 新的項目數；20 表示 20 以上。 */
  listNew: number;
  inbox: InboxState | null;
};

/** 私訊收件匣：latestMessageId、readVersion、changeVersion 改變時重新取得對話列表與目前的對話。 */
export type InboxState = {
  unread: number;
  latestMessageId: string;
  readVersion: string;
  changeVersion: string;
  requests: number;
  /** 正在輸入給你的人（groupId 為 "0" 是一對一，否則是在該群組中）；expireAt 是本機時間（收到時加上剩餘毫秒數）。 */
  typing: { userId: string; groupId: string; expireAt: number }[];
};

type InboxWire = Omit<InboxState, "typing"> & { typing?: { userId: string; groupId?: string; ttlMs: number }[] };

const INITIAL: RealtimeState = { connected: false, unread: null, homeNew: 0, listNew: 0, inbox: null };
const MIN_BACKOFF_MS = 5_000;
const MAX_BACKOFF_MS = 60_000;

let state = INITIAL;
const listeners = new Set<() => void>();
let users = 0;
let homeSince: bigint | null = null;
let homeWatchers = 0;
let listWatch: { id: bigint; since: bigint } | null = null;
let es: EventSource | null = null;
let retryTimer: ReturnType<typeof setTimeout> | undefined;
let backoff = MIN_BACKOFF_MS;

function set(patch: Partial<RealtimeState>) {
  state = { ...state, ...patch };
  listeners.forEach((l) => l());
}

function url() {
  const params = new URLSearchParams();
  if (homeSince !== null) params.set("home_since", String(homeSince));
  if (listWatch !== null) {
    params.set("list", String(listWatch.id));
    params.set("list_since", String(listWatch.since));
  }
  const q = params.toString();
  return q ? `/api/events?${q}` : "/api/events";
}

let connectQueued = false;

/** 在同一輪中多次要求（例如首頁掛載時兩個 effect）只建立一次連線。 */
function scheduleConnect() {
  if (connectQueued) return;
  connectQueued = true;
  queueMicrotask(() => {
    connectQueued = false;
    connect();
  });
}

function connect() {
  disconnect();
  if (users === 0 || typeof EventSource === "undefined") return;
  const source = new EventSource(url());
  es = source;
  source.onopen = () => {
    backoff = MIN_BACKOFF_MS;
    set({ connected: true });
  };
  source.addEventListener("unread", (e) => set({ unread: (JSON.parse(e.data) as { count: number }).count }));
  source.addEventListener("home", (e) => set({ homeNew: (JSON.parse(e.data) as { newItemCount: number }).newItemCount }));
  source.addEventListener("list", (e) => set({ listNew: (JSON.parse(e.data) as { newItemCount: number }).newItemCount }));
  // 列表串流失敗（例如看不到列表）：不顯示新貼文數，其他即時更新照常
  source.addEventListener("list-closed", () => set({ listNew: 0 }));
  source.addEventListener("inbox", (e) => {
    const { typing = [], ...rest } = JSON.parse(e.data) as InboxWire;
    const now = Date.now();
    set({ inbox: { ...rest, typing: typing.map((t) => ({ userId: t.userId, groupId: t.groupId ?? "0", expireAt: now + t.ttlMs })) } });
  });
  source.addEventListener("inbox-closed", () => set({ inbox: null }));
  source.onerror = () => {
    // CONNECTING：串流正常結束或斷線，瀏覽器自動重連（保持 connected，避免輪詢來回切換）。
    // CLOSED：伺服器回了錯誤狀態碼（未登入、後端故障），瀏覽器不再重連：改用輪詢，稍後自行重試。
    if (source.readyState !== EventSource.CLOSED) return;
    set({ connected: false, inbox: null });
    es = null;
    retryTimer = setTimeout(connect, backoff);
    backoff = Math.min(backoff * 2, MAX_BACKOFF_MS);
  };
}

function disconnect() {
  clearTimeout(retryTimer);
  es?.close();
  es = null;
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

const getSnapshot = () => state;
const getServerSnapshot = () => INITIAL;

/** 讀取即時狀態；enabled 時（已登入）確保連線存在。 */
export function useRealtime(enabled: boolean): RealtimeState {
  useEffect(() => {
    if (!enabled) return;
    if (users++ === 0) scheduleConnect();
    return () => {
      if (--users === 0) {
        disconnect();
        state = INITIAL;
        listeners.forEach((l) => l());
      }
    };
  }, [enabled]);
  return useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);
}

/**
 * 首頁新貼文數。sinceId 是目前顯示的最新一則（沒有貼文時為 0n）；undefined 表示還沒載入，不訂閱。
 * sinceId 改變（例如載入了新貼文）時重新連線，數量歸零。
 */
export function useHomeNewCount(sinceId: bigint | undefined): number {
  const { homeNew } = useRealtime(sinceId !== undefined);
  useEffect(() => {
    if (sinceId === undefined) return;
    homeWatchers++;
    homeSince = sinceId;
    set({ homeNew: 0 });
    scheduleConnect();
    return () => {
      if (--homeWatchers === 0) {
        homeSince = null;
        set({ homeNew: 0 });
        if (users > 0) scheduleConnect();
      }
    };
  }, [sinceId]);
  return sinceId === undefined ? 0 : homeNew;
}

/**
 * 列表新貼文數。sinceId 是目前顯示的最新一則（沒有貼文時為 0n）；undefined 表示還沒載入或未登入，不訂閱。
 * 同一時間只訂閱一個列表；listId 或 sinceId 改變時重新連線，數量歸零。
 */
export function useListNewCount(listId: bigint, sinceId: bigint | undefined): number {
  const { listNew } = useRealtime(sinceId !== undefined);
  useEffect(() => {
    if (sinceId === undefined) return;
    const watch = { id: listId, since: sinceId };
    listWatch = watch;
    set({ listNew: 0 });
    scheduleConnect();
    return () => {
      if (listWatch === watch) {
        listWatch = null;
        set({ listNew: 0 });
        if (users > 0) scheduleConnect();
      }
    };
  }, [listId, sinceId]);
  return sinceId === undefined ? 0 : listNew;
}
