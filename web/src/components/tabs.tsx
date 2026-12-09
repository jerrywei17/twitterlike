import Link from "next/link";

import { cn } from "@/lib/cn";

/** 以連結切換的分頁列（每個分頁是一個網址；以 replace 導覽，不堆疊瀏覽紀錄）。 */
export function LinkTabs({
  label,
  tabs,
  current,
}: {
  label: string;
  tabs: { href: string; label: string; key: string }[];
  current: string;
}) {
  return (
    <nav className="flex border-b" aria-label={label}>
      {tabs.map((t) => (
        <Link
          key={t.key}
          href={t.href}
          replace
          aria-current={t.key === current ? "page" : undefined}
          className={cn(
            "flex-1 py-3 text-center text-body hover:bg-muted",
            t.key === current ? "border-b-2 border-primary font-bold" : "text-muted-foreground",
          )}
        >
          {t.label}
        </Link>
      ))}
    </nav>
  );
}
