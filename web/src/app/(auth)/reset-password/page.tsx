import type { Metadata } from "next";
import { Suspense } from "react";

import { ResetPasswordForm } from "@/features/auth/password-reset";

// 網址帶有重設 token：不要隨 Referer 送到其他網站，也不要被搜尋引擎收錄。
export const metadata: Metadata = { title: "重設密碼", referrer: "no-referrer", robots: { index: false } };

export default function ResetPasswordPage() {
  return (
    <>
      <h1 className="text-display">設定新密碼</h1>
      {/* token 在網址查詢字串，屬於請求期資料 */}
      <Suspense>
        <ResetPasswordForm />
      </Suspense>
    </>
  );
}
