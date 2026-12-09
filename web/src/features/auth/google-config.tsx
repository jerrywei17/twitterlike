import "server-only";

import { connection } from "next/server";
import type { ReactNode } from "react";

import { googleClientId } from "@/lib/env";

/**
 * 在請求時讀取 Google client ID，有設定才渲染 children(clientId)。
 * 放在 Suspense 內：頁面其餘部分仍可預先產生，這裡在請求時串流補上。
 */
export async function WithGoogleClientId({
  children,
  fallback = null,
}: {
  children: (clientId: string) => ReactNode;
  /** 未設定 client ID 時顯示 */
  fallback?: ReactNode;
}) {
  await connection();
  const id = googleClientId();
  return id ? children(id) : fallback;
}
