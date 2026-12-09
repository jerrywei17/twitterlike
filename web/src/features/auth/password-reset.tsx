"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useActionState, useState } from "react";

import { Button } from "@/components/ui/button";
import { FormError, Input, Label } from "@/components/ui/input";
import { requestPasswordReset, resetPassword, type ResetRequestState, type ResetState } from "@/lib/session/actions";
import { useSessionChange } from "@/features/session/use-session-change";

/** 輸入 email 寄出重設連結。 */
export function ForgotPasswordForm() {
  const [state, formAction, pending] = useActionState<ResetRequestState, FormData>(requestPasswordReset, undefined);

  if (state?.sentTo)
    return (
      <div role="status" className="flex flex-col gap-3 text-body">
        <p>
          如果 <span className="font-semibold">{state.sentTo}</span> 有註冊帳號，我們已經寄出重設密碼的連結。
        </p>
        <p className="text-body-sm text-muted-foreground">連結 1 小時內有效，只能使用一次。沒收到的話請檢查垃圾郵件匣。</p>
        <Link href="/login" className="text-body-sm text-link hover:underline">
          回到登入
        </Link>
      </div>
    );

  return (
    <form action={formAction} className="flex flex-col gap-4">
      <p className="text-body-sm text-muted-foreground">輸入註冊時使用的 email，我們會寄送重設密碼的連結給你。</p>
      <div className="flex flex-col gap-2">
        <Label htmlFor="email">Email</Label>
        <Input id="email" name="email" type="email" autoComplete="email" required defaultValue={state?.email} />
      </div>
      <FormError>{state?.error}</FormError>
      <Button type="submit" size="lg" disabled={pending}>
        {pending ? "寄送中…" : "寄送重設連結"}
      </Button>
      <Link href="/login" className="text-body-sm text-link hover:underline">
        回到登入
      </Link>
    </form>
  );
}

/** 以信中連結（?token=）設定新密碼。 */
export function ResetPasswordForm() {
  const token = useSearchParams().get("token") ?? "";
  const [state, formAction, pending] = useActionState<ResetState, FormData>(resetPassword, undefined);
  const [mismatch, setMismatch] = useState(false);
  useSessionChange(state?.next);

  if (!token || state?.invalidLink)
    return (
      <div role="alert" className="flex flex-col gap-3 text-body">
        <p>這個重設連結無效或已過期。</p>
        <Link href="/forgot-password" className="text-body-sm text-link hover:underline">
          重新申請重設密碼
        </Link>
      </div>
    );

  return (
    <form
      action={formAction}
      // 送出後 React 會清空表單；不一致時在送出前就擋下，避免使用者重打兩次
      onSubmit={(e) => {
        const f = new FormData(e.currentTarget);
        const bad = f.get("password") !== f.get("confirm");
        setMismatch(bad);
        if (bad) e.preventDefault();
      }}
      className="flex flex-col gap-4"
    >
      <input type="hidden" name="token" value={token} />
      <div className="flex flex-col gap-2">
        <Label htmlFor="password">新密碼</Label>
        <Input id="password" name="password" type="password" autoComplete="new-password" required minLength={8} maxLength={128} />
        <p className="text-caption text-muted-foreground">至少 8 個字元。完成後所有裝置都會被登出。</p>
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="confirm">確認新密碼</Label>
        <Input id="confirm" name="confirm" type="password" autoComplete="new-password" required minLength={8} maxLength={128} />
      </div>
      <FormError>{mismatch ? "兩次輸入的密碼不一致。" : state?.error}</FormError>
      <Button type="submit" size="lg" disabled={pending || !!state?.next}>
        {pending ? "設定中…" : "設定新密碼"}
      </Button>
    </form>
  );
}
