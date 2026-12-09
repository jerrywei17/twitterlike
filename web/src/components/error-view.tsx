"use client";

import { useEffect } from "react";

import { Button } from "@/components/ui/button";

/** 頁面發生未預期錯誤時的畫面（例如後端暫時無法使用）。 */
export function ErrorView({ error, retry }: { error: unknown; retry: () => void }) {
  useEffect(() => {
    console.error(error);
  }, [error]);
  return (
    <div role="alert" className="flex flex-col items-center gap-3 p-8 text-center">
      <p className="text-title">暫時無法載入</p>
      <p className="text-body text-muted-foreground">服務可能暫時無法使用，請稍後再試。</p>
      <Button variant="outline" onClick={retry}>
        重試
      </Button>
    </div>
  );
}
