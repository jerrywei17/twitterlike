import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { Suspense } from "react";

import { getProfilePage } from "@/features/profile/data";
import { ProfileView } from "@/features/profile/profile-view";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

export async function generateMetadata({ params }: PageProps<"/[handle]">): Promise<Metadata> {
  const data = await getProfilePage((await params).handle);
  if (!data) return { title: "找不到這個帳號" };
  const { profile } = data;
  const title = `${profile.displayName || profile.handle} (@${profile.handle})`;
  return {
    title,
    description: profile.bio || undefined,
    openGraph: {
      title,
      description: profile.bio || undefined,
      type: "profile",
      images: profile.avatarUrl ? [profile.avatarUrl] : undefined,
    },
  };
}

export default function ProfilePage({ params }: PageProps<"/[handle]">) {
  return (
    <AppShell title={<Suspense fallback="個人檔案">{params.then(({ handle }) => `@${handle}`)}</Suspense>}>
      <Suspense fallback={<TweetSkeleton />}>
        <Profile params={params} />
      </Suspense>
    </AppShell>
  );
}

async function Profile({ params }: { params: PageProps<"/[handle]">["params"] }) {
  const data = await getProfilePage((await params).handle);
  if (!data) notFound();
  return <ProfileView initial={data} />;
}
