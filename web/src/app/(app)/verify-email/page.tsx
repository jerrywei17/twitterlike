import type { Metadata } from "next";

import { AppShell } from "@/features/shell/app-shell";
import { VerifyEmailForm } from "@/features/auth/verify-email-form";

export const metadata: Metadata = { title: "驗證 email" };

export default function VerifyEmailPage() {
  return (
    <AppShell title="驗證 email">
      <VerifyEmailForm />
    </AppShell>
  );
}
