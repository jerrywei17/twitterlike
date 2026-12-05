import type { Metadata } from "next";

import { AdminAudit } from "@/features/moderation/admin-audit";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "管理：稽核紀錄", robots: { index: false } };

export default async function AdminAuditPage({ searchParams }: { searchParams: Promise<{ user?: string | string[] }> }) {
  const { user } = await searchParams;
  return (
    <AppShell title="管理">
      <AdminAudit handle={typeof user === "string" ? user : undefined} />
    </AppShell>
  );
}
