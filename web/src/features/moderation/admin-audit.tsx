"use client";

import { useInfiniteQuery, useQuery } from "@connectrpc/connect-query";
import Link from "next/link";

import { ModerationAction, ModerationService, type ModerationActionRecord } from "@/gen/twitterlike/moderation/v1/moderation_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { LoadMore } from "@/components/load-more";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { TweetSkeleton } from "@/features/tweet/tweet-card";
import { fullTime } from "@/features/tweet/format";
import { AdminTabs, ProfileLink } from "@/features/moderation/admin-cases";
import { actionLabel } from "@/features/moderation/reasons";

/**
 * 管理後台：稽核紀錄（管理者做過的處置，最新在前）。
 * @param handle 有值時只列出針對這個帳號的紀錄（網址的 ?user=）
 */
export function AdminAudit({ handle }: { handle?: string }) {
  const viewer = useOptionalCurrentUser();
  if (!viewer?.account.admin) {
    return <p className="p-8 text-center text-body text-muted-foreground">你沒有權限查看這個頁面。</p>;
  }
  return (
    <>
      <AdminTabs current="audit" />
      {handle ? <FilteredByHandle handle={handle} /> : <ActionList userId={0n} />}
    </>
  );
}

function FilteredByHandle({ handle }: { handle: string }) {
  const q = useQuery(UserService.method.getProfileByHandle, { handle });
  return (
    <>
      <p className="flex items-center gap-2 border-b px-4 py-2 text-body-sm">
        <span>
          只顯示針對 <strong>@{handle}</strong> 的紀錄
        </span>
        <Link href="/admin/audit" className="text-link hover:underline">
          顯示全部
        </Link>
      </p>
      {q.isPending ? (
        <TweetSkeleton />
      ) : q.isError || !q.data.profile ? (
        <p className="p-8 text-center text-body text-muted-foreground">{q.isError ? errorMessage(q.error) : "找不到這個帳號。"}</p>
      ) : (
        <ActionList userId={q.data.profile.userId} />
      )}
    </>
  );
}

function ActionList({ userId }: { userId: bigint }) {
  const q = useInfiniteQuery(
    ModerationService.method.listModerationActions,
    { userId, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const actions = q.data?.pages.flatMap((p) => p.actions) ?? [];
  const ids = [...new Set(actions.flatMap((a) => [a.adminId, a.userId]))];
  const profiles = useQuery(UserService.method.batchGetProfiles, { userIds: ids }, { enabled: ids.length > 0 });
  const byId = new Map((profiles.data?.profiles ?? []).map((p) => [p.userId, p]));

  if (q.isPending || (ids.length > 0 && profiles.isPending)) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;
  if (actions.length === 0) return <p className="p-8 text-center text-body text-muted-foreground">還沒有任何處置紀錄。</p>;
  return (
    <>
      <ol aria-label="稽核紀錄">
        {actions.map((a) => (
          <ActionRow key={String(a.id)} a={a} profiles={byId} filtered={userId !== 0n} />
        ))}
      </ol>
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </>
  );
}

function ActionRow({ a, profiles, filtered }: { a: ModerationActionRecord; profiles: Map<bigint, Profile>; filtered: boolean }) {
  const target = profiles.get(a.userId);
  const [before, after] = sentence(a);
  return (
    <li
      className="flex flex-col gap-1 border-b px-4 py-3 text-body"
      aria-label={`${actionLabel(a.action)}（@${target?.handle ?? a.userId}）`}
    >
      <p className="flex flex-wrap items-center gap-x-1">
        <ProfileLink p={profiles.get(a.adminId)} id={a.adminId} />
        <span>{before}</span>
        <ProfileLink p={target} id={a.userId} />
        {after && <span>{after}</span>}
      </p>
      {(a.tweetText || a.directMessageText) && (
        <blockquote className="line-clamp-3 border-l-2 pl-2 text-body-sm whitespace-pre-wrap text-muted-foreground">
          {a.tweetText || a.directMessageText}
        </blockquote>
      )}
      <p className="flex flex-wrap gap-x-2 text-body-sm text-muted-foreground">
        <time>{a.createTime && fullTime(a.createTime)}</time>
        {!filtered && target && (
          <Link href={`/admin/audit?user=${encodeURIComponent(target.handle)}`} className="text-link hover:underline">
            只看 @{target.handle} 的紀錄
          </Link>
        )}
      </p>
    </li>
  );
}

/** 「管理者 {before} 帳號 {after}」 */
function sentence(a: ModerationActionRecord): [string, string] {
  const kind = a.tweetId !== 0n ? "貼文" : a.directMessageId !== 0n ? "私訊" : "帳號";
  switch (a.action) {
    case ModerationAction.DISMISS:
      return ["檢查了", `的${kind}檢舉，不處置`];
    case ModerationAction.REMOVE_TWEET:
      return ["移除了", "的貼文"];
    case ModerationAction.SUSPEND_USER:
      return ["停權了", a.tweetId !== 0n ? "（因貼文被檢舉）" : a.directMessageId !== 0n ? "（因私訊被檢舉）" : ""];
    case ModerationAction.UNSUSPEND_USER:
      return ["解除了", "的停權"];
    default:
      return ["處置了", ""];
  }
}
