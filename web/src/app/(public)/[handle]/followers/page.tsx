import type { Metadata } from "next";

import { FollowPage } from "@/features/profile/follow-page";

export const metadata: Metadata = { title: "跟隨者", robots: { index: false } };

export default function Page({ params }: PageProps<"/[handle]/followers">) {
  return <FollowPage params={params} kind="followers" />;
}
