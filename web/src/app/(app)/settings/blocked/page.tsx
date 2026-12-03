import type { Metadata } from "next";

import { HiddenUsers } from "@/features/settings/hidden-users";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "封鎖的帳號" };

export default function Page() {
  return (
    <AppShell title="封鎖的帳號">
      <HiddenUsers kind="blocked" />
    </AppShell>
  );
}
