"use client";

import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Flag, ImageOff, SendHorizontal, Trash2, Undo2 } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useLayoutEffect, useRef, useState } from "react";

import {
  DirectMessageService,
  DmDeniedReason,
  MessageRequestState,
  type DirectMessage,
  type DirectMessageMedia,
} from "@/gen/twitterlike/dm/v1/dm_pb";
import { MediaPurpose } from "@/gen/twitterlike/media/v1/media_pb";
import { MediaAttachmentSchema, MediaType } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { GraphService } from "@/gen/twitterlike/graph/v1/graph_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorInfoReason, errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { FormError } from "@/components/ui/input";
import { MoreMenu } from "@/components/ui/menu";
import { invalidateDm, useInboxSync, usePeerTyping, useTypingSignal } from "@/features/messages/inbox";
import { ReportDialog } from "@/features/moderation/report-dialog";
import { useCurrentUser } from "@/features/session/current-user";
import { AppShell } from "@/features/shell/app-shell";
import { AddImagesButton, AttachmentList, useAttachments } from "@/features/tweet/attachments";
import { fullTime, shortTime } from "@/features/tweet/format";
import { TweetSkeleton } from "@/features/tweet/tweet-card";
import { TweetMedia } from "@/features/tweet/tweet-media";

export const MAX_MESSAGE_LENGTH = 1000;

/** 對話的對象：一對一（peerUserId）或群組（groupId）。直接展開成 dm API 的請求欄位。 */
export type ThreadTarget = { peerUserId: bigint; groupId?: undefined } | { groupId: bigint; peerUserId?: undefined };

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
          {peer && <ConversationMenu peer={peer} />}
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
  useMarkRead({ peerUserId: peer.userId }, messages, me.userId);
  const end = useScrollToNewest(newest?.id);

  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;

  const lastMine = [...messages].reverse().find((m) => m.senderId === me.userId);
  const seen = !!lastMine && !!first && first.peerLastReadMessageId >= lastMine.id;
  const name = peer.displayName || peer.handle;
  const typing = <TypingStatus peerUserId={peer.userId} name={name} />;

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
              <Bubble
                key={String(m.id)}
                m={m}
                target={{ peerUserId: peer.userId }}
                mine={m.senderId === me.userId}
                seen={seen && m.id === lastMine?.id}
              />
            ))}
          </ol>
        )}
        {typing}
        <div ref={end} />
      </div>
      <div className="sticky bottom-14 border-t bg-background sm:bottom-0">
        {first?.muted && <MutedNotice peer={peer} />}
        {first?.requestState === MessageRequestState.RECEIVED ? (
          <RequestActions peer={peer} canAct={account.emailVerified} />
        ) : first && !first.canSend ? (
          <p className="px-4 py-3 text-body-sm text-muted-foreground">{deniedText(first.deniedReason)}</p>
        ) : !account.emailVerified ? (
          <p className="px-4 py-3 text-body-sm text-muted-foreground">
            驗證 email 後就可以傳送訊息。
            <Link href="/verify-email" className="ml-1 text-link hover:underline">
              前往驗證
            </Link>
          </p>
        ) : (
          <>
            {first?.requestState === MessageRequestState.SENT && (
              <p className="px-4 pt-2 text-body-sm text-muted-foreground">這是訊息請求：對方接受前，你不會看到已讀，也只能傳送文字。</p>
            )}
            <MessageComposer target={{ peerUserId: peer.userId }} textOnly={first?.requestState === MessageRequestState.SENT} />
          </>
        )}
      </div>
    </div>
  );
}

/**
 * 一則訊息（含選單：收回、刪除、檢舉）。群組時 sender 顯示在別人的訊息上方（連續同一人時省略），
 * readers 是讀到這一則為止的成員（顯示頭像）。blocked：你封鎖了傳送者，先摺疊成「已封鎖的使用者的訊息」，點擊後展開。
 */
