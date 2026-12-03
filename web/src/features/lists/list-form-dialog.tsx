"use client";

import { useMutation } from "@connectrpc/connect-query";
import { useId, useState } from "react";

import { ListService, type List } from "@/gen/twitterlike/list/v1/list_pb";
import { errorInfoReason, errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input, Label } from "@/components/ui/input";
import { tweetLength } from "@/features/tweet/format";
import { MAX_LIST_DESC, MAX_LIST_NAME, useInvalidateLists } from "@/features/lists/lists";

/** 建立或編輯列表（給 list 時是編輯）。 */
export function ListFormDialog({ list, onClose, onSaved }: { list?: List; onClose: () => void; onSaved?: (l: List) => void }) {
  const [name, setName] = useState(list?.name ?? "");
  const [description, setDescription] = useState(list?.description ?? "");
  const [isPrivate, setPrivate] = useState(list?.private ?? false);
  const invalidate = useInvalidateLists();
  const ids = { name: useId(), desc: useId(), priv: useId() };
  const done = (l?: List) => {
    void invalidate();
    if (l) onSaved?.(l);
    onClose();
  };
  const create = useMutation(ListService.method.createList, { onSuccess: (r) => done(r.list) });
  const update = useMutation(ListService.method.updateList, { onSuccess: (r) => done(r.list) });
  const m = list ? update : create;

  const nameLen = tweetLength(name.trim());
  const descLen = tweetLength(description.trim());
  const valid = nameLen > 0 && nameLen <= MAX_LIST_NAME && descLen <= MAX_LIST_DESC;
  const error = m.isError && (errorInfoReason(m.error) === "LIST_LIMIT_REACHED" ? "最多只能建立 20 個列表。" : errorMessage(m.error));

  return (
    <Dialog open title={list ? "編輯列表" : "建立列表"} pending={m.isPending} onClose={onClose}>
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (!valid) return;
          if (list) update.mutate({ listId: list.id, name, description, private: isPrivate });
          else create.mutate({ name, description, private: isPrivate });
        }}
      >
        <div className="flex flex-col gap-1.5">
          <div className="flex justify-between">
            <Label htmlFor={ids.name}>名稱</Label>
            <Count n={nameLen} max={MAX_LIST_NAME} />
          </div>
          <Input id={ids.name} value={name} autoFocus onChange={(e) => setName(e.target.value.replace(/[\r\n]+/g, " "))} />
        </div>
        <div className="flex flex-col gap-1.5">
          <div className="flex justify-between">
            <Label htmlFor={ids.desc}>說明</Label>
            <Count n={descLen} max={MAX_LIST_DESC} />
          </div>
          <textarea
            id={ids.desc}
            value={description}
            rows={2}
            onChange={(e) => setDescription(e.target.value)}
            className="w-full resize-none rounded-md border border-input bg-background px-3 py-2 text-body focus-visible:border-ring focus-visible:outline-none"
          />
        </div>
        <label htmlFor={ids.priv} className="flex items-start gap-3">
          <input id={ids.priv} type="checkbox" checked={isPrivate} onChange={(e) => setPrivate(e.target.checked)} className="mt-1 size-4" />
          <span>
            <span className="block text-body-strong">設為私人列表</span>
            <span className="block text-body-sm text-muted-foreground">只有你看得到這個列表。</span>
          </span>
        </label>
        {error && (
          <p role="alert" className="text-body-sm text-destructive">
            {error}
          </p>
        )}
        <div className="flex flex-col gap-2">
          <Button type="submit" size="lg" disabled={!valid || m.isPending}>
            {list ? "儲存" : "建立"}
          </Button>
          <Button variant="outline" size="lg" onClick={onClose} disabled={m.isPending}>
            取消
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

function Count({ n, max }: { n: number; max: number }) {
  return (
    <span className={cn("text-caption tabular-nums", n > max ? "text-destructive" : "text-muted-foreground")}>
      {n}/{max}
    </span>
  );
}
