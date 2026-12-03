"use client";

import { useMutation } from "@connectrpc/connect-query";
import Link from "next/link";
import { useActionState, useState } from "react";

import { AuthService } from "@/gen/twitterlike/auth/v1/auth_pb";
import { errorMessage } from "@/lib/api/errors";
import { verifyEmail, type VerifyState } from "@/lib/session/actions";
import { Button } from "@/components/ui/button";
import { FormError, Input, Label } from "@/components/ui/input";
import { useCurrentUser } from "@/features/session/current-user";
import { useSessionChange } from "@/features/session/use-session-change";

export function VerifyEmailForm() {
  const { account } = useCurrentUser();
  const [state, formAction, pending] = useActionState<VerifyState, FormData>(verifyEmail, undefined);
  useSessionChange(state?.next);
  const [sent, setSent] = useState(false);
  const resend = useMutation(AuthService.method.sendEmailVerification, { onSuccess: () => setSent(true) });

  if (account.emailVerified) {
    return (
      <div className="flex flex-col gap-4 p-6">
        <p className="text-body">你的 email 已經驗證完成。</p>
        <Link href="/home" className="text-link hover:underline">
          回到首頁
        </Link>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-6 p-6">
      <p className="text-body text-muted-foreground">
        我們已寄出 6 位數驗證碼到 <span className="text-foreground">{account.email}</span>。驗證後才能發文、按讚與追蹤。
      </p>
      <form action={formAction} className="flex flex-col gap-4">
        <div className="flex flex-col gap-2">
          <Label htmlFor="code">驗證碼</Label>
          <Input
            id="code"
            name="code"
            inputMode="numeric"
            autoComplete="one-time-code"
            pattern="\d{6}"
            maxLength={6}
            required
            className="tracking-widest"
          />
        </div>
        <FormError>{state?.error}</FormError>
        <Button type="submit" size="lg" disabled={pending}>
          {pending ? "驗證中…" : "驗證"}
        </Button>
      </form>
      <div className="flex flex-col gap-2">
        <Button variant="ghost" onClick={() => resend.mutate({})} disabled={resend.isPending}>
          重新寄送驗證碼
        </Button>
        {sent && <p className="text-body-sm text-success">已重新寄出。</p>}
        {resend.isError && <FormError>{errorMessage(resend.error)}</FormError>}
      </div>
    </div>
  );
}
