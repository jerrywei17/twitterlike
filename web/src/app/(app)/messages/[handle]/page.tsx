import type { Metadata } from "next";

import { MessageThreadPage } from "@/features/messages/thread";

export const metadata: Metadata = { title: "訊息" };

export default async function Page({ params }: PageProps<"/messages/[handle]">) {
  const { handle } = await params;
  return <MessageThreadPage handle={decodeURIComponent(handle)} />;
}
