import type { Metadata } from "next";

import { ListPage } from "@/features/lists/list-page";

export const metadata: Metadata = { title: "列表成員", robots: { index: false } };

export default function Page({ params }: PageProps<"/lists/[id]/members">) {
  return <ListPage params={params} members />;
}
