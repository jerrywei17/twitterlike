import type { Metadata } from "next";

import { FollowRequestsBanner } from "@/features/follow-requests/follow-requests";
import { NotificationList } from "@/features/notifications/notification-list";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "通知" };

export default function NotificationsPage() {
  return (
    <AppShell title="通知">
      <FollowRequestsBanner />
      <NotificationList />
    </AppShell>
  );
}
