"use client";

import { useInfiniteQuery } from "@connectrpc/connect-query";
import Link from "next/link";

import { ChevronRight, VolumeX } from "lucide-react";

import { ConversationFolder, DirectMessageService, type Conversation, type DirectMessage, type Group } from "@/gen/twitterlike/dm/v1/dm_pb";
import { type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { LoadMore } from "@/components/load-more";
import { eventText, GroupAvatar, groupTitle, useProfiles } from "@/features/messages/group";
import { useInboxSync, useRequestCount } from "@/features/messages/inbox";
import { useBlockedUsers } from "@/features/profile/relationship";
import { useCurrentUser } from "@/features/session/current-user";
import { fullTime, shortTime } from "@/features/tweet/format";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/** 對話列表（收件匣，或 requests 時是別人傳來、還沒接受的訊息請求），最近有訊息的在前。 */
export function ConversationList({ requests = false }: { requests?: boolean }) {
  const { live } = useInboxSync();
  const q = useInfiniteQuery(
    DirectMessageService.method.listConversations,
    { pageSize: 20, pageToken: "", folder: requests ? ConversationFolder.REQUESTS : ConversationFolder.INBOX },
    {
      pageParamKey: "pageToken",
      getNextPageParam: (last) => last.nextPageToken || undefined,
      refetchInterval: live ? false : 15_000,
    },
  );

  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) {
    return (
      <div className="flex flex-col items-center gap-3 p-8 text-center">
        <p className="text-body text-muted-foreground">{errorMessage(q.error)}</p>
        <Button variant="outline" onClick={() => q.refetch()}>
          重試
        </Button>
      </div>
    );
  }
  if (q.data.pages.every((p) => p.conversations.length === 0)) {
    return requests ? (
      <div className="p-8 text-center">
        <p className="text-title">沒有訊息請求</p>
        <p className="mt-2 text-body text-muted-foreground">沒有追蹤你的人傳來的訊息會先出現在這裡，接受後才會移到收件匣。</p>
      </div>
    ) : (
      <>
        <RequestsLink />
        <div className="p-8 text-center">
          <p className="text-title">還沒有訊息</p>
          <p className="mt-2 text-body text-muted-foreground">
            從對方的個人檔案傳訊息給他們，或建立群組；沒有追蹤你的人傳來的訊息會出現在「訊息請求」。
          </p>
        </div>
      </>
    );
  }
  return (
    <ul aria-label={requests ? "訊息請求" : "對話"}>
      {!requests && (
        <li>
          <RequestsLink />
        </li>
      )}
      {q.data.pages.map((p, i) => (
        <ConversationPage key={i} conversations={p.conversations} />
      ))}
      {q.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </ul>
  );
}

/** 一頁的個人檔案（對方、群組成員、最後一則的傳送者）一次批次取得；對方帳號已不存在的一對一對話不顯示。 */
function ConversationPage({ conversations }: { conversations: Conversation[] }) {
  const { profile: me } = useCurrentUser();
  const { profiles, pending } = useProfiles(
    conversations.flatMap((c) => [
      c.peerUserId,
      ...(c.group?.members.map((m) => m.userId) ?? []),
      ...(c.lastMessage ? [c.lastMessage.senderId, ...(c.lastMessage.groupEvent?.targetUserIds ?? [])] : []),
    ]),
  );
  // 群組最後一則的傳送者是你封鎖的人時不顯示內容
  const blocked = useBlockedUsers(
    conversations.flatMap((c) => (c.group && c.lastMessage && !c.lastMessage.groupEvent ? [c.lastMessage.senderId] : [])),
  );
  if (pending) return <TweetSkeleton />;
  return conversations.map((c) => {
    if (c.group)
      return (
        <GroupRow
          key={`g${c.group.id}`}
          c={c}
          group={c.group}
          profiles={profiles}
          myId={me.userId}
          blocked={!!c.lastMessage && blocked.has(String(c.lastMessage.senderId))}
        />
      );
    const p = profiles.get(String(c.peerUserId));
    return p ? <ConversationRow key={String(c.peerUserId)} c={c} peer={p} /> : null;
  });
}

function GroupRow({
  c,
  group,
  profiles,
  myId,
  blocked,
}: {
  c: Conversation;
  group: Group;
  profiles: Map<string, Profile>;
  myId: bigint;
  blocked: boolean;
}) {
  const title = groupTitle(group, profiles, myId);
  const m = c.lastMessage;
  const unread = c.unreadCount > 0;
  let preview = "";
  if (m?.groupEvent) preview = eventText(m, profiles, myId);
  else if (m && blocked && !m.unsendTime) preview = "已封鎖的使用者的訊息";
  else if (m) {
    const sender = m.senderId === myId ? "你" : profiles.get(String(m.senderId))?.displayName || profiles.get(String(m.senderId))?.handle;
    preview = `${sender ? `${sender}：` : ""}${messagePreview(m)}`;
  }
  return (
    <li>
      <Link
        href={`/messages/g/${group.id}`}
        aria-label={`群組「${title}」的對話${unread ? `，${c.unreadCount} 則未讀` : ""}`}
        className="flex gap-3 border-b px-4 py-3 hover:bg-muted"
      >
        <GroupAvatar />
        <div className="min-w-0 flex-1">
          <div className="flex items-baseline gap-1">
            <span className="truncate text-body-strong">{title}</span>
            <span className="shrink-0 text-body text-muted-foreground">{group.members.length} 人</span>
            {m?.createTime && (
              <time className="shrink-0 text-body text-muted-foreground" title={fullTime(m.createTime)}>
                · {shortTime(m.createTime)}
              </time>
            )}
          </div>
          <div className="flex items-center gap-2">
            <p className={cn("min-w-0 flex-1 truncate text-body", unread ? "text-foreground font-bold" : "text-muted-foreground")}>
              {preview}
            </p>
            {unread && (
              <span className="min-w-4.5 shrink-0 rounded-full bg-primary px-1 text-center text-caption leading-4.5 font-bold text-primary-foreground">
                {c.unreadCount > 99 ? "99+" : c.unreadCount}
              </span>
            )}
          </div>
        </div>
      </Link>
    </li>
  );
}

function ConversationRow({ c, peer }: { c: Conversation; peer: Profile }) {
  const { profile: me } = useCurrentUser();
  const name = peer.displayName || peer.handle;
  const m = c.lastMessage;
  const unread = c.unreadCount > 0;
  const fromMe = m?.senderId === me.userId;
  return (
    <li>
      <Link
        href={`/messages/${peer.handle}`}
        aria-label={`與 ${name}（@${peer.handle}）的對話${unread ? `，${c.unreadCount} 則未讀` : ""}${c.muted ? "，已靜音" : ""}`}
        className="flex gap-3 border-b px-4 py-3 hover:bg-muted"
      >
        <Avatar src={peer.avatarUrl} name={name} />
        <div className="min-w-0 flex-1">
          <div className="flex items-baseline gap-1">
            <span className="truncate text-body-strong">{name}</span>
            <span className="truncate text-body text-muted-foreground">@{peer.handle}</span>
            {c.muted && <VolumeX className="size-icon-sm shrink-0 self-center text-muted-foreground" aria-hidden />}
            {m?.createTime && (
              <time className="shrink-0 text-body text-muted-foreground" title={fullTime(m.createTime)}>
                · {shortTime(m.createTime)}
              </time>
            )}
          </div>
          <div className="flex items-center gap-2">
            <p className={cn("min-w-0 flex-1 truncate text-body", unread ? "text-foreground font-bold" : "text-muted-foreground")}>
              {fromMe && "你："}
              {m && messagePreview(m)}
            </p>
            {unread && (
              <span
                className={cn(
                  "min-w-4.5 shrink-0 rounded-full px-1 text-center text-caption leading-4.5 font-bold",
                  // 靜音的對話不計入導覽列的未讀數：這裡也不強調
                  c.muted ? "bg-muted text-muted-foreground" : "bg-primary text-primary-foreground",
                )}
              >
                {c.unreadCount > 99 ? "99+" : c.unreadCount}
              </span>
            )}
          </div>
        </div>
      </Link>
    </li>
  );
}

/** 對話列表中最後一則的摘要。 */
function messagePreview(m: DirectMessage): string {
  if (m.unsendTime) return "訊息已收回";
  return m.text || (m.media.length > 0 ? "傳送了圖片" : "");
}

/** 收件匣上方的「訊息請求」入口（有請求時才顯示）。 */
function RequestsLink() {
  const n = useRequestCount();
  if (n === 0) return null;
  return (
    <Link href="/messages/requests" className="flex items-center gap-3 border-b px-4 py-3 hover:bg-muted">
      <span className="flex-1 text-body-strong">訊息請求</span>
      <span className="min-w-4.5 rounded-full bg-primary px-1 text-center text-caption leading-4.5 font-bold text-primary-foreground">
        {n > 99 ? "99+" : n}
      </span>
      <ChevronRight className="size-icon-md text-muted-foreground" aria-hidden />
    </Link>
  );
}
