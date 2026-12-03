"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { TransportProvider } from "@connectrpc/connect-query";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ThemeProvider } from "next-themes";
import { useRouter } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";

import { browserTransport } from "@/lib/api/client";
import { isEmailNotVerified } from "@/lib/api/errors";

/** 不重試的錯誤：重試也不會成功。 */
const NO_RETRY = new Set([
  Code.Unauthenticated,
  Code.PermissionDenied,
  Code.NotFound,
  Code.InvalidArgument,
  Code.FailedPrecondition,
  Code.AlreadyExists,
  Code.ResourceExhausted,
]);

export function Providers({ children }: { children: ReactNode }) {
  const router = useRouter();
  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: {
            staleTime: 30_000,
            retry: (count, err) => !NO_RETRY.has(ConnectError.from(err).code) && count < 2,
          },
        },
      }),
  );

  // 全域錯誤處理：未登入導向登入頁、email 未驗證導向驗證頁。
  // 公開頁以匿名身分也能讀，只有需登入的 RPC 會回 unauthenticated。
  useEffect(() => {
    const onError = (err: unknown) => {
      const path = window.location.pathname + window.location.search;
      if (ConnectError.from(err).code === Code.Unauthenticated) {
        router.replace(`/login?next=${encodeURIComponent(path)}`);
      } else if (isEmailNotVerified(err) && !path.startsWith("/verify-email")) {
        router.push("/verify-email");
      }
    };
    const unsubQueries = queryClient.getQueryCache().subscribe((e) => {
      if (e.type === "updated" && e.action.type === "error") onError(e.action.error);
    });
    const unsubMutations = queryClient.getMutationCache().subscribe((e) => {
      if (e.type === "updated" && e.action.type === "error") onError(e.action.error);
    });
    return () => {
      unsubQueries();
      unsubMutations();
    };
  }, [queryClient, router]);

  return (
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
      <TransportProvider transport={browserTransport}>
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      </TransportProvider>
    </ThemeProvider>
  );
}
