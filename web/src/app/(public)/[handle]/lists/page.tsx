import type { Metadata } from "next";
import { notFound, redirect } from "next/navigation";
import { Suspense } from "react";

import { getProfile } from "@/features/profile/data";
import { UserLists } from "@/features/lists/user-lists";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

export const metadata: Metadata = { title: "列表", robots: { index: false } };

/** 某位使用者擁有的列表。清單在瀏覽器取得（本人另外看得到私人列表）。 */
export default function Page({ params }: PageProps<"/[handle]/lists">) {
  return (
    <AppShell title={<Suspense fallback="個人檔案">{params.then(({ handle }) => `@${handle}`)}</Suspense>}>
      <Suspense fallback={<TweetSkeleton />}>
        <Resolved params={params} />
      </Suspense>
    </AppShell>
  );
}

async function Resolved({ params }: { params: Promise<{ handle: string }> }) {
  const { handle } = await params;
  const profile = await getProfile(handle);
  if (!profile) notFound();
  // handle 不分大小寫：導向正式寫法
  if (profile.handle !== handle) redirect(`/${profile.handle}/lists`);
  return <UserLists handle={profile.handle} userId={profile.userId} />;
}
