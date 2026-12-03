"use client";

import { MoreHorizontal, type LucideIcon } from "lucide-react";
import { useState, type ReactNode } from "react";

import { cn } from "@/lib/cn";

export type MenuItem = {
  label: string;
  icon: LucideIcon;
  onSelect: () => void;
  destructive?: boolean;
  disabled?: boolean;
};

/**
 * 下拉選單，預設是「更多」（⋯）按鈕；children 可換掉按鈕內容。點選項目、點外面或按 Esc 會關閉。
 * 點擊不往外傳，避免觸發外層（例如貼文卡片）的點擊。items 在打開時才計算（例如需要查詢關係狀態時）。
 * @param align 選單與按鈕的哪一側對齊
 */
export function MoreMenu({
  label = "更多",
  items,
  onOpenChange,
  className,
  align = "end",
  children,
}: {
  label?: string;
  items: MenuItem[] | null;
  onOpenChange?: (open: boolean) => void;
  className?: string;
  align?: "start" | "end";
  children?: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const toggle = (v: boolean) => {
    setOpen(v);
    onOpenChange?.(v);
  };
  return (
    <div
      className="relative"
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        if (e.key === "Escape" && open) {
          e.stopPropagation();
          toggle(false);
        }
      }}
    >
      <button
        type="button"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => toggle(!open)}
        className={cn("rounded-full p-1.5 text-muted-foreground hover:bg-muted hover:text-primary", className)}
      >
        {children ?? <MoreHorizontal className="size-icon-md" aria-hidden />}
      </button>
      {open && (
        <>
          <div className="fixed inset-0 z-20" onClick={() => toggle(false)} aria-hidden />
          <div
            role="menu"
            className={cn(
              "absolute top-full z-30 mt-1 w-max min-w-48 max-w-[min(20rem,calc(100vw-2rem))] rounded-lg border bg-background p-1 shadow-popover",
              align === "end" ? "right-0" : "left-0",
            )}
          >
            {items === null ? (
              <p className="px-3 py-2 text-body-sm text-muted-foreground" aria-busy>
                載入中…
              </p>
            ) : (
              items.map((it) => (
                <button
                  key={it.label}
                  type="button"
                  role="menuitem"
                  disabled={it.disabled}
                  onClick={() => {
                    toggle(false);
                    it.onSelect();
                  }}
                  className={cn(
                    "flex w-full items-center gap-2 rounded-md px-3 py-2 text-left text-body font-bold hover:bg-muted disabled:opacity-60",
                    it.destructive && "text-destructive",
                  )}
                >
                  <it.icon className="size-icon-md shrink-0" aria-hidden />
                  <span className="min-w-0 truncate">{it.label}</span>
                </button>
              ))
            )}
          </div>
        </>
      )}
    </div>
  );
}
