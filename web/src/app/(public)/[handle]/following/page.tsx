import type { Metadata } from "next";

import { FollowPage } from "@/features/profile/follow-page";

export const metadata: Metadata = { title: "跟隨中", robots: { index: false } };

export default function Page({ params }: PageProps<"/[handle]/following">) {
  return <FollowPage params={params} kind="following" />;
}
