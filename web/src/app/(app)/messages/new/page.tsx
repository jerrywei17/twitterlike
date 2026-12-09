import type { Metadata } from "next";

import { NewGroupPage } from "@/features/messages/group";

export const metadata: Metadata = { title: "建立群組" };

export default function Page() {
  return <NewGroupPage />;
}
