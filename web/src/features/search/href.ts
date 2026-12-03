/** 搜尋結果的分頁：貼文（預設）或使用者。 */
export type SearchTab = "tweets" | "users";

/** 與後端一致：查詢字串最多 100 個字元。 */
export const MAX_QUERY = 100;

export function parseTab(f: string | null | undefined): SearchTab {
  return f === "users" ? "users" : "tweets";
}

/** 搜尋頁網址；貼文是預設分頁，不帶 f。 */
export function searchHref(q: string, tab: SearchTab = "tweets"): string {
  const p = new URLSearchParams({ q: q.trim() });
  if (tab === "users") p.set("f", "users");
  return `/search?${p}`;
}
