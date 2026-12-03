"use client";

import { Bell, Bookmark, Home, List as ListIcon, LogOut, Mail, Search, Settings, User } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useQueryClient } from "@tanstack/react-query";
import { Suspense, useState, useTransition, type ReactNode } from "react";

import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/cn";
import { logout } from "@/lib/session/actions";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { useUnreadConversations } from "@/features/messages/inbox";
import { useUnreadCount } from "@/features/notifications/unread-count";
import { SuggestedUsers } from "@/features/suggestions/suggested-users";

/**
 * 全站外框：寬螢幕左側導覽列（lg 以上右側另有推薦追蹤）、窄螢幕底部導覽列（RWD）。
 * 公開頁與需登入頁共用；未登入時顯示登入／註冊。
 * fill：內容區是直向 flex，子元素可用 flex-1 填滿剩下的高度（例如底部固定輸入框的對話頁）。
 * 導覽列依目前路徑標示所在頁面；動態路由（/[handle]）的路徑要到請求時才知道，所以導覽列放在 Suspense 內，外框仍可預先產生。
 */
export function AppShell({ title, fill, children }: { title?: ReactNode; fill?: boolean; children: ReactNode }) {
  return (
    <div className="mx-auto flex min-h-dvh max-w-7xl justify-center">
      <header className="sticky top-0 hidden h-dvh w-20 shrink-0 flex-col items-center gap-2 px-2 py-3 sm:flex xl:w-64 xl:items-stretch">
        <Suspense>
          <SideNav />
        </Suspense>
      </header>

      <main className={cn("min-h-dvh w-full max-w-[600px] border-x pb-16 sm:pb-0", fill && "flex flex-col")}>
        {title && <div className="sticky top-0 z-10 border-b bg-background/85 px-4 py-3 text-title backdrop-blur">{title}</div>}
        {children}
      </main>

      <Suspense>
        <Sidebar />
      </Suspense>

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
  const unread = useUnreadCount(user !== null);
  const unreadMessages = useUnreadConversations(user !== null);
  if (!user) return null;
  return [
    { href: "/home", label: "首頁", icon: Home, badge: 0, mobile: true },
    { href: "/search", label: "搜尋", icon: Search, badge: 0, mobile: true },
    { href: "/notifications", label: "通知", icon: Bell, badge: unread, mobile: true },
    { href: "/messages", label: "訊息", icon: Mail, badge: unreadMessages, unit: "個對話", mobile: true },
    // 窄螢幕的底部導覽列放不下：改放在帳號選單中
    { href: "/bookmarks", label: "書籤", icon: Bookmark, badge: 0, mobile: false },
    { href: "/lists", label: "列表", icon: ListIcon, badge: 0, mobile: false },
    { href: `/${user.profile.handle}`, label: "個人檔案", icon: User, badge: 0, mobile: true },
    { href: "/settings", label: "設定", icon: Settings, badge: 0, mobile: false },
  ];
}

/** 圖示右上角的未讀數。 */
function NavIcon({ icon: Icon, badge, active }: { icon: typeof Home; badge: number; active?: boolean }) {
  return (
    <span className="relative">
      <Icon className={cn("size-icon-lg", active && "text-primary sm:text-current")} aria-hidden />
      {badge > 0 && (
        <span className="absolute -top-1.5 -right-2 min-w-4.5 rounded-full bg-primary px-1 text-center text-caption leading-4.5 font-bold text-primary-foreground">
          {badge > 99 ? "99+" : badge}
        </span>
      )}
    </span>
  );
}

function navLabel(label: string, badge: number, unit = "則") {
  return badge > 0 ? `${label}（${badge} ${unit}未讀）` : label;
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
        {items?.map(({ href, label, icon, badge, unit }) => (
          <Link
            key={href}
            href={href}
            aria-label={navLabel(label, badge, unit)}
            aria-current={pathname === href ? "page" : undefined}
            className={cn(
              "flex items-center gap-4 rounded-full p-3 text-title font-normal hover:bg-muted xl:pr-6",
              pathname === href && "font-bold",
            )}
          >
            <NavIcon icon={icon} badge={badge} />
            <span className="hidden xl:inline" aria-hidden>
              {label}
            </span>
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
  return (
    <>
      {items
        .filter((i) => i.mobile)
        .map(({ href, label, icon, badge, unit }) => (
          <Link
            key={href}
            href={href}
            aria-label={navLabel(label, badge, unit)}
            aria-current={pathname === href ? "page" : undefined}
            className="p-3"
          >
            <NavIcon icon={icon} badge={badge} active={pathname === href} />
          </Link>
        ))}
      <MobileAccountMenu />
    </>
  );
}

function useLogout() {
  const queryClient = useQueryClient();
  const [pending, startTransition] = useTransition();
  const run = () =>
    startTransition(async () => {
      await logout();
      queryClient.clear();
      // 刻意整頁重新載入（而非 router.push），確保不留任何上一個身分的狀態。
      // eslint-disable-next-line @next/next/no-location-assign-relative-destination
      window.location.assign("/login");
    });
  return { logout: run, pending };
}

/** 窄螢幕的帳號選單：點頭像打開，有書籤、列表、設定與登出。 */
function MobileAccountMenu() {
  const user = useOptionalCurrentUser()!;
  const name = user.profile.displayName || user.profile.handle;
  const [open, setOpen] = useState(false);
  const { logout, pending } = useLogout();
  return (
    <div className="relative">
      <button type="button" aria-label="帳號選單" aria-expanded={open} onClick={() => setOpen((o) => !o)} className="p-2">
        <Avatar src={user.profile.avatarUrl} name={name} size="sm" />
      </button>
      {open && (
        <>
          <div className="fixed inset-0" onClick={() => setOpen(false)} aria-hidden />
          <div role="menu" className="absolute right-0 bottom-full mb-2 w-56 rounded-lg border bg-background p-1 shadow-popover">
            <p className="truncate px-3 py-2 text-body-sm text-muted-foreground">@{user.profile.handle}</p>
            <Link
              href="/bookmarks"
              role="menuitem"
              onClick={() => setOpen(false)}
              className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-body hover:bg-muted"
            >
              <Bookmark className="size-icon-md" aria-hidden />
              書籤
            </Link>
            <Link
              href="/lists"
              role="menuitem"
              onClick={() => setOpen(false)}
              className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-body hover:bg-muted"
            >
              <ListIcon className="size-icon-md" aria-hidden />
              列表
            </Link>
            <Link
              href="/settings"
              role="menuitem"
              onClick={() => setOpen(false)}
              className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-body hover:bg-muted"
            >
              <Settings className="size-icon-md" aria-hidden />
              設定
            </Link>
            <button
              type="button"
              role="menuitem"
              onClick={logout}
              disabled={pending}
              className="flex w-full items-center gap-2 rounded-md px-3 py-2 text-body hover:bg-muted disabled:opacity-60"
            >
              <LogOut className="size-icon-md" aria-hidden />
              登出
            </button>
          </div>
        </>
      )}
    </div>
  );
}

function AccountMenu() {
  const user = useOptionalCurrentUser()!;
  const name = user.profile.displayName || user.profile.handle;
  const { logout: onLogout, pending } = useLogout();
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

/** 右側欄（lg 以上、已登入）：推薦追蹤。推薦追蹤頁本身不顯示。 */
function Sidebar() {
  const user = useOptionalCurrentUser();
  const pathname = usePathname();
  if (!user || pathname === "/connect") return null;
  return (
    <aside className="sticky top-0 hidden h-dvh w-80 shrink-0 overflow-y-auto px-4 py-3 lg:block">
      <SuggestedUsers limit={3} moreHref="/connect" hideWhenEmpty className="overflow-hidden rounded-lg border" />
    </aside>
  );
}

export function ShellSkeleton() {
  return (
    <div className="mx-auto flex min-h-dvh max-w-7xl justify-center" aria-busy aria-label="載入中">
      <div className="hidden w-20 shrink-0 sm:block xl:w-64" />
      <div className="min-h-dvh w-full max-w-[600px] border-x" />
    </div>
  );
}
