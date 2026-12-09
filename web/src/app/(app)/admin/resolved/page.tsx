import type { Metadata } from "next";

import { AdminCases } from "@/features/moderation/admin-cases";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "管理：已處理", robots: { index: false } };

export default function AdminResolvedPage() {
  return (
    <AppShell title="管理">
      <AdminCases status="resolved" />
    </AppShell>
  );
}
