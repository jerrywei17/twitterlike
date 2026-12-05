"use client";

import { useMutation, useQuery } from "@connectrpc/connect-query";
import { keepPreviousData, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";

import { GraphService, SuggestionReason, type ListSuggestedUsersResponse, type SuggestedUser } from "@/gen/twitterlike/graph/v1/graph_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { Button } from "@/components/ui/button";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { FollowButton } from "@/features/profile/follow-button";
import { UserRow } from "@/features/profile/user-row";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/**
 * 推薦追蹤（需登入）。依推薦原因在名稱上方標示「X 和其他 N 人在追蹤」「跟隨你」「熱門帳號」。
 * 追蹤後該列保留（按鈕變成「追蹤中」），下次重新取得時才換掉。
 * 「略過」立即從所有推薦清單（側欄、/connect…）移除該列，之後不再推薦他；不另外補上新的推薦。
 * @param moreHref 有值時在下方顯示「顯示更多」
 * @param hideWhenEmpty 沒有可推薦的人時不顯示任何東西（側欄等次要位置）
 */
export function SuggestedUsers({
  limit,
  title = "推薦追蹤",
  moreHref,
  hideWhenEmpty = false,
  className,
}: {
  limit: number;
  title?: string | null;
  moreHref?: string;
  hideWhenEmpty?: boolean;
  className?: string;
}) {
  const q = useQuery(GraphService.method.listSuggestedUsers, { limit });
  const users = q.data?.users ?? [];
  // 推薦的人與「X 在追蹤」中提到的人一次取得個人檔案
  const ids = [...new Set(users.flatMap((u) => [u.userId, ...u.followedByUserIds]))];
  // 略過一列時 ids 變少：沿用先前的結果，不閃回載入中
  const profiles = useQuery(
    UserService.method.batchGetProfiles,
    { userIds: ids },
    { enabled: ids.length > 0, placeholderData: keepPreviousData },
  );
  const byId = new Map((profiles.data?.profiles ?? []).map((p) => [p.userId, p]));
  const headingId = useId();
  const dismiss = useDismissSuggestion();
  // 略過後焦點移到原本下一列（或上一列）的略過按鈕；都沒有時移到區塊本身
  const sectionRef = useRef<HTMLElement>(null);
  const focusIndex = useRef<number | null>(null);
  const [announce, setAnnounce] = useState("");
  useEffect(() => {
    if (focusIndex.current === null) return;
    const buttons = sectionRef.current?.querySelectorAll<HTMLButtonElement>("button[data-dismiss]") ?? [];
    (buttons[Math.min(focusIndex.current, buttons.length - 1)] ?? sectionRef.current)?.focus();
    focusIndex.current = null;
  });

  if (hideWhenEmpty && (q.isError || (q.isSuccess && users.length === 0))) return null;
  return (
    <section
      ref={sectionRef}
      tabIndex={-1}
      aria-labelledby={title ? headingId : undefined}
      aria-label={title ? undefined : "推薦追蹤"}
      className={cn("outline-none", className)}
    >
      <p aria-live="polite" className="sr-only">
        {announce}
      </p>
      {title && (
        <h2 id={headingId} className="px-4 pt-4 pb-2 text-title">
          {title}
        </h2>
      )}
      {q.isPending || (ids.length > 0 && profiles.isPending) ? (
        <TweetSkeleton />
      ) : q.isError ? (
        <p className="px-4 py-3 text-body text-muted-foreground">{errorMessage(q.error)}</p>
      ) : users.length === 0 ? (
        <p className="px-4 py-3 text-body text-muted-foreground">目前沒有可推薦的人。</p>
      ) : (
        <>
          {users.map((u, i) => {
            const p = byId.get(u.userId);
            return p ? (
              <UserRow
                key={String(u.userId)}
                profile={p}
                note={reasonText(u, byId)}
                action={
                  <div className="flex shrink-0 items-center gap-1">
                    <FollowButton userId={p.userId} target={`@${p.handle}`} />
                    <Button
                      variant="ghost"
                      size="icon"
                      data-dismiss
                      aria-label={`略過推薦 @${p.handle}`}
                      title="略過"
                      className="rounded-full text-muted-foreground"
                      onClick={() => {
                        dismiss(p.userId);
                        setAnnounce(`已略過 @${p.handle}，之後不會再推薦`);
                        focusIndex.current = i;
                      }}
                    >
                      <X className="size-icon-sm" aria-hidden />
                    </Button>
                  </div>
                }
              />
            ) : null;
          })}
          {moreHref && (
            <Link href={moreHref} className="block px-4 py-3 text-body text-primary hover:bg-muted">
              顯示更多
            </Link>
          )}
        </>
      )}
    </section>
  );
}

/** 略過推薦：先從所有推薦清單的快取移除，失敗時重新取得（該列回來）。 */
function useDismissSuggestion() {
  const queryClient = useQueryClient();
  const isSuggestions = (key: readonly unknown[]) =>
    key[0] === "connect-query" && (key[1] as { methodName?: string } | undefined)?.methodName === "ListSuggestedUsers";
  const m = useMutation(GraphService.method.dismissSuggestion, {
    onError: () => void queryClient.invalidateQueries({ predicate: (q) => isSuggestions(q.queryKey) }),
  });
  return (userId: bigint) => {
    queryClient.setQueriesData<ListSuggestedUsersResponse>({ predicate: (q) => isSuggestions(q.queryKey) }, (data) =>
      data ? { ...data, users: data.users.filter((u) => u.userId !== userId) } : data,
    );
    m.mutate({ userId });
  };
}

function reasonText(u: SuggestedUser, profiles: Map<bigint, Profile>): string {
  switch (u.reason) {
    case SuggestionReason.FOLLOWED_BY_FOLLOWING: {
      const names = u.followedByUserIds
        .map((id) => profiles.get(id))
        .filter((p): p is Profile => !!p)
        .map((p) => p.displayName || `@${p.handle}`);
      const others = u.followedByCount - names.length;
      if (names.length === 0) return `你追蹤的 ${u.followedByCount} 人在追蹤`;
      if (others <= 0) return `${names.join(" 和 ")} 在追蹤`;
      return `${names.join("、")} 和其他 ${others} 人在追蹤`;
    }
    case SuggestionReason.FOLLOWS_YOU:
      return "跟隨你";
    case SuggestionReason.POPULAR:
      return "熱門帳號";
    default:
      return "";
  }
}
