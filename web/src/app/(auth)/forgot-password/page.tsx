import type { Metadata } from "next";

import { ForgotPasswordForm } from "@/features/auth/password-reset";

export const metadata: Metadata = { title: "忘記密碼" };

export default function ForgotPasswordPage() {
  return (
    <>
      <h1 className="text-display">忘記密碼</h1>
      <ForgotPasswordForm />
    </>
  );
}
