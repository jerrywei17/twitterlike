import { CurrentUserProvider } from "@/features/session/current-user";

// 公開頁：SSR、匿名可讀。已登入時在瀏覽器補上目前使用者（導覽列、追蹤按鈕等）。
export default function PublicLayout({ children }: LayoutProps<"/">) {
  return <CurrentUserProvider>{children}</CurrentUserProvider>;
}
