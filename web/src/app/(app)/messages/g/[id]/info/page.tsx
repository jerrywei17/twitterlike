import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { GroupInfoPage } from "@/features/messages/group";

export const metadata: Metadata = { title: "群組資訊" };

export default async function Page({ params }: PageProps<"/messages/g/[id]/info">) {
  const { id } = await params;
  if (!/^[1-9]\d{0,18}$/.test(id)) notFound();
  return <GroupInfoPage groupId={BigInt(id)} />;
}
