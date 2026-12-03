"use client";

import { Bell, Home, LogOut, User } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useQueryClient } from "@tanstack/react-query";
import { Suspense, useTransition, type ReactNode } from "react";

import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/cn";
import { logout } from "@/lib/session/actions";
import { useOptionalCurrentUser } from "@/features/session/current-user";

/**
 * 全站外框：寬螢幕左側導覽列、窄螢幕底部導覽列（RWD）。
 * 公開頁與需登入頁共用；未登入時顯示登入／註冊。
 * 導覽列依目前路徑標示所在頁面；動態路由（/[handle]）的路徑要到請求時才知道，所以導覽列放在 Suspense 內，外框仍可預先產生。
 */
export function AppShell({ title, children }: { title?: ReactNode; children: ReactNode }) {
  return (
    <div className="mx-auto flex min-h-dvh max-w-6xl justify-center">
      <header className="sticky top-0 hidden h-dvh w-20 shrink-0 flex-col items-center gap-2 px-2 py-3 sm:flex xl:w-64 xl:items-stretch">
        <Suspense>
          <SideNav />
        </Suspense>
      </header>

      <main className="min-h-dvh w-full max-w-[600px] border-x pb-16 sm:pb-0">
        {title && <div className="sticky top-0 z-10 border-b bg-background/85 px-4 py-3 text-title backdrop-blur">{title}</div>}
        {children}
      </main>

      <nav className="fixed inset-x-0 bottom-0 z-10 flex h-14 items-center justify-around border-t bg-background sm:hidden">
        <Suspense>
          <BottomNav />
        </Suspense>
      </nav>
    </div>
  );
}

function useNavItems() {
  const user = useOptionalCurrentUser();
  if (!user) return null;
  return [
    { href: "/home", label: "首頁", icon: Home, disabled: false },
    { href: "/notifications", label: "通知", icon: Bell, disabled: true },
    { href: `/${user.profile.handle}`, label: "個人檔案", icon: User, disabled: false },
  ];
}

function SideNav() {
  const items = useNavItems();
  const pathname = usePathname();
  return (
    <>
      <Link href={items ? "/home" : "/"} className="mb-2 rounded-full px-3 py-2 text-title text-primary hover:bg-muted">
        <span className="xl:hidden">t</span>
        <span className="hidden xl:inline">twitterlike</span>
      </Link>
      <nav className="flex flex-col gap-1">
        {items?.map(({ href, label, icon: Icon, disabled }) => (
          <Link
            key={href}
            href={disabled ? "#" : href}
            aria-disabled={disabled}
            aria-current={pathname === href ? "page" : undefined}
            className={cn(
              "flex items-center gap-4 rounded-full p-3 text-title font-normal hover:bg-muted xl:pr-6",
              pathname === href && "font-bold",
              disabled && "pointer-events-none opacity-50",
            )}
          >
            <Icon className="size-icon-lg" aria-hidden />
            <span className="hidden xl:inline">{label}</span>
          </Link>
        ))}
      </nav>
      <div className="mt-auto">{items ? <AccountMenu /> : <GuestButtons />}</div>
    </>
  );
}

function BottomNav() {
  const items = useNavItems();
  const pathname = usePathname();
  if (!items) return <GuestButtons />;
  return items.map(({ href, label, icon: Icon, disabled }) => (
    <Link key={href} href={disabled ? "#" : href} aria-label={label} className={cn("p-3", disabled && "pointer-events-none opacity-50")}>
      <Icon className={cn("size-icon-lg", pathname === href && "text-primary")} aria-hidden />
    </Link>
  ));
}

function AccountMenu() {
  const user = useOptionalCurrentUser()!;
  const name = user.profile.displayName || user.profile.handle;
  const queryClient = useQueryClient();
  const [pending, startTransition] = useTransition();
  const onLogout = () =>
    startTransition(async () => {
      await logout();
      queryClient.clear();
      // 刻意整頁重新載入（而非 router.push），確保不留任何上一個身分的狀態。
      // eslint-disable-next-line @next/next/no-location-assign-relative-destination
      window.location.assign("/login");
    });
  return (
    <div className="flex items-center gap-3 rounded-full p-2 xl:p-3">
      <Avatar src={user.profile.avatarUrl} name={name} size="sm" />
      <div className="hidden min-w-0 flex-1 xl:block">
        <p className="truncate text-body-strong">{name}</p>
        <p className="truncate text-body-sm text-muted-foreground">@{user.profile.handle}</p>
      </div>
      <Button variant="ghost" size="icon" aria-label="登出" title="登出" onClick={onLogout} disabled={pending}>
        <LogOut className="size-icon-md" aria-hidden />
      </Button>
    </div>
  );
}

function GuestButtons() {
  const pathname = usePathname();
  const next = `?next=${encodeURIComponent(pathname)}`;
  return (
    <div className="flex gap-2 xl:flex-col">
      <Link href={`/login${next}`}>
        <Button variant="outline" className="w-full">
          登入
        </Button>
      </Link>
      <Link href={`/signup${next}`}>
        <Button className="w-full">註冊</Button>
      </Link>
    </div>
  );
}

export function ShellSkeleton() {
  return (
    <div className="mx-auto flex min-h-dvh max-w-6xl justify-center" aria-busy aria-label="載入中">
      <div className="hidden w-20 shrink-0 sm:block xl:w-64" />
      <div className="min-h-dvh w-full max-w-[600px] border-x" />
    </div>
  );
}
