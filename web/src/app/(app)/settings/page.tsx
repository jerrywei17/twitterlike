import type { Metadata } from "next";

import { SettingsView } from "@/features/settings/settings-view";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "設定" };

export default function SettingsPage() {
  return (
    <AppShell title="設定">
      <SettingsView />
    </AppShell>
  );
}
