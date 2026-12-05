import { Users } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { ConversationList } from "@/features/messages/conversation-list";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "訊息" };

export default function MessagesPage() {
  return (
    <AppShell
      title={
        <div className="flex items-center">
          <span>訊息</span>
          <Link href="/messages/new" className="-m-2 ml-auto flex items-center gap-1 rounded-full p-2 text-body hover:bg-muted">
            <Users className="size-icon-md" aria-hidden />
            建立群組
          </Link>
        </div>
      }
    >
      <ConversationList />
    </AppShell>
  );
}
