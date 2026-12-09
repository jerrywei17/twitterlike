import type { Metadata } from "next";
import { Suspense } from "react";

import { CredentialsForm } from "@/features/auth/credentials-form";
import { WithGoogleClientId } from "@/features/auth/google-config";
import { GoogleSignIn } from "@/features/auth/google-sign-in";

export const metadata: Metadata = { title: "註冊" };

export default function SignupPage() {
  return (
    <>
      <h1 className="text-display">建立帳號</h1>
      {/* Google client ID 在請求時讀取（同一個映像可部署到各環境） */}
      <Suspense>
        <WithGoogleClientId>{(id) => <GoogleSignIn mode="signup" clientId={id} />}</WithGoogleClientId>
      </Suspense>
      <Suspense>
        <CredentialsForm mode="signup" />
      </Suspense>
    </>
  );
}
