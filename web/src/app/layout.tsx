import type { Metadata } from "next";

import "./globals.css";
import { Providers } from "./providers";

export const metadata: Metadata = {
  title: { default: "twitterlike", template: "%s / twitterlike" },
  description: "分享你現在在想什麼。",
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    // next-themes 會在載入前設定 class，避免深色模式閃爍；因此需要 suppressHydrationWarning。
    <html lang="zh-Hant" suppressHydrationWarning>
      <body className="min-h-dvh">
        <Providers>{children}</Providers>
      </body>
    </html>
  );
}
