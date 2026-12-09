"use client";

import { useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState, type ReactNode } from "react";

import { linkGoogle } from "@/lib/session/actions";
import { GoogleButton } from "@/features/auth/google-button";

import { useCurrentUser } from "@/features/session/current-user";
import { DeleteAccount } from "@/features/settings/delete-account";
import { AvatarField } from "@/features/settings/avatar-field";
import { BannerField } from "@/features/settings/banner-field";
import { HandleForm } from "@/features/settings/handle-form";
import { DirectMessageSettingsForm } from "@/features/settings/dm-settings-form";
import { PrivacyForm } from "@/features/settings/privacy-form";
import { ProfileForm } from "@/features/settings/profile-form";

const providerNames: Record<string, string> = { google: "Google" };

/** @param googleClientId 由 server 在執行期讀取；未設定時不提供綁定 Google */
export function SettingsView({ googleClientId }: { googleClientId?: string }) {
  const { account } = useCurrentUser();
  const locked = !account.emailVerified;
  return (
    <div className="divide-y">
      {locked && (
        <p className="px-4 py-3 text-body-sm text-muted-foreground">
          驗證 email 後才能修改個人檔案。
          <Link href="/verify-email" className="ml-1 text-link hover:underline">
            前往驗證
          </Link>
        </p>
      )}
      <Section title="個人檔案">
        <BannerField disabled={locked} />
        <AvatarField disabled={locked} />
        <ProfileForm disabled={locked} />
      </Section>
      <Section title="使用者名稱">
        <HandleForm disabled={locked} />
      </Section>
      <Section title="帳號">
        <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-body">
          <dt className="text-muted-foreground">Email</dt>
          <dd className="min-w-0 truncate">
            {account.email}
            <span className="ml-2 text-body-sm text-muted-foreground">{account.emailVerified ? "已驗證" : "未驗證"}</span>
          </dd>
          <dt className="text-muted-foreground">登入方式</dt>
          <dd>
            {[account.hasPassword && "密碼", ...account.linkedProviders.map((p) => providerNames[p] ?? p)].filter(Boolean).join("、")}
          </dd>
        </dl>
        {googleClientId && <LinkGoogle clientId={googleClientId} linked={account.linkedProviders.includes("google")} />}
      </Section>
      <Section title="隱私">
        <PrivacyForm disabled={locked} />
      </Section>
      <Section title="私訊">
        <DirectMessageSettingsForm disabled={locked} />
      </Section>
      <Section title="封鎖與靜音">
        <ul className="flex flex-col gap-2 text-body">
          <li>
            <Link href="/settings/blocked" className="text-link hover:underline">
              封鎖的帳號
            </Link>
          </li>
          <li>
            <Link href="/settings/muted" className="text-link hover:underline">
              靜音的帳號
            </Link>
          </li>
        </ul>
      </Section>
      <Section title="刪除帳號">
        <DeleteAccount googleClientId={googleClientId} />
      </Section>
    </div>
  );
}

/** 綁定 Google：之後可以用 Google 登入同一個帳號。 */
function LinkGoogle({ clientId, linked }: { clientId: string; linked: boolean }) {
  const queryClient = useQueryClient();
  const [done, setDone] = useState(false);
  if (done)
    return (
      <p role="status" className="text-body-sm text-muted-foreground">
        已綁定 Google。
      </p>
    );
  if (linked) return null;
  return (
    <div className="flex flex-col gap-2">
      <p className="text-body-sm text-muted-foreground">綁定 Google 帳號後，也可以用 Google 登入。</p>
      <div className="max-w-80">
        <GoogleButton
          clientId={clientId}
          context="use"
          onCredential={async (credential) => {
            const res = await linkGoogle(credential);
            if (!res.error) {
              setDone(true);
              // 帳號資訊（登入方式、email 驗證狀態）已改變
              await queryClient.invalidateQueries({
                predicate: (q) => (q.queryKey[1] as { methodName?: string })?.methodName === "GetAccount",
              });
            }
            return res;
          }}
        />
      </div>
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-4 px-4 py-5" aria-label={title}>
      <h2 className="text-title">{title}</h2>
      {children}
    </section>
  );
}
