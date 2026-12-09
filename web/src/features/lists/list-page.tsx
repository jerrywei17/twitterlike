import { notFound } from "next/navigation";
import { Suspense } from "react";

import { ListMembers } from "@/features/lists/list-members";
import { ListView } from "@/features/lists/list-view";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/** /lists/[id] 與 /lists/[id]/members：內容（可能是私人列表）只在瀏覽器以讀者身分取得。 */
export function ListPage({ params, members = false }: { params: Promise<{ id: string }>; members?: boolean }) {
  return (
    <AppShell title={members ? "列表成員" : "列表"}>
      <Suspense fallback={<TweetSkeleton />}>
        <Resolved params={params} members={members} />
      </Suspense>
    </AppShell>
  );
}

async function Resolved({ params, members }: { params: Promise<{ id: string }>; members: boolean }) {
  const id = parseListId((await params).id);
  if (id === null) notFound();
  return members ? <ListMembers listId={id} /> : <ListView listId={id} />;
}

/** /lists/[id] 的 id：只接受數字。 */
function parseListId(raw: string): bigint | null {
  return /^\d{1,19}$/.test(raw) ? BigInt(raw) : null;
}
