import type { Metadata } from "next";

import { BookmarkList } from "@/features/bookmarks/bookmark-list";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "書籤" };

export default function BookmarksPage() {
  return (
    <AppShell title="書籤">
      <BookmarkList />
    </AppShell>
  );
}
