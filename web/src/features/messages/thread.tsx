"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, SendHorizontal } from "lucide-react";
import Link from "next/link";
import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { DirectMessageService, DmDeniedReason, type DirectMessage } from "@/gen/twitterlike/dm/v1/dm_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorInfoReason, errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/input";
import { invalidateDm, useInboxSync } from "@/features/messages/inbox";
import { useCurrentUser } from "@/features/session/current-user";
import { AppShell } from "@/features/shell/app-shell";
import { fullTime, shortTime } from "@/features/tweet/format";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

export const MAX_MESSAGE_LENGTH = 1000;

/** 與 handle 的對話頁。 */
export function MessageThreadPage({ handle }: { handle: string }) {
  const q = useQuery(UserService.method.getProfileByHandle, { handle });
  const peer = q.data?.profile;
  const name = peer ? peer.displayName || peer.handle : `@${handle}`;
  return (
    <AppShell
      fill
      title={
        <div className="flex items-center gap-3">
          <Link href="/messages" aria-label="返回訊息" className="-m-2 rounded-full p-2 hover:bg-muted">
            <ArrowLeft className="size-icon-md" aria-hidden />
          </Link>
          {peer ? (
            <Link href={`/${peer.handle}`} className="min-w-0 truncate hover:underline">
              {name}
            </Link>
          ) : (
            <span>{name}</span>
          )}
        </div>
      }
    >
      {q.isPending ? (
        <TweetSkeleton />
      ) : q.isError ? (
        <p className="p-8 text-center text-body text-muted-foreground">
          {ConnectError.from(q.error).code === Code.NotFound ? "找不到這個帳號。" : errorMessage(q.error)}
        </p>
      ) : peer ? (
        <Thread peer={peer} />
      ) : null}
    </AppShell>
  );
}

function Thread({ peer }: { peer: Profile }) {
  const { profile: me, account } = useCurrentUser();
  const { live } = useInboxSync();
  const q = useInfiniteQuery(
    DirectMessageService.method.listDirectMessages,
    { peerUserId: peer.userId, pageSize: 30, pageToken: "" },
    {
      pageParamKey: "pageToken",
      getNextPageParam: (last) => last.nextPageToken || undefined,
      refetchInterval: live ? false : 10_000,
    },
  );
  const first = q.data?.pages[0];
  // 回傳是最新在前：反轉成由舊到新
  const messages = (q.data?.pages.flatMap((p) => p.messages) ?? []).slice().reverse();
  const newest = messages.at(-1);
  useMarkRead(peer.userId, messages, me.userId);
  const end = useScrollToNewest(newest?.id);

  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;

  const lastMine = [...messages].reverse().find((m) => m.senderId === me.userId);
  const seen = !!lastMine && !!first && first.peerLastReadMessageId >= lastMine.id;
  const name = peer.displayName || peer.handle;

  return (
    <div className="flex flex-1 flex-col">
      <div className="flex-1 px-4 py-3">
        {q.hasNextPage && (
          <div className="mb-3 text-center">
            <Button variant="ghost" size="sm" onClick={() => void q.fetchNextPage()} disabled={q.isFetchingNextPage}>
              載入較早的訊息
            </Button>
          </div>
        )}
        {messages.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-8 text-center">
            <Avatar src={peer.avatarUrl} name={name} size="lg" />
            <p className="text-title">{name}</p>
            <p className="text-body text-muted-foreground">@{peer.handle}</p>
          </div>
        ) : (
          <ol aria-label={`與 ${name} 的訊息`} className="flex flex-col gap-2">
            {messages.map((m) => (
              <Bubble key={String(m.id)} m={m} mine={m.senderId === me.userId} seen={seen && m.id === lastMine?.id} />
            ))}
          </ol>
        )}
        <div ref={end} />
      </div>
      <div className="sticky bottom-14 border-t bg-background sm:bottom-0">
        {first && !first.canSend ? (
          <p className="px-4 py-3 text-body-sm text-muted-foreground">{deniedText(first.deniedReason)}</p>
        ) : !account.emailVerified ? (
          <p className="px-4 py-3 text-body-sm text-muted-foreground">
            驗證 email 後就可以傳送訊息。
            <Link href="/verify-email" className="ml-1 text-link hover:underline">
              前往驗證
            </Link>
          </p>
        ) : (
          <MessageComposer peerUserId={peer.userId} />
        )}
      </div>
    </div>
  );
}