export function Bubble({
  m,
  target,
  mine,
  seen = false,
  sender,
  readers,
  blocked = false,
}: {
  m: DirectMessage;
  target: ThreadTarget;
  mine: boolean;
  seen?: boolean;
  sender?: Profile;
  readers?: Profile[];
  blocked?: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const folded = blocked && !expanded && !m.unsendTime;
  return (
    <li className={cn("group flex flex-col", mine ? "items-end" : "items-start")}>
      {sender && !folded && (
        <span className="mb-0.5 px-1 text-caption text-muted-foreground">{sender.displayName || `@${sender.handle}`}</span>
      )}
      <div className={cn("flex max-w-[85%] items-center gap-1", mine ? "flex-row-reverse" : "flex-row")}>
        <div className={cn("flex min-w-0 flex-col", mine ? "items-end" : "items-start")}>
          {folded ? (
            <button
              type="button"
              className="rounded-xl border px-4 py-2 text-left text-body text-muted-foreground hover:bg-muted"
              aria-expanded={false}
              onClick={() => setExpanded(true)}
            >
              已封鎖的使用者的訊息
              <span className="ml-2 text-link">顯示</span>
            </button>
          ) : m.unsendTime ? (
            <p className="rounded-xl border px-4 py-2 text-body text-muted-foreground italic">
              {mine ? "你收回了一則訊息" : target.groupId !== undefined ? "這則訊息已收回" : "對方收回了一則訊息"}
            </p>
          ) : (
            <>
              {m.media.length > 0 && <MessageImages media={m.media} />}
              {m.text && (
                <p
                  className={cn(
                    "rounded-xl px-4 py-2 text-body break-words whitespace-pre-wrap",
                    mine ? "rounded-br-sm bg-primary text-primary-foreground" : "rounded-bl-sm bg-muted",
                    m.media.length > 0 && "mt-1",
                  )}
                >
                  {m.text}
                </p>
              )}
            </>
          )}
        </div>
        <MessageMenu m={m} target={target} mine={mine} />
      </div>
      <span className="mt-0.5 text-caption text-muted-foreground">
        <time title={fullTime(m.createTime)}>{shortTime(m.createTime)}</time>
        {seen && " · 已讀"}
      </span>
      {readers && readers.length > 0 && <Readers readers={readers} />}
    </li>
  );
}

/** 讀到這一則為止的成員：小頭像（最多 5 個，其餘以數字表示）。 */
export function Readers({ readers, className }: { readers: Profile[]; className?: string }) {
  const names = readers.map((p) => p.displayName || `@${p.handle}`).join("、");
  const shown = readers.slice(0, 5);
  return (
    <span className={cn("mt-0.5 flex items-center gap-0.5", className)} role="img" aria-label={`已讀：${names}`} title={`已讀：${names}`}>
      {shown.map((p) => (
        <Avatar key={String(p.userId)} src={p.avatarUrl} name={p.displayName || p.handle} size="sm" className="size-icon-sm" />
      ))}
      {readers.length > shown.length && <span className="text-caption text-muted-foreground">+{readers.length - shown.length}</span>}
    </span>
  );
}

/**
 * 訊息的圖片：與貼文相同的排列與大圖檢視。網址是有期限的簽章網址，暫時取不到時（空字串）顯示替代方塊。
 */
function MessageImages({ media }: { media: DirectMessageMedia[] }) {
  if (media.some((x) => !x.url)) {
    return (
      <p className="flex items-center gap-2 rounded-xl border px-4 py-3 text-body-sm text-muted-foreground">
        <ImageOff className="size-icon-md" aria-hidden />
        圖片暫時無法顯示
      </p>
    );
  }
  const attachments = media.map((x) =>
    create(MediaAttachmentSchema, {
      mediaId: x.mediaId,
      url: x.url,
      width: x.width,
      height: x.height,
      altText: x.altText,
      type: MediaType.IMAGE,
    }),
  );
  return <TweetMedia media={attachments} className="mt-0 w-72 max-w-full" />;
}

/** 現在是否還能收回（自己傳送、未收回、在期限內）。 */
function canUnsend(m: DirectMessage, now = Date.now()) {
  return !!m.unsendableUntil && now < timestampDate(m.unsendableUntil).getTime();
}

/** 每則訊息的選單：收回（自己的、24 小時內，對所有人）、檢舉（別人傳的）、刪除（只對自己）。 */
function MessageMenu({ m, target, mine }: { m: DirectMessage; target: ThreadTarget; mine: boolean }) {
  const queryClient = useQueryClient();
  const [confirm, setConfirm] = useState<"unsend" | "delete" | null>(null);
  const [reporting, setReporting] = useState(false);
  const { peerUserId, groupId } = target;
  const group = groupId !== undefined;
  // 別人傳來、還沒收回的訊息可以檢舉
  const canReport = !mine && !m.unsendTime;
  const done = () => {
    setConfirm(null);
    void invalidateDm(queryClient);
  };
  const unsend = useMutation(DirectMessageService.method.unsendDirectMessage, { onSuccess: done });
  const del = useMutation(DirectMessageService.method.deleteDirectMessage, { onSuccess: done });
  const pending = unsend.isPending || del.isPending;
  const error = confirm === "unsend" ? unsend.error : confirm === "delete" ? del.error : null;
  const open = (which: "unsend" | "delete") => {
    unsend.reset();
    del.reset();
    setConfirm(which);
  };
  return (
    <>
      <MoreMenu
        label="訊息選項"
        align={m.unsendTime || !canUnsend(m) ? "start" : "end"}
        className="shrink-0 opacity-100 sm:opacity-0 sm:group-focus-within:opacity-100 sm:group-hover:opacity-100"
        items={[
          ...(canUnsend(m) ? [{ label: "收回", icon: Undo2, onSelect: () => open("unsend") }] : []),
          ...(canReport ? [{ label: "檢舉訊息", icon: Flag, onSelect: () => setReporting(true) }] : []),
          { label: "刪除（只對你）", icon: Trash2, destructive: true, onSelect: () => open("delete") },
        ]}
      />
      {reporting && <ReportDialog target={{ kind: "message", peerUserId, groupId, messageId: m.id }} onClose={() => setReporting(false)} />}
      {confirm && (
        <ConfirmDialog
          open
          title={confirm === "unsend" ? "要收回這則訊息嗎？" : "要刪除這則訊息嗎？"}
          description={
            confirm === "unsend"
              ? group
                ? "訊息和圖片會從所有成員的對話中移除，其他成員會看到「這則訊息已收回」。"
                : "訊息和圖片會從雙方的對話中移除，對方會看到「對方收回了一則訊息」。"
              : group
                ? "只會從你的對話中刪除，其他成員仍看得到。"
                : "只會從你的對話中刪除，對方仍看得到。"
          }
          confirmLabel={confirm === "unsend" ? "收回" : "刪除"}
          destructive
          pending={pending}
          error={error ? messageActionError(error) : undefined}
          onConfirm={() =>
            confirm === "unsend"
              ? unsend.mutate({ peerUserId, groupId, messageId: m.id })
              : del.mutate({ peerUserId, groupId, messageId: m.id })
          }
          onClose={() => setConfirm(null)}
        />
      )}
    </>
  );
}

function messageActionError(err: unknown): string {
  const e = ConnectError.from(err);
  if (errorInfoReason(e) === "UNSEND_WINDOW_CLOSED") return "已超過 24 小時，無法收回。";
  if (e.code === Code.NotFound) return "這則訊息已不存在。";
  return errorMessage(e);
}

/** 收到的訊息請求：接受（移到收件匣，之後可以回覆）或刪除（回到訊息請求列表）。 */
function RequestActions({ peer, canAct }: { peer: Profile; canAct: boolean }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const accept = useMutation(DirectMessageService.method.acceptMessageRequest, { onSuccess: () => void invalidateDm(queryClient) });
  const del = useMutation(DirectMessageService.method.deleteConversation, {
    onSuccess: () => {
      void invalidateDm(queryClient);
      router.push("/messages/requests");
    },
  });
  const pending = accept.isPending || del.isPending;
  const error = accept.error ?? del.error;
  return (
    <div className="flex flex-col gap-2 px-4 py-3" role="region" aria-label="訊息請求">
      <p className="text-body-sm text-muted-foreground">
        {peer.displayName || `@${peer.handle}`} 想傳訊息給你。接受後對話會移到收件匣，對方也會看到你已讀；刪除後對方不會知道。
      </p>
      {canAct ? (
        <div className="flex gap-2">
          <Button className="flex-1" onClick={() => accept.mutate({ peerUserId: peer.userId })} disabled={pending}>
            接受
          </Button>
          <Button className="flex-1" variant="outline" onClick={() => del.mutate({ peerUserId: peer.userId })} disabled={pending}>
            刪除
          </Button>
        </div>
      ) : (
        <p className="text-body-sm text-muted-foreground">
          驗證 email 後就可以接受或刪除。
          <Link href="/verify-email" className="ml-1 text-link hover:underline">
            前往驗證
          </Link>
        </p>
      )}
      {error && <FormError>{errorMessage(error)}</FormError>}
    </div>
  );
}

/** 對話頁標題列的選單：刪除對話（只對自己）。 */
function ConversationMenu({ peer }: { peer: Profile }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const [confirming, setConfirming] = useState(false);
  const del = useMutation(DirectMessageService.method.deleteConversation, {
    onSuccess: () => {
      // 先關閉：Next 會保留前一頁的隱藏副本，開著的 modal 會讓新頁面無法操作
      setConfirming(false);
      void invalidateDm(queryClient);
      router.push("/messages");
    },
  });
  return (
    <>
      <MoreMenu
        label="對話選項"
        className="ml-auto"
        items={[{ label: "刪除對話", icon: Trash2, destructive: true, onSelect: () => (del.reset(), setConfirming(true)) }]}
      />
      {confirming && (
        <ConfirmDialog
          open
          title="要刪除對話嗎？"
          description={`目前的訊息會從你的對話中刪除，對方仍看得到。${peer.displayName || "@" + peer.handle} 之後再傳訊息時，對話會重新出現。`}
          confirmLabel="刪除"
          destructive
          pending={del.isPending}
          error={del.isError ? errorMessage(del.error) : undefined}
          onConfirm={() => del.mutate({ peerUserId: peer.userId })}
          onClose={() => setConfirming(false)}
        />
      )}
    </>
  );
}

function deniedText(r: DmDeniedReason): string {
  switch (r) {
    case DmDeniedReason.BLOCKED:
      return "你無法傳送訊息給這個帳號。";
    case DmDeniedReason.SUSPENDED:
      return "這個帳號已被停權，無法傳送訊息。";
    default:
      return "對方只接受追蹤的人或聊過的人傳來的訊息。";
  }
}

/** 你靜音了對方：訊息照收，但不計入未讀。可以直接解除（私訊端的副本約 1 秒後更新，再重新取得）。 */
function MutedNotice({ peer }: { peer: Profile }) {
  const queryClient = useQueryClient();
  const unmute = useMutation(GraphService.method.unmute, {
    onSuccess: () => setTimeout(() => void invalidateDm(queryClient), 1_500),
  });
  if (unmute.isSuccess) return null;
  return (
    <div className="flex flex-col gap-1 px-4 pt-2">
      <p className="flex flex-wrap items-center gap-x-2 text-body-sm text-muted-foreground">
        <span>你已靜音 @{peer.handle}：他的訊息不會計入未讀。</span>
        <button
          type="button"
          className="text-link hover:underline disabled:opacity-50"
          disabled={unmute.isPending}
          onClick={() => unmute.mutate({ userId: peer.userId })}
        >
          解除靜音
        </button>
      </p>
      {unmute.error && <FormError>{errorMessage(unmute.error)}</FormError>}
    </div>
  );
}

/** 對方正在輸入時顯示（螢幕閱讀器以 status 播報）。 */
function TypingStatus({ peerUserId, name }: { peerUserId: bigint; name: string }) {
  const typing = usePeerTyping(peerUserId);
  return (
    <p role="status" className="mt-2 min-h-5 text-body-sm text-muted-foreground">
      {typing && `${name} 正在輸入…`}
    </p>
  );
}

/** 看到別人新的訊息就標示為已讀（分頁在背景時等切回來）。 */
export function useMarkRead(target: ThreadTarget, messages: DirectMessage[], myId: bigint) {
  const queryClient = useQueryClient();
  const mark = useMutation(DirectMessageService.method.markConversationRead, { onSuccess: () => void invalidateDm(queryClient) });
  const marked = useRef(0n);
  const { peerUserId, groupId } = target;
  const newestFromPeer = [...messages].reverse().find((m) => m.senderId !== myId)?.id ?? 0n;
  const { mutate } = mark;
  useEffect(() => {
    const run = () => {
      if (document.visibilityState !== "visible" || newestFromPeer <= marked.current) return;
      marked.current = newestFromPeer;
      mutate({ peerUserId, groupId, upToMessageId: newestFromPeer });
    };
    run();
    document.addEventListener("visibilitychange", run);
    return () => document.removeEventListener("visibilitychange", run);
  }, [newestFromPeer, peerUserId, groupId, mutate]);
}

/** 最新一則改變（進入對話、收到或送出訊息）時捲到最下方；載入較早的訊息時不捲動。 */
export function useScrollToNewest(newestId: bigint | undefined) {
  const end = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (newestId !== undefined) end.current?.scrollIntoView({ block: "end" });
  }, [newestId]);
  return end;
}

