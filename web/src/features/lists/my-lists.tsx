"use client";

import { useQuery } from "@connectrpc/connect-query";
import { Lock, Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { ListService, type List } from "@/gen/twitterlike/list/v1/list_pb";
import { errorMessage } from "@/lib/api/errors";
import { Button } from "@/components/ui/button";
import { useCurrentUser } from "@/features/session/current-user";
import { TweetSkeleton } from "@/features/tweet/tweet-card";
import { ListFormDialog } from "@/features/lists/list-form-dialog";

/** 自己的列表，以及「建立列表」。 */
export function MyLists() {
  const { profile, account } = useCurrentUser();
  const router = useRouter();
  const [creating, setCreating] = useState(false);
  const q = useQuery(ListService.method.listUserLists, { userId: profile.userId });

  return (
    <>
      <div className="flex items-center justify-between border-b px-4 py-3">
        <h2 className="text-title">你的列表</h2>
        <Button size="sm" onClick={() => setCreating(true)} disabled={!account.emailVerified}>
          <Plus className="size-icon-sm" aria-hidden />
          建立列表
        </Button>
      </div>
      {q.isPending ? (
        <TweetSkeleton />
      ) : q.isError ? (
        <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>
      ) : q.data.lists.length === 0 ? (
        <p className="p-8 text-center text-body text-muted-foreground">還沒有列表。建立列表，把想一起看的帳號放在同一個 timeline。</p>
      ) : (
        <ul>
          {q.data.lists.map((l) => (
            <li key={String(l.id)}>
              <ListRow list={l} />
            </li>
          ))}
        </ul>
      )}
      {creating && <ListFormDialog onClose={() => setCreating(false)} onSaved={(l) => router.push(`/lists/${l.id}`)} />}
    </>
  );
}

export function ListRow({ list }: { list: List }) {
  return (
    <Link href={`/lists/${list.id}`} className="block border-b px-4 py-3 hover:bg-muted/50">
      <p className="flex items-center gap-1 text-body-strong">
        <span className="truncate">{list.name}</span>
        {list.private && <Lock className="size-icon-sm shrink-0" aria-label="私人列表" />}
      </p>
      {list.description && <p className="mt-0.5 line-clamp-2 text-body text-muted-foreground">{list.description}</p>}
      <p className="mt-0.5 text-body-sm text-muted-foreground">{list.memberCount} 位成員</p>
    </Link>
  );
}
