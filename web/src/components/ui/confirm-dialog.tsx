"use client";

import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";

/** 確認對話框：說明 + 確認／取消。 */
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
  return (
    <Dialog open={open} title={title} pending={pending} onClose={onClose}>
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
    </Dialog>
  );
}
