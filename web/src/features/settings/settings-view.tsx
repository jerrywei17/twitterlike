"use client";

import Link from "next/link";
import type { ReactNode } from "react";

import { useCurrentUser } from "@/features/session/current-user";
import { HandleForm } from "@/features/settings/handle-form";
import { ProfileForm } from "@/features/settings/profile-form";

const providerNames: Record<string, string> = { google: "Google" };

export function SettingsView() {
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
      </Section>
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
