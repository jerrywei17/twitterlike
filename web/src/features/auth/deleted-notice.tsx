"use client";

import { useSearchParams } from "next/navigation";

/** 刪除帳號後導向首頁時的提示（?deleted=1）。 */
export function DeletedNotice() {
  if (useSearchParams().get("deleted") !== "1") return null;
  return (
    <p role="status" className="rounded-md bg-muted px-3 py-2 text-body-sm">
      你的帳號已刪除。
    </p>
  );
}
