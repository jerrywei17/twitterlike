import type { Metadata } from "next";
import { Suspense } from "react";

import { WithGoogleClientId } from "@/features/auth/google-config";
import { SettingsView } from "@/features/settings/settings-view";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "設定" };

export default function SettingsPage() {
  return (
    <AppShell title="設定">
      {/* Google client ID 在請求時讀取；讀到之前先顯示不含「綁定 Google」的設定頁 */}
      <Suspense fallback={<SettingsView />}>
        <WithGoogleClientId fallback={<SettingsView />}>{(id) => <SettingsView googleClientId={id} />}</WithGoogleClientId>
      </Suspense>
    </AppShell>
  );
}
