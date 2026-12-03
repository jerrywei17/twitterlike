"use client";

import { useMutation, useQuery } from "@connectrpc/connect-query";
import { Lock } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { ListService } from "@/gen/twitterlike/list/v1/list_pb";
import { errorInfoReason, errorMessage } from "@/lib/api/errors";
import { Dialog } from "@/components/ui/dialog";
import { useInvalidateLists } from "@/features/lists/lists";

/** 把 userId 加入或移出自己的列表（勾選即生效）。 */
export function AddToListsDialog({ userId, handle, onClose }: { userId: bigint; handle: string; onClose: () => void }) {
  const q = useQuery(ListService.method.listOwnListsForUser, { userId });
  const invalidate = useInvalidateLists();
  const [error, setError] = useState<string | null>(null);
  // 勾選立即反映（受控元件）；失敗時還原
  const [checked, setChecked] = useState<Record<string, boolean>>({});
  const opts = {
    onSuccess: () => void invalidate(),
    onError: (err: unknown, req: { listId?: bigint }) => {
      setChecked((c) => {
        const next = { ...c };
        delete next[String(req.listId)];
        return next;
      });
      setError(errorInfoReason(err) === "LIST_FULL" ? "這個列表已有 100 位成員。" : errorMessage(err));
    },
  };
  const add = useMutation(ListService.method.addListMember, opts);
  const remove = useMutation(ListService.method.removeListMember, opts);
  const pending = add.isPending || remove.isPending;

  return (
    <Dialog open title={`將 @${handle} 加入列表`} onClose={onClose}>
      {q.isPending ? (
        <p className="text-body text-muted-foreground">載入中…</p>
      ) : q.isError ? (
        <p role="alert" className="text-body-sm text-destructive">
          {errorMessage(q.error)}
        </p>
      ) : q.data.lists.length === 0 ? (
        <p className="text-body text-muted-foreground">
          你還沒有列表。
          <Link href="/lists" className="ml-1 text-link hover:underline">
            建立列表
          </Link>
        </p>
      ) : (
        <ul className="flex max-h-80 flex-col overflow-y-auto">
          {q.data.lists.map(({ list, isMember }) => (
            <li key={String(list!.id)}>
              <label className="flex items-center gap-3 rounded-md px-2 py-2 hover:bg-muted">
                <input
                  type="checkbox"
                  checked={checked[String(list!.id)] ?? isMember}
                  disabled={pending}
                  className="size-4"
                  onChange={(e) => {
                    setError(null);
                    const req = { listId: list!.id, userId };
                    setChecked((c) => ({ ...c, [String(list!.id)]: e.target.checked }));
                    if (e.target.checked) add.mutate(req);
                    else remove.mutate(req);
                  }}
                />
                <span className="flex min-w-0 flex-1 items-center gap-1 text-body">
                  <span className="truncate">{list!.name}</span>
                  {list!.private && <Lock className="size-icon-sm shrink-0" aria-label="私人列表" />}
                </span>
                <span className="shrink-0 text-body-sm text-muted-foreground">{list!.memberCount} 人</span>
              </label>
            </li>
          ))}
        </ul>
      )}
      {error && (
        <p role="alert" className="text-body-sm text-destructive">
          {error}
        </p>
      )}
    </Dialog>
  );
}
