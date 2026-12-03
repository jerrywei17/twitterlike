"use client";

import { ErrorView } from "@/components/error-view";
import { AppShell } from "@/features/shell/app-shell";

export default function Error(props: { error: unknown; retry: () => void }) {
  return (
    <AppShell>
      <ErrorView {...props} />
    </AppShell>
  );
}
