"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { useState } from "react";

import { ListService } from "@/gen/twitterlike/list/v1/list_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { Button } from "@/components/ui/button";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { UserIdPages } from "@/features/profile/user-list";
import { TweetSkeleton } from "@/features/tweet/tweet-card";
import { ListHeader } from "@/features/lists/list-view";
import { useInvalidateLists } from "@/features/lists/lists";

/** 列表成員；擁有者可以移除。 */
export function ListMembers({ listId }: { listId: bigint }) {
  const viewer = useOptionalCurrentUser();
  const list = useQuery(
    ListService.method.getList,
    { listId },
    { retry: (n, err) => ConnectError.from(err).code !== Code.NotFound && n < 3 },
  );
  const members = useInfiniteQuery(
    ListService.method.listListMembers,
    { listId, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  if (list.isPending) return <TweetSkeleton />;
  if (list.isError) {
    const missing = ConnectError.from(list.error).code === Code.NotFound;
    return <p className="p-8 text-center text-body text-muted-foreground">{missing ? "找不到這個列表。" : errorMessage(list.error)}</p>;
  }
  const isOwner = viewer?.profile.userId === list.data.list?.ownerId;
  return (
    <>
      <ListHeader list={list.data.list!} />
      <UserIdPages
        query={members}
        empty={isOwner ? "還沒有成員。到使用者的個人頁，從「更多」選單把他加入列表。" : "這個列表還沒有成員。"}
        action={isOwner ? (p) => <RemoveMember listId={listId} profile={p} /> : undefined}
      />
    </>
  );
}

function RemoveMember({ listId, profile }: { listId: bigint; profile: Profile }) {
  const invalidate = useInvalidateLists();
  const [removed, setRemoved] = useState(false);
  const remove = useMutation(ListService.method.removeListMember, {
    onSuccess: () => {
      setRemoved(true);
      void invalidate();
    },
  });
  if (removed) {
    return (
      <span role="status" className="text-body-sm text-muted-foreground">
        已移除
      </span>
    );
  }
  return (
    <Button
      variant="outline"
      size="sm"
      aria-label={`從列表移除 @${profile.handle}`}
      disabled={remove.isPending}
      onClick={() => remove.mutate({ listId, userId: profile.userId })}
    >
      移除
    </Button>
  );
}
