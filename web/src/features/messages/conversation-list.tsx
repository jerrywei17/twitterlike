"use client";

import { useInfiniteQuery, useQuery } from "@connectrpc/connect-query";
import Link from "next/link";

import { DirectMessageService, type Conversation, type DirectMessage } from "@/gen/twitterlike/dm/v1/dm_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { LoadMore } from "@/components/load-more";
import { useInboxSync } from "@/features/messages/inbox";
import { useCurrentUser } from "@/features/session/current-user";
import { fullTime, shortTime } from "@/features/tweet/format";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/** 對話列表（收件匣），最近有訊息的在前。 */
export function ConversationList() {
  const { live } = useInboxSync();
  const q = useInfiniteQuery(
    DirectMessageService.method.listConversations,
    { pageSize: 20, pageToken: "" },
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
    return (
      <div className="p-8 text-center">
        <p className="text-title">還沒有訊息</p>
        <p className="mt-2 text-body text-muted-foreground">追蹤你的人可以傳訊息給你；也可以從對方的個人檔案傳訊息給他們。</p>
      </div>
    );
  }
  return (
    <ul aria-label="對話">
      {q.data.pages.map((p, i) => (
        <ConversationPage key={i} conversations={p.conversations} />
      ))}
      {q.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </ul>
  );
}

/** 一頁的對方個人檔案一次批次取得；帳號已不存在的對話不顯示。 */
function ConversationPage({ conversations }: { conversations: Conversation[] }) {
  const userIds = conversations.map((c) => c.peerUserId);
  const q = useQuery(UserService.method.batchGetProfiles, { userIds }, { enabled: userIds.length > 0 });
  if (q.isPending) return userIds.length ? <TweetSkeleton /> : null;
  const byId = new Map((q.data?.profiles ?? []).map((p) => [p.userId, p]));
  return conversations.map((c) => {
    const p = byId.get(c.peerUserId);
    return p ? <ConversationRow key={String(c.peerUserId)} c={c} peer={p} /> : null;
  });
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
        aria-label={`與 ${name}（@${peer.handle}）的對話${unread ? `，${c.unreadCount} 則未讀` : ""}`}
        className="flex gap-3 border-b px-4 py-3 hover:bg-muted"
      >
        <Avatar src={peer.avatarUrl} name={name} />
        <div className="min-w-0 flex-1">
          <div className="flex items-baseline gap-1">
            <span className="truncate text-body-strong">{name}</span>
            <span className="truncate text-body text-muted-foreground">@{peer.handle}</span>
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

/** 對話列表中最後一則的摘要。 */
function messagePreview(m: DirectMessage): string {
  if (m.unsendTime) return "訊息已收回";
  return m.text || (m.media.length > 0 ? "傳送了圖片" : "");
}