/** textOnly：對方還沒接受的訊息請求，不能附加圖片。 */
export function MessageComposer({ target, textOnly = false }: { target: ThreadTarget; textOnly?: boolean }) {
  const queryClient = useQueryClient();
  const [text, setText] = useState("");
  // 訊息請求尚未被接受時對方看不到（後端也會略過），不送
  const typingSignal = useTypingSignal(target, text, !textOnly);
  const attachments = useAttachments([], { imagePurpose: MediaPurpose.DM_IMAGE, unit: "訊息" });
  // 送出時輸入框的內容：成功後只在內容沒變時清空（送出期間繼續輸入的下一則保留）
  const sentText = useRef<string | null>(null);
  const send = useMutation(DirectMessageService.method.sendDirectMessage, {
    onSuccess: () => {
      typingSignal.sent();
      const sent = sentText.current;
      setText((cur) => (cur === sent ? "" : cur));
      attachments.reset();
      void invalidateDm(queryClient);
    },
    // 不能傳了（例如剛被封鎖）：重新取得對話以更新 can_send
    onError: (err) => {
      if (ConnectError.from(err).code === Code.PermissionDenied) void invalidateDm(queryClient);
    },
  });
  const len = [...text].length;
  const over = len > MAX_MESSAGE_LENGTH;
  const hasMedia = attachments.items.length > 0;
  const canSend = (text.trim() !== "" || hasMedia) && !over && !send.isPending && !attachments.uploading && !attachments.failed;
  const submit = () => {
    if (!canSend) return;
    const media = attachments.items.map((a) => ({ mediaId: a.mediaId!, altText: a.alt }));
    sentText.current = text;
    send.mutate({
      recipientId: target.peerUserId,
      groupId: target.groupId,
      text: hasMedia && text.trim() === "" ? "" : text,
      media,
    });
  };
  return (
    <form
      className="flex flex-col gap-1 px-4 py-2"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <AttachmentList attachments={attachments} disabled={send.isPending} />
      {attachments.notice && <FormError>{attachments.notice}</FormError>}
      <div className="flex items-end gap-2">
        {!textOnly && <AddImagesButton attachments={attachments} disabled={send.isPending} />}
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
  if (e.code === Code.FailedPrecondition && errorInfoReason(e) === "MEDIA_NOT_USABLE") return "圖片無法使用，請移除後重新加入。";
  if (e.code === Code.FailedPrecondition && errorInfoReason(e) === "MESSAGE_REQUEST_TEXT_ONLY") return "對方接受訊息請求前，只能傳送文字。";
  if (e.code === Code.PermissionDenied) {
    const reason = errorInfoReason(e);
    if (reason === "DM_DENIED_REASON_BLOCKED") return "你無法傳送訊息給這個帳號。";
    if (reason === "DM_DENIED_REASON_NOT_ALLOWED") return "對方只接受追蹤的人或聊過的人傳來的訊息。";
    if (reason === "DM_DENIED_REASON_SUSPENDED") return "這個帳號已被停權，無法傳送訊息。";
  }
  if (e.code === Code.NotFound) return "找不到這個對話，你可能已經不在群組中。";
  if (e.code === Code.FailedPrecondition) return "這個帳號已不存在。";
  return errorMessage(e);
}
