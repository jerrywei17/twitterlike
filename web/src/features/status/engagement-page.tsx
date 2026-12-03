import { notFound } from "next/navigation";
import { Suspense } from "react";

import { parseTweetId } from "@/features/status/data";
import { EngagementList, type EngagementKind } from "@/features/status/engagement-list";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";
import { tweetHref } from "@/features/tweet/format";

const titles: Record<EngagementKind, string> = { likes: "喜歡的人", retweets: "轉推的人", quotes: "引用" };

/** 「誰按讚／轉推」、「誰引用」頁。名單與觀看者無關但變動頻繁，不做 SSR，只在瀏覽器取得。 */
export function EngagementPage({ params, kind }: { params: Promise<{ handle: string; id: string }>; kind: EngagementKind }) {
  return (
    <AppShell title={titles[kind]}>
      <Suspense fallback={<TweetSkeleton />}>
        <Resolved params={params} kind={kind} />
      </Suspense>
    </AppShell>
  );
}

async function Resolved({ params, kind }: { params: Promise<{ handle: string; id: string }>; kind: EngagementKind }) {
  const { handle, id } = await params;
  const tweetId = parseTweetId(id);
  if (tweetId === null) notFound();
  return <EngagementList basePath={tweetHref(handle, tweetId)} tweetId={tweetId} kind={kind} />;
}
