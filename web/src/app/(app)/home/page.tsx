import type { Metadata } from "next";

import { AppShell } from "@/features/shell/app-shell";
import { HomeComposer } from "@/features/timeline/composer";
import { HomeTimeline } from "@/features/timeline/home-timeline";

export const metadata: Metadata = { title: "首頁" };

export default function HomePage() {
  return (
    <AppShell title="首頁">
      <HomeComposer />
      <HomeTimeline />
    </AppShell>
  );
}
