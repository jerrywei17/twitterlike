import type { Metadata } from "next";

import { ConversationList } from "@/features/messages/conversation-list";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "訊息" };

export default function MessagesPage() {
  return (
    <AppShell title="訊息">
      <ConversationList />
    </AppShell>
  );
}
