import { notFound, redirect } from "next/navigation";
import { Suspense } from "react";

import { getProfile } from "@/features/profile/data";
import { FollowList, type FollowKind } from "@/features/profile/follow-list";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/** 跟隨者／跟隨中頁。清單只在瀏覽器取得（與「誰按讚」相同：變動頻繁、不需要被搜尋引擎收錄）。 */
export function FollowPage({ params, kind }: { params: Promise<{ handle: string }>; kind: FollowKind }) {
  return (
    <AppShell title={<Suspense fallback="個人檔案">{params.then(({ handle }) => `@${handle}`)}</Suspense>}>
      <Suspense fallback={<TweetSkeleton />}>
        <Resolved params={params} kind={kind} />
      </Suspense>
    </AppShell>
  );
}

async function Resolved({ params, kind }: { params: Promise<{ handle: string }>; kind: FollowKind }) {
  const { handle } = await params;
  const profile = await getProfile(handle);
  if (!profile) notFound();
  // handle 不分大小寫：導向正式寫法
  if (profile.handle !== handle) redirect(`/${profile.handle}/${kind}`);
  return <FollowList handle={profile.handle} userId={profile.userId} kind={kind} />;
}
