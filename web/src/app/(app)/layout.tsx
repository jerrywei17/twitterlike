import { CurrentUserProvider } from "@/features/session/current-user";
import { ShellSkeleton } from "@/features/shell/app-shell";

// 需登入區：不做 SSR。server 只輸出外框（可預先產生），資料全部在瀏覽器取得。
export default function AppLayout({ children }: LayoutProps<"/">) {
  return (
    <CurrentUserProvider required fallback={<ShellSkeleton />}>
      {children}
    </CurrentUserProvider>
  );
}
