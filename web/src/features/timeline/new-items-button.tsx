"use client";

import { ArrowUp } from "lucide-react";

import { Button } from "@/components/ui/button";

/** 「顯示 N 則新貼文」：回到頂端並由 onShow 重新載入第一頁。count 為 0 時不顯示；20 表示 20 以上。 */
export function NewItemsButton({ count, onShow }: { count: number; onShow: () => void }) {
  if (count <= 0) return null;
  const onClick = () => {
    window.scrollTo({ top: 0, behavior: "smooth" });
    onShow();
  };
  return (
    <div className="sticky top-14 z-10 flex justify-center py-2" role="status">
      <Button size="sm" className="rounded-full shadow-popover" onClick={onClick}>
        <ArrowUp className="size-icon-sm" aria-hidden />
        顯示 {count >= 20 ? "20+" : count} 則新貼文
      </Button>
    </div>
  );
}
