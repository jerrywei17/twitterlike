"use client";

import { useEffect, useId, useRef, type ReactNode } from "react";

import { Button } from "@/components/ui/button";

/**
 * 確認對話框，用原生 <dialog>（showModal 提供焦點鎖定、Esc 關閉、背景不可操作）。
 * 對話框內的點擊不往外傳，避免觸發外層（例如貼文卡片）的點擊。
 */
export function ConfirmDialog({
  open,
  title,
  description,
  confirmLabel,
  destructive = false,
  pending = false,
  error,
  onConfirm,
  onClose,
}: {
  open: boolean;
  title: string;
  description?: ReactNode;
  confirmLabel: string;
  destructive?: boolean;
  pending?: boolean;
  error?: ReactNode;
  onConfirm: () => void;
  onClose: () => void;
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
      onClick={(e) => {
        e.stopPropagation();
        // 點到背景（dialog 本身，而非內容）時關閉
        if (e.target === e.currentTarget && !pending) onClose();
      }}
      aria-labelledby={titleId}
      className="m-auto w-80 max-w-[calc(100vw-2rem)] rounded-xl bg-background p-0 text-foreground shadow-popover backdrop:bg-foreground/40"
    >
      <div className="flex flex-col gap-3 p-6">
        <h2 id={titleId} className="text-title">
          {title}
        </h2>
        {description && <p className="text-body text-muted-foreground">{description}</p>}
        {error && (
          <p role="alert" className="text-body-sm text-destructive">
            {error}
          </p>
        )}
        <div className="mt-2 flex flex-col gap-2">
          <Button variant={destructive ? "destructive" : "primary"} size="lg" onClick={onConfirm} disabled={pending}>
            {confirmLabel}
          </Button>
          <Button variant="outline" size="lg" onClick={onClose} disabled={pending}>
            取消
          </Button>
        </div>
      </div>
    </dialog>
  );
}
