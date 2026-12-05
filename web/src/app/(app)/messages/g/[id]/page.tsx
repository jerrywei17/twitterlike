import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { GroupThreadPage } from "@/features/messages/group";

export const metadata: Metadata = { title: "訊息" };

export default async function Page({ params }: PageProps<"/messages/g/[id]">) {
  const { id } = await params;
  if (!/^[1-9]\d{0,18}$/.test(id)) notFound();
  return <GroupThreadPage groupId={BigInt(id)} />;
}
