import type { Metadata } from "next";
import { Suspense } from "react";

import { CredentialsForm } from "@/features/auth/credentials-form";

export const metadata: Metadata = { title: "註冊" };

export default function SignupPage() {
  return (
    <>
      <h1 className="text-display">建立帳號</h1>
      <Suspense>
        <CredentialsForm mode="signup" />
      </Suspense>
    </>
  );
}
