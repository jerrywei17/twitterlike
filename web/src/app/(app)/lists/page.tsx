import type { Metadata } from "next";

import { MyLists } from "@/features/lists/my-lists";
import { AppShell } from "@/features/shell/app-shell";

export const metadata: Metadata = { title: "列表" };

export default function ListsPage() {
  return (
    <AppShell title="列表">
      <MyLists />
    </AppShell>
  );
}
