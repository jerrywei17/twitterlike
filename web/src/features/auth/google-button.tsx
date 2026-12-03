"use client";

import Script from "next/script";
import { useEffect, useRef, useState, useTransition } from "react";
import { useTheme } from "next-themes";

import { FormError } from "@/components/ui/input";
import { prepareGoogleSignIn } from "@/lib/session/actions";

const GIS_SRC = "https://accounts.google.com/gsi/client";

// Google Identity Services 用到的部分
type Gis = {
  initialize(opts: {
    client_id: string;
    nonce: string;
    callback: (res: { credential: string }) => void;
    ux_mode?: "popup";
    use_fedcm_for_button?: boolean;
    context?: "signin" | "signup" | "use";
  }): void;
  renderButton(el: HTMLElement, opts: Record<string, string | number>): void;
};
declare global {
  interface Window {
    google?: { accounts: { id: Gis } };
  }
}

/**
 * Google 登入按鈕（Google Identity Services 的官方按鈕）。
 * 取得 ID token 後交給 onCredential（呼叫 Server Action）；nonce 由 server 產生並存在 httpOnly cookie。
 */
export function GoogleButton({
  clientId,
  text = "continue_with",
  context = "signin",
  onCredential,
}: {
  /** 由 server 在執行期讀取後傳入（見 WithGoogleClientId） */
  clientId: string;
  text?: "continue_with" | "signin_with" | "signup_with";
  context?: "signin" | "signup" | "use";
  onCredential: (credential: string) => Promise<{ error?: string } | void>;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState<string>();
  const [pending, startTransition] = useTransition();
  const { resolvedTheme } = useTheme();
  // callback 由 GIS 保存；用 ref 讓它永遠呼叫最新的 onCredential
  const onCredentialRef = useRef(onCredential);
  useEffect(() => {
    onCredentialRef.current = onCredential;
  });

  useEffect(() => {
    const el = ref.current;
    const gis = window.google?.accounts.id;
    if (!loaded || !el || !gis) return;
    let cancelled = false;
    void prepareGoogleSignIn().then((nonce) => {
      if (cancelled) return;
      gis.initialize({
        client_id: clientId,
        nonce,
        context,
        ux_mode: "popup",
        use_fedcm_for_button: true,
        callback: ({ credential }) =>
          startTransition(async () => {
            setError(undefined);
            const res = await onCredentialRef.current(credential);
            if (res?.error) setError(res.error);
          }),
      });
      el.replaceChildren();
      gis.renderButton(el, {
        type: "standard",
        theme: resolvedTheme === "dark" ? "filled_black" : "outline",
        size: "large",
        shape: "pill",
        text,
        locale: "zh-TW",
        width: el.clientWidth || 320,
      });
    });
    return () => {
      cancelled = true;
    };
  }, [loaded, clientId, context, text, resolvedTheme]);

  return (
    <div className="flex flex-col gap-2" aria-busy={pending || undefined}>
      <Script src={GIS_SRC} strategy="afterInteractive" onReady={() => setLoaded(true)} />
      {/* 高度與 GIS 的 large 按鈕相同，載入前先佔位避免版面跳動 */}
      <div ref={ref} className={pending ? "pointer-events-none h-11 opacity-50" : "h-11"} />
      <FormError>{error}</FormError>
    </div>
  );
}
