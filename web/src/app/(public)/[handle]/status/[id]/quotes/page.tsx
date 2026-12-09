import type { Metadata } from "next";

import { EngagementPage } from "@/features/status/engagement-page";

export const metadata: Metadata = { title: "引用", robots: { index: false } };

export default function Page({ params }: PageProps<"/[handle]/status/[id]/quotes">) {
  return <EngagementPage params={params} kind="quotes" />;
}
