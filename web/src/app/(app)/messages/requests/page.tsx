import { ArrowLeft } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { ConversationList } from "@/features/messages/conversation-list";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "訊息請求" };

export default function MessageRequestsPage() {
  return (
    <AppShell
      title={
        <div className="flex items-center gap-3">
          <Link href="/messages" aria-label="返回訊息" className="-m-2 rounded-full p-2 hover:bg-muted">
            <ArrowLeft className="size-icon-md" aria-hidden />
          </Link>
          <span>訊息請求</span>
        </div>
      }
    >
      <ConversationList requests />
    </AppShell>
  );
}
