"use client";

import { useQuery } from "@connectrpc/connect-query";
import Link from "next/link";
import { useId } from "react";

import { GraphService, SuggestionReason, type SuggestedUser } from "@/gen/twitterlike/graph/v1/graph_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { FollowButton } from "@/features/profile/follow-button";
import { UserRow } from "@/features/profile/user-row";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

/**
 * 推薦追蹤（需登入）。依推薦原因在名稱上方標示「X 和其他 N 人在追蹤」「跟隨你」「熱門帳號」。
 * 追蹤後該列保留（按鈕變成「追蹤中」），下次重新取得時才換掉。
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
  const profiles = useQuery(UserService.method.batchGetProfiles, { userIds: ids }, { enabled: ids.length > 0 });
  const byId = new Map((profiles.data?.profiles ?? []).map((p) => [p.userId, p]));
  const headingId = useId();

  if (hideWhenEmpty && (q.isError || (q.isSuccess && users.length === 0))) return null;
  return (
    <section aria-labelledby={title ? headingId : undefined} aria-label={title ? undefined : "推薦追蹤"} className={className}>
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
          {users.map((u) => {
            const p = byId.get(u.userId);
            return p ? (
              <UserRow
                key={String(u.userId)}
                profile={p}
                note={reasonText(u, byId)}
                action={<FollowButton userId={p.userId} target={`@${p.handle}`} />}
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
