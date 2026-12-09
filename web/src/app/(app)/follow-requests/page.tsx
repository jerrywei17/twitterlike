import type { Metadata } from "next";

import { FollowRequestList } from "@/features/follow-requests/follow-requests";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "追蹤請求" };

export default function FollowRequestsPage() {
  return (
    <AppShell title="追蹤請求">
      <FollowRequestList />
    </AppShell>
  );
}
