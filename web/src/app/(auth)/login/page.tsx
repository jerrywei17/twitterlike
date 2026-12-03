import type { Metadata } from "next";
import { Suspense } from "react";

import { CredentialsForm } from "@/features/auth/credentials-form";

export const metadata: Metadata = { title: "登入" };

export default function LoginPage() {
  return (
    <>
      <h1 className="text-display">登入</h1>
      {/* 表單讀取 ?next=，屬於請求期資料，放在 Suspense 內讓外框可預先產生 */}
      <Suspense>
        <CredentialsForm mode="login" />
      </Suspense>
    </>
  );
}
