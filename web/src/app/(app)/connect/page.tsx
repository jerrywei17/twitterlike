import type { Metadata } from "next";

import { AppShell } from "@/features/shell/app-shell";
import { SuggestedUsers } from "@/features/suggestions/suggested-users";

export const metadata: Metadata = { title: "推薦追蹤" };

export default function ConnectPage() {
  return (
    <AppShell title="推薦追蹤">
      <SuggestedUsers limit={20} title={null} />
    </AppShell>
  );
}
