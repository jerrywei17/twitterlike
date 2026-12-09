"use client";

import { useQuery } from "@connectrpc/connect-query";

import { ListService } from "@/gen/twitterlike/list/v1/list_pb";
import { errorMessage } from "@/lib/api/errors";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { ListRow } from "@/features/lists/my-lists";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/** 個人頁的「列表」：userId 擁有的列表，最新的在前（本人時含私人列表）。 */
export function UserLists({ handle, userId }: { handle: string; userId: bigint }) {
  const viewer = useOptionalCurrentUser();
  const q = useQuery(ListService.method.listUserLists, { userId });
  const self = viewer?.profile.userId === userId;

  return (
    <>
      <h2 className="border-b px-4 py-3 text-title">{self ? "你的列表" : `@${handle} 的列表`}</h2>
      {q.isPending ? (
        <TweetSkeleton />
      ) : q.isError ? (
        <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>
      ) : q.data.lists.length === 0 ? (
        <p className="p-8 text-center text-body text-muted-foreground">{self ? "還沒有列表。" : `@${handle} 還沒有公開的列表。`}</p>
      ) : (
        <ul>
          {q.data.lists.map((l) => (
            <li key={String(l.id)}>
              <ListRow list={l} />
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
