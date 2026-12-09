"use client";

import "./globals.css";

import { ErrorView } from "@/components/error-view";

// 根 layout 本身出錯時的最後防線：取代整個 layout，所以要自己輸出 <html>、<body>。
export default function GlobalError(props: { error: unknown; retry: () => void }) {
  return (
    <html lang="zh-Hant">
      <body>
        <ErrorView {...props} />
      </body>
    </html>
  );
}
