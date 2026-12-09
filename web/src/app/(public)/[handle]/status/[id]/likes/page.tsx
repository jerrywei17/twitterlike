import type { Metadata } from "next";

import { EngagementPage } from "@/features/status/engagement-page";

export const metadata: Metadata = { title: "喜歡的人", robots: { index: false } };

export default function Page({ params }: PageProps<"/[handle]/status/[id]/likes">) {
  return <EngagementPage params={params} kind="likes" />;
}
