"use client";

import { useSearchParams } from "next/navigation";
import { useState } from "react";

import { signInWithGoogle } from "@/lib/session/actions";
import { useSessionChange } from "@/features/session/use-session-change";
import { GoogleButton } from "@/features/auth/google-button";

/** 登入／註冊頁的「使用 Google 帳號繼續」與分隔線。 */
export function GoogleSignIn({ mode, clientId }: { mode: "login" | "signup"; clientId: string }) {
  const next = useSearchParams().get("next") ?? "";
  const [target, setTarget] = useState<string>();
  useSessionChange(target);
  return (
    <>
      <GoogleButton
        clientId={clientId}
        context={mode === "signup" ? "signup" : "signin"}
        text={mode === "signup" ? "signup_with" : "continue_with"}
        onCredential={async (credential) => {
          const res = await signInWithGoogle(credential, next);
          if (res.next) setTarget(res.next);
          return res;
        }}
      />
      <div className="flex items-center gap-3 text-caption text-muted-foreground" role="separator">
        <span className="h-px flex-1 bg-border" />或<span className="h-px flex-1 bg-border" />
      </div>
    </>
  );
}
