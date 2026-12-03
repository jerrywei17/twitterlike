import { AppShell } from "@/features/shell/app-shell";

export default function NotFound() {
  return (
    <AppShell title="貼文">
      <div className="p-8 text-center">
        <p className="text-title">這則貼文不存在</p>
        <p className="mt-2 text-body text-muted-foreground">可能已被刪除，或網址有誤。</p>
      </div>
    </AppShell>
  );
}
