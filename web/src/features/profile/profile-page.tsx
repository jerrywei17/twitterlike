import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { Suspense } from "react";

import { getProfilePage } from "@/features/profile/data";
import { ProfileView, type ProfileTab } from "@/features/profile/profile-view";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

type Params = Promise<{ handle: string }>;

/** 個人頁（/[handle] 與 /[handle]/media）的 metadata。 */
export async function profileMetadata(params: Params, tab: ProfileTab): Promise<Metadata> {
  const data = await getProfilePage((await params).handle);
  if (!data) return { title: "找不到這個帳號" };
  const { profile } = data;
  const name = `${profile.displayName || profile.handle} (@${profile.handle})`;
  const title = tab === "media" ? `${name} 的媒體` : name;
  return {
    title,
    description: profile.bio || undefined,
    robots: tab === "media" ? { index: false } : undefined,
    openGraph: {
      title,
      description: profile.bio || undefined,
      type: "profile",
      images: profile.bannerUrl ? [profile.bannerUrl] : profile.avatarUrl ? [profile.avatarUrl] : undefined,
    },
  };
}

export function ProfilePage({ params, tab }: { params: Params; tab: ProfileTab }) {
  return (
    <AppShell title={<Suspense fallback="個人檔案">{params.then(({ handle }) => `@${handle}`)}</Suspense>}>
      <Suspense fallback={<TweetSkeleton />}>
        <Profile params={params} tab={tab} />
      </Suspense>
    </AppShell>
  );
}

async function Profile({ params, tab }: { params: Params; tab: ProfileTab }) {
  const data = await getProfilePage((await params).handle);
  if (!data) notFound();
  return <ProfileView initial={data} tab={tab} />;
}
