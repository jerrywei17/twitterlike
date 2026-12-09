"use client";

import { useEffect, useId, useRef, type ReactNode } from "react";

import { cn } from "@/lib/cn";

/**
 * 對話框，用原生 <dialog>（showModal 提供焦點鎖定、Esc 關閉、背景不可操作）。
 * 對話框內的點擊不往外傳，避免觸發外層（例如貼文卡片）的點擊。pending 時點背景不會關閉。
 */
export function Dialog({
  open,
  title,
  pending = false,
  onClose,
  className,
  children,
}: {
  open: boolean;
  title: string;
  pending?: boolean;
  onClose: () => void;
  className?: string;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      onCancel={(e) => {
        if (pending) e.preventDefault(); // 處理中不允許 Esc 關閉
      }}
      onClick={(e) => {
        e.stopPropagation();
        // 點到背景（dialog 本身，而非內容）時關閉
        if (e.target === e.currentTarget && !pending) onClose();
      }}
      aria-labelledby={titleId}
      className={cn(
        "m-auto w-80 max-w-[calc(100vw-2rem)] rounded-xl bg-background p-0 text-foreground shadow-popover backdrop:bg-foreground/40",
        className,
      )}
    >
      <div className="flex flex-col gap-3 p-6">
        <h2 id={titleId} className="text-title">
          {title}
        </h2>
        {children}
      </div>
    </dialog>
  );
}
