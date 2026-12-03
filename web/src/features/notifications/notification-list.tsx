"use client";

import { useInfiniteQuery, useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { AtSign, Heart, type LucideIcon, MessageCircle, PenLine, Repeat2, UserPlus } from "lucide-react";
import Link from "next/link";
import { useEffect, useRef } from "react";

import { NotificationService, NotificationType, type Notification } from "@/gen/twitterlike/notification/v1/notification_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { useCurrentUser } from "@/features/session/current-user";
import { LoadMore } from "@/components/load-more";
import { shortTime, fullTime, tweetHref } from "@/features/tweet/format";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";
import { isUnreadCountKey } from "@/features/notifications/unread-count";

export function NotificationList() {
  const q = useInfiniteQuery(
    NotificationService.method.listNotifications,
    { pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  useMarkReadOnView(q.data?.pages[0]?.notifications);

  if (q.isPending) {
    return (
      <div aria-busy aria-label="載入中">
        {Array.from({ length: 5 }, (_, i) => (
          <TweetSkeleton key={i} />
        ))}
      </div>
    );
  }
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

  const items = q.data.pages.flatMap((p) => p.notifications);
  if (items.length === 0) {
    return (
      <div className="p-8 text-center">
        <p className="text-title">還沒有通知</p>
        <p className="mt-2 text-body text-muted-foreground">有人追蹤你、對你的貼文按讚、轉推、回覆或提及你時，會顯示在這裡。</p>
      </div>
    );
  }

  return (
    <div>
      {items.map((n) => (
        <NotificationItem key={String(n.id)} n={n} />
      ))}
      {q.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </div>
  );
}

/**
 * 看到第一頁就把最新一則以前的通知全部標示為已讀，並把未讀數歸零。
 * 列表中的 read 欄位保留取得當下的值，所以這次瀏覽仍能看出哪些是新的。
 */
function useMarkReadOnView(first: Notification[] | undefined) {
  const queryClient = useQueryClient();
  const mark = useMutation(NotificationService.method.markNotificationsRead, {
    onSuccess: () => void queryClient.invalidateQueries({ predicate: (q) => isUnreadCountKey(q.queryKey) }),
  });
  const marked = useRef(0n);
  const top = first?.[0];
  const hasUnread = first?.some((n) => !n.read) ?? false;
  const { mutate } = mark;
  useEffect(() => {
    if (!top || !hasUnread || top.id <= marked.current) return;
    marked.current = top.id;
    mutate({ upToId: top.id });
  }, [top, hasUnread, mutate]);
}

const kinds: Partial<Record<NotificationType, { icon: LucideIcon; color: string; text: string }>> = {
  [NotificationType.FOLLOW]: { icon: UserPlus, color: "text-primary", text: "開始跟隨你" },
  [NotificationType.LIKE]: { icon: Heart, color: "text-like", text: "喜歡你的貼文" },
  [NotificationType.RETWEET]: { icon: Repeat2, color: "text-retweet", text: "轉推了你的貼文" },
  [NotificationType.REPLY]: { icon: MessageCircle, color: "text-primary", text: "回覆了你" },
  [NotificationType.MENTION]: { icon: AtSign, color: "text-primary", text: "提及了你" },
  [NotificationType.QUOTE]: { icon: PenLine, color: "text-retweet", text: "引用了你的貼文" },
};

function NotificationItem({ n }: { n: Notification }) {
  const me = useCurrentUser().profile;
  const actor = n.actor;
  const kind = kinds[n.type];
  if (!actor || !kind) return null;

  // 回覆、提及與引用：對方的貼文本身就是內容，直接顯示整則貼文（引用時含你被引用的貼文）。
  if ((n.type === NotificationType.REPLY || n.type === NotificationType.MENTION || n.type === NotificationType.QUOTE) && n.tweet) {
    return (
      <div className={cn(!n.read && "bg-muted/40")}>
        <p className="flex items-center gap-1 px-4 pt-3 text-caption text-muted-foreground">
          <kind.icon className={cn("size-icon-sm", kind.color)} aria-hidden />
          {kind.text}
        </p>
        <TweetCard tweet={n.tweet} author={actor} quotedAuthor={n.type === NotificationType.QUOTE ? me : undefined} />
      </div>
    );
  }

  const name = actor.displayName || actor.handle;
  // 按讚、轉推的對象是自己的貼文；追蹤則連到對方的個人頁。
  const href = n.tweet ? tweetHref(me.handle, n.tweet.id) : `/${actor.handle}`;
  return (
    <Link href={href} className={cn("flex gap-3 border-b px-4 py-3 hover:bg-muted/50", !n.read && "bg-muted/40")}>
      <kind.icon className={cn("mt-1 size-icon-lg shrink-0", kind.color, n.type === NotificationType.LIKE && "fill-current")} aria-hidden />
      <div className="min-w-0 flex-1">
        <Avatar src={actor.avatarUrl} name={name} size="sm" />
        <p className="mt-2 text-body">
          <strong>{name}</strong> {kind.text}
          <span className="text-muted-foreground">
            {" · "}
            <time title={fullTime(n.createTime)} suppressHydrationWarning>
              {shortTime(n.createTime)}
            </time>
          </span>
        </p>
        {n.tweet && <p className="mt-1 line-clamp-3 text-body text-muted-foreground">{n.tweet.text}</p>}
      </div>
    </Link>
  );
}