function Bubble({ m, mine, seen }: { m: DirectMessage; mine: boolean; seen: boolean }) {
  return (
    <li className={cn("flex flex-col", mine ? "items-end" : "items-start")}>
      <p
        className={cn(
          "max-w-[80%] rounded-xl px-4 py-2 text-body break-words whitespace-pre-wrap",
          mine ? "rounded-br-sm bg-primary text-primary-foreground" : "rounded-bl-sm bg-muted",
        )}
      >
        {m.text}
      </p>
      <span className="mt-0.5 text-caption text-muted-foreground">
        <time title={fullTime(m.createTime)}>{shortTime(m.createTime)}</time>
        {seen && " · 已讀"}
      </span>
    </li>
  );
}

function deniedText(r: DmDeniedReason): string {
  switch (r) {
    case DmDeniedReason.BLOCKED:
      return "你無法傳送訊息給這個帳號。";
    case DmDeniedReason.SUSPENDED:
      return "這個帳號已被停權，無法傳送訊息。";
    default:
      return "對方追蹤你，或傳訊息給你之後，你才能傳送訊息。";
  }
}

/** 看到對方新的訊息就標示為已讀（分頁在背景時等切回來）。 */
function useMarkRead(peerUserId: bigint, messages: DirectMessage[], myId: bigint) {
  const queryClient = useQueryClient();
  const mark = useMutation(DirectMessageService.method.markConversationRead, { onSuccess: () => void invalidateDm(queryClient) });
  const marked = useRef(0n);
  const newestFromPeer = [...messages].reverse().find((m) => m.senderId !== myId)?.id ?? 0n;
  const { mutate } = mark;
  useEffect(() => {
    const run = () => {
      if (document.visibilityState !== "visible" || newestFromPeer <= marked.current) return;
      marked.current = newestFromPeer;
      mutate({ peerUserId, upToMessageId: newestFromPeer });
    };
    run();
    document.addEventListener("visibilitychange", run);
    return () => document.removeEventListener("visibilitychange", run);
  }, [newestFromPeer, peerUserId, mutate]);
}

/** 最新一則改變（進入對話、收到或送出訊息）時捲到最下方；載入較早的訊息時不捲動。 */
function useScrollToNewest(newestId: bigint | undefined) {
  const end = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (newestId !== undefined) end.current?.scrollIntoView({ block: "end" });
  }, [newestId]);
  return end;
}

function MessageComposer({ peerUserId }: { peerUserId: bigint }) {
  const queryClient = useQueryClient();
  const [text, setText] = useState("");
  const send = useMutation(DirectMessageService.method.sendDirectMessage, {
    onSuccess: () => {
      setText("");
      void invalidateDm(queryClient);
    },
    // 不能傳了（例如剛被封鎖）：重新取得對話以更新 can_send
    onError: (err) => {
      if (ConnectError.from(err).code === Code.PermissionDenied) void invalidateDm(queryClient);
    },
  });
  const len = [...text].length;
  const over = len > MAX_MESSAGE_LENGTH;
  const canSend = text.trim() !== "" && !over && !send.isPending;
  const submit = () => {
    if (canSend) send.mutate({ recipientId: peerUserId, text });
  };
  return (
    <form
      className="flex flex-col gap-1 px-4 py-2"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <div className="flex items-end gap-2">
        <textarea
          aria-label="訊息內容"
          placeholder="傳送訊息"
          rows={1}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            // Enter 傳送、Shift+Enter 換行；輸入法選字中的 Enter 不算
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              submit();
            }
          }}
          className="field-sizing-content max-h-40 min-h-10 flex-1 resize-none rounded-xl bg-muted px-4 py-2 text-body placeholder:text-muted-foreground focus-visible:outline-none"
        />
        <Button type="submit" size="icon" aria-label="傳送" disabled={!canSend}>
          <SendHorizontal className="size-icon-md" aria-hidden />
        </Button>
      </div>
      {len > MAX_MESSAGE_LENGTH - 100 && (
        <span className={cn("text-right text-caption tabular-nums", over ? "text-destructive" : "text-muted-foreground")}>
          {MAX_MESSAGE_LENGTH - len}
        </span>
      )}
      {send.isError && <FormError>{sendErrorMessage(send.error)}</FormError>}
    </form>
  );
}

function sendErrorMessage(err: unknown): string {
  const e = ConnectError.from(err);
  if (e.code === Code.PermissionDenied) {
    const reason = errorInfoReason(e);
    if (reason === "DM_DENIED_REASON_BLOCKED") return "你無法傳送訊息給這個帳號。";
    if (reason === "DM_DENIED_REASON_NOT_ALLOWED") return "對方追蹤你，或傳訊息給你之後，你才能傳送訊息。";
    if (reason === "DM_DENIED_REASON_SUSPENDED") return "這個帳號已被停權，無法傳送訊息。";
  }
  if (e.code === Code.NotFound || e.code === Code.FailedPrecondition) return "這個帳號已不存在。";
  return errorMessage(e);
}
