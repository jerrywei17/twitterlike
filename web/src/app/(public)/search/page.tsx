import type { Metadata } from "next";
import { Suspense } from "react";

import { SearchBox, SearchResults } from "@/features/search/search-view";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

// 結果只在瀏覽器取得（依讀者過濾封鎖、變動頻繁），搜尋結果頁不給搜尋引擎收錄。
export const metadata: Metadata = { title: "搜尋", robots: { index: false } };

export default function SearchPage() {
  return (
    <AppShell
      title={
        <Suspense>
          <SearchBox />
        </Suspense>
      }
    >
      <Suspense fallback={<TweetSkeleton />}>
        <SearchResults />
      </Suspense>
    </AppShell>
  );
}
