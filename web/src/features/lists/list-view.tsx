"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { Lock } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { ListService, type List } from "@/gen/twitterlike/list/v1/list_pb";
import { TimelineService } from "@/gen/twitterlike/timeline/v1/timeline_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { LoadMore } from "@/components/load-more";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { useListNewCount } from "@/features/realtime/realtime";
import { NewItemsButton } from "@/features/timeline/new-items-button";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";
import { ListFormDialog } from "@/features/lists/list-form-dialog";
import { useInvalidateLists } from "@/features/lists/lists";

/** 列表頁：名稱、說明、擁有者、成員數，以及成員的貼文。擁有者可以編輯、刪除。 */
export function ListView({ listId }: { listId: bigint }) {
  const q = useQuery(ListService.method.getList, { listId }, { retry: (n, err) => ConnectError.from(err).code !== Code.NotFound && n < 3 });
  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) {
    const missing = ConnectError.from(q.error).code === Code.NotFound;
    return <p className="p-8 text-center text-body text-muted-foreground">{missing ? "找不到這個列表。" : errorMessage(q.error)}</p>;
  }
  return (
    <>
      <ListHeader list={q.data.list!} />
      <ListTimeline listId={listId} />
    </>
  );
}

export function ListHeader({ list }: { list: List }) {
  const viewer = useOptionalCurrentUser();
  const router = useRouter();
  const invalidate = useInvalidateLists();
  const owner = useQuery(UserService.method.batchGetProfiles, { userIds: [list.ownerId] }).data?.profiles[0];
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const del = useMutation(ListService.method.deleteList, {
    onSuccess: () => {
      void invalidate();
      router.replace("/lists");
    },
  });
  const isOwner = viewer?.profile.userId === list.ownerId;

  return (
    <section className="border-b px-4 py-4">
      <h2 className="flex items-center gap-1 text-headline">
        <span className="min-w-0 break-words">{list.name}</span>
        {list.private && <Lock className="size-icon-md shrink-0" aria-label="私人列表" />}
      </h2>
      {list.description && <p className="mt-2 text-body whitespace-pre-wrap">{list.description}</p>}
      {owner && (
        <Link href={`/${owner.handle}`} className="mt-3 flex w-fit items-center gap-2 text-body hover:underline">
          <Avatar src={owner.avatarUrl} name={owner.displayName || owner.handle} size="sm" />
          <span className="text-body-strong">{owner.displayName || owner.handle}</span>
          <span className="text-muted-foreground">@{owner.handle}</span>
        </Link>
      )}
      <div className="mt-3 flex flex-wrap items-center gap-3">
        <Link href={`/lists/${list.id}/members`} className="text-body hover:underline">
          <strong>{list.memberCount}</strong> <span className="text-muted-foreground">位成員</span>
        </Link>
        {isOwner && (
          <>
            <span className="flex-1" />
            <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
              編輯列表
            </Button>
            <Button variant="ghost" size="sm" className="text-destructive" onClick={() => setDeleting(true)}>
              刪除列表
            </Button>
          </>
        )}
      </div>
      {editing && <ListFormDialog list={list} onClose={() => setEditing(false)} />}
      {deleting && (
        <ConfirmDialog
          open
          title="要刪除列表嗎？"
          description={`「${list.name}」會被刪除，成員不會收到通知。`}
          confirmLabel="刪除"
          destructive
          pending={del.isPending}
          error={del.isError ? errorMessage(del.error) : undefined}
          onConfirm={() => del.mutate({ listId: list.id })}
          onClose={() => setDeleting(false)}
        />
      )}
    </section>
  );
}

function ListTimeline({ listId }: { listId: bigint }) {
  const viewer = useOptionalCurrentUser();
  const queryClient = useQueryClient();
  const q = useInfiniteQuery(
    TimelineService.method.getListTimeline,
    { listId, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  // 已登入時即時顯示新貼文數（目前顯示的最新一則；載入完成前不訂閱）
  const sinceId = viewer && q.isSuccess ? (q.data.pages[0]?.items[0]?.tweet?.id ?? 0n) : undefined;
  const newCount = useListNewCount(listId, sinceId);
  // reset：只重新取得第一頁
  const showNew = () =>
    void queryClient.resetQueries({
      predicate: (k) => (k.queryKey[1] as { methodName?: string } | undefined)?.methodName === "GetListTimeline",
    });
  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;
  const items = q.data.pages.flatMap((p) => p.items);
  if (items.length === 0)
    return (
      <div>
        <NewItemsButton count={newCount} onShow={showNew} />
        <p className="p-8 text-center text-body text-muted-foreground">列表成員的貼文會出現在這裡。</p>
      </div>
    );
  return (
    <div>
      <NewItemsButton count={newCount} onShow={showNew} />
      {items.map((it) => (
        <TweetCard
          key={String(it.tweet?.id)}
          tweet={it.tweet!}
          author={it.author}
          originalAuthor={it.retweetedTweetAuthor}
          quotedAuthor={it.quotedTweetAuthor}
        />
      ))}
      {q.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </div>
  );
}
