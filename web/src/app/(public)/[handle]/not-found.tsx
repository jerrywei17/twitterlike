import { AppShell } from "@/features/shell/app-shell";

export default function NotFound() {
  return (
    <AppShell title="個人檔案">
      <div className="p-8 text-center">
        <p className="text-title">這個帳號不存在</p>
        <p className="mt-2 text-body text-muted-foreground">請確認網址，或搜尋其他帳號。</p>
      </div>
    </AppShell>
  );
}
