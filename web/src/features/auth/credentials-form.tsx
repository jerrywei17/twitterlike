"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useActionState } from "react";

import { Button } from "@/components/ui/button";
import { FormError, Input, Label } from "@/components/ui/input";
import { login, register, type FormState } from "@/lib/session/actions";
import { useSessionChange } from "@/features/session/use-session-change";

const modes = {
  login: {
    action: login,
    submit: "登入",
    pending: "登入中…",
    passwordAutoComplete: "current-password",
    switchText: "還沒有帳號？",
    switchLink: { href: "/signup", label: "註冊" },
  },
  signup: {
    action: register,
    submit: "建立帳號",
    pending: "建立中…",
    passwordAutoComplete: "new-password",
    switchText: "已經有帳號？",
    switchLink: { href: "/login", label: "登入" },
  },
} as const;

export function CredentialsForm({ mode }: { mode: keyof typeof modes }) {
  const m = modes[mode];
  const params = useSearchParams();
  const next = params.get("next") ?? "";
  const [state, formAction, pending] = useActionState<FormState, FormData>(m.action, undefined);
  useSessionChange(state?.next);

  return (
    <form action={formAction} className="flex flex-col gap-4">
      {mode === "login" && params.get("reset") === "1" && !state && (
        <p role="status" className="rounded-md bg-muted px-3 py-2 text-body-sm">
          密碼已更新，請用新密碼登入。
        </p>
      )}
      <input type="hidden" name="next" value={next} />
      <div className="flex flex-col gap-2">
        <Label htmlFor="email">Email</Label>
        <Input id="email" name="email" type="email" autoComplete="email" required defaultValue={state?.email} />
      </div>
      <div className="flex flex-col gap-2">
        <div className="flex items-baseline justify-between">
          <Label htmlFor="password">密碼</Label>
          {mode === "login" && (
            <Link href="/forgot-password" className="text-body-sm text-link hover:underline">
              忘記密碼？
            </Link>
          )}
        </div>
        <Input id="password" name="password" type="password" autoComplete={m.passwordAutoComplete} required minLength={8} maxLength={128} />
        {mode === "signup" && <p className="text-caption text-muted-foreground">至少 8 個字元。</p>}
      </div>
      <FormError>{state?.error}</FormError>
      <Button type="submit" size="lg" disabled={pending || !!state?.next}>
        {pending ? m.pending : m.submit}
      </Button>
      <p className="text-body-sm text-muted-foreground">
        {m.switchText}
        <Link
          href={next ? `${m.switchLink.href}?next=${encodeURIComponent(next)}` : m.switchLink.href}
          className="ml-1 text-link hover:underline"
        >
          {m.switchLink.label}
        </Link>
      </p>
    </form>
  );
}
