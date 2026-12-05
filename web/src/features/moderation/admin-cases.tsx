"use client";

import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";

import { CaseStatus, ModerationAction, ModerationService, type ReportCase } from "@/gen/twitterlike/moderation/v1/moderation_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { LinkTabs } from "@/components/tabs";
import { LoadMore } from "@/components/load-more";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { TweetSkeleton } from "@/features/tweet/tweet-card";
import { fullTime, tweetHref } from "@/features/tweet/format";
import { actionLabel, reasonLabel } from "@/features/moderation/reasons";

const num = new Intl.NumberFormat("zh-Hant");

/** 管理後台已處理或解除停權後，重新取得案件與個人檔案。 */
export function useInvalidateModeration() {
  const queryClient = useQueryClient();
  return () =>
    queryClient.invalidateQueries({
      predicate: (q) =>
        q.queryKey[0] === "connect-query" &&
        ["ListReportCases", "ListModerationActions", "BatchGetProfiles", "GetProfile", "GetProfileByHandle"].includes(
          (q.queryKey[1] as { methodName?: string })?.methodName ?? "",
        ),
    });
}

/** 管理後台：檢舉案件（待處理／已處理）。只有管理者看得到。 */
export function AdminCases({ status }: { status: "open" | "resolved" }) {
  const viewer = useOptionalCurrentUser();
  if (!viewer?.account.admin) {
    return <p className="p-8 text-center text-body text-muted-foreground">你沒有權限查看這個頁面。</p>;
  }
  return (
    <>
      <AdminTabs current={status} />
      <CaseList status={status === "open" ? CaseStatus.OPEN : CaseStatus.RESOLVED} />
    </>
  );
}

/** 管理後台的分頁：待處理、已處理、稽核紀錄。 */
export function AdminTabs({ current }: { current: "open" | "resolved" | "audit" }) {
  return (
    <LinkTabs
      label="管理分頁"
      current={current}
      tabs={[
        { key: "open", label: "待處理", href: "/admin" },
        { key: "resolved", label: "已處理", href: "/admin/resolved" },
        { key: "audit", label: "稽核紀錄", href: "/admin/audit" },
      ]}
    />
  );
}

function CaseList({ status }: { status: CaseStatus }) {
  const q = useInfiniteQuery(
    ModerationService.method.listReportCases,
    { status, pageSize: 10, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  if (q.isPending) return <TweetSkeleton />;
  if (q.isError) return <p className="p-8 text-center text-body text-muted-foreground">{errorMessage(q.error)}</p>;
  const cases = q.data.pages.flatMap((p) => p.cases);
  if (cases.length === 0) {
    return (
      <p className="p-8 text-center text-body text-muted-foreground">
        {status === CaseStatus.OPEN ? "目前沒有待處理的檢舉。" : "還沒有處理過的案件。"}
      </p>
    );
  }
  return (
    <>
      <ul aria-label="檢舉案件">
        {cases.map((c) => (
          <CaseCard key={String(c.id)} c={c} />
        ))}
      </ul>
      <LoadMore onVisible={() => void q.fetchNextPage()} disabled={!q.hasNextPage || q.isFetchingNextPage} />
    </>
  );
}

export function ProfileLink({ p, id }: { p: Profile | undefined; id: bigint }) {
  if (!p) return <span className="text-muted-foreground">（已刪除的帳號 {String(id)}）</span>;
  return (
    <Link href={`/${p.handle}`} className="font-bold hover:underline">
      @{p.handle}
    </Link>
  );
}

function CaseCard({ c }: { c: ReportCase }) {
  const ids = [...new Set([c.userId, c.resolvedBy, ...c.recentReports.map((r) => r.reporterId)].filter((x) => x !== 0n))];
  const profiles = new Map(
    (useQuery(UserService.method.batchGetProfiles, { userIds: ids }).data?.profiles ?? []).map((p) => [p.userId, p]),
  );
  const target = profiles.get(c.userId);
  const invalidate = useInvalidateModeration();
  const [confirm, setConfirm] = useState<ModerationAction | null>(null);
  const resolve = useMutation(ModerationService.method.resolveReportCase, {
    onSuccess: () => {
      setConfirm(null);
      void invalidate();
    },
  });
  // 個人檔案的停權標記由事件非同步更新：解除成功後先以本地狀態顯示
  const unsuspend = useMutation(ModerationService.method.unsuspendUser, { onSuccess: () => void invalidate() });
  const suspended = !!target?.suspended && !unsuspend.isSuccess;
  const isTweet = c.tweetId !== 0n;
  const isMessage = c.directMessageId !== 0n;
  const kind = isTweet ? "貼文" : isMessage ? "私訊" : "帳號";
  const label = `${kind}案件（@${target?.handle ?? c.userId}）`;

  return (
    <li className="flex flex-col gap-3 border-b px-4 py-4" aria-label={label}>
      <div className="flex flex-wrap items-center gap-x-2 text-body">
        <span className="rounded-full bg-muted px-2 text-body-sm">{kind}</span>
        <ProfileLink p={target} id={c.userId} />
        {suspended && <span className="text-body-sm text-destructive">已停權</span>}
        <span className="text-body-sm text-muted-foreground">· {num.format(c.reportCount)} 則檢舉</span>
      </div>
      {isTweet && (
        <blockquote className="rounded-md border px-3 py-2 text-body whitespace-pre-wrap">
          {c.tweetText || <span className="text-muted-foreground">（沒有文字）</span>}
          {target && (
            <Link href={tweetHref(target.handle, c.tweetId)} className="mt-1 block text-body-sm text-link hover:underline">
              查看貼文
            </Link>
          )}
        </blockquote>
      )}
      {isMessage && (
        <blockquote className="rounded-md border px-3 py-2 text-body whitespace-pre-wrap" aria-label="被檢舉的私訊">
          {c.directMessageText || <span className="text-muted-foreground">（沒有文字）</span>}
          {c.directMessageImageCount > 0 && (
            <span className="mt-1 block text-body-sm text-muted-foreground">附加 {c.directMessageImageCount} 張圖片（不提供檢視）</span>
          )}
          <span className="mt-1 block text-body-sm text-muted-foreground">只保存被檢舉的這一則，看不到對話的其他內容。</span>
        </blockquote>
      )}
      <ul className="flex flex-col gap-1 text-body-sm" aria-label="最近的檢舉">
        {c.recentReports.map((r, i) => (
          <li key={i}>
            <strong>{reasonLabel(r.reason)}</strong>
            {r.comment && <span>：{r.comment}</span>}
            <span className="text-muted-foreground">
              {" "}
              — <ProfileLink p={profiles.get(r.reporterId)} id={r.reporterId} /> · {fullTime(r.createTime)}
            </span>
          </li>
        ))}
      </ul>
      {c.status === CaseStatus.OPEN ? (
        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={resolve.isPending}
            onClick={() => resolve.mutate({ caseId: c.id, action: ModerationAction.DISMISS })}
          >
            不處置
          </Button>
          {isTweet && (
            <Button variant="outline" size="sm" disabled={resolve.isPending} onClick={() => setConfirm(ModerationAction.REMOVE_TWEET)}>
              移除貼文
            </Button>
          )}
          <Button variant="destructive" size="sm" disabled={resolve.isPending} onClick={() => setConfirm(ModerationAction.SUSPEND_USER)}>
            停權帳號
          </Button>
        </div>
      ) : (
        <p className="flex flex-wrap items-center gap-x-2 text-body-sm text-muted-foreground">
          <span>
            處置：<strong className="text-foreground">{actionLabel(c.action)}</strong>
          </span>
          <span>
            · 由 <ProfileLink p={profiles.get(c.resolvedBy)} id={c.resolvedBy} /> 於 {c.resolveTime && fullTime(c.resolveTime)}
          </span>
          {suspended && (
            <Button variant="outline" size="sm" disabled={unsuspend.isPending} onClick={() => unsuspend.mutate({ userId: c.userId })}>
              解除停權
            </Button>
          )}
          {unsuspend.isSuccess && <span className="text-foreground">· 已解除停權</span>}
        </p>
      )}
      {(resolve.isError || unsuspend.isError) && !confirm && (
        <p role="alert" className="text-body-sm text-destructive">
          {errorMessage(resolve.error ?? unsuspend.error)}
        </p>
      )}
      {confirm !== null && (
        <ConfirmDialog
          open
          title={confirm === ModerationAction.SUSPEND_USER ? `要停權 @${target?.handle ?? c.userId} 嗎？` : "要移除這則貼文嗎？"}
          description={
            confirm === ModerationAction.SUSPEND_USER
              ? "帳號會被登出且無法再登入，所有貼文對其他人隱藏；這個帳號其他待處理的檢舉也會一併結案。之後可以解除停權。"
              : "貼文會被刪除，無法復原。"
          }
          confirmLabel={confirm === ModerationAction.SUSPEND_USER ? "停權" : "移除"}
          destructive
          pending={resolve.isPending}
          error={resolve.isError ? errorMessage(resolve.error) : undefined}
          onConfirm={() => resolve.mutate({ caseId: c.id, action: confirm })}
          onClose={() => setConfirm(null)}
        />
      )}
    </li>
  );
}

/** 個人頁：停權帳號的說明；管理者可以解除停權。 */
export function SuspendedNotice({ profile }: { profile: Profile }) {
  const viewer = useOptionalCurrentUser();
  const invalidate = useInvalidateModeration();
  const [done, setDone] = useState(false);
  const unsuspend = useMutation(ModerationService.method.unsuspendUser, {
    onSuccess: () => {
      setDone(true);
      void invalidate();
    },
  });
  if (done) {
    return <p className="border-b px-4 py-3 text-body">已解除停權。貼文會在幾秒內恢復顯示。</p>;
  }
  return (
    <div className="flex flex-col items-center gap-3 border-b px-4 py-8 text-center">
      <p className="text-title">這個帳號已被停權</p>
      <p className="text-body text-muted-foreground">這個帳號違反了社群規範，貼文已被隱藏。</p>
      {viewer?.account.admin && (
        <Button variant="outline" disabled={unsuspend.isPending} onClick={() => unsuspend.mutate({ userId: profile.userId })}>
          解除停權
        </Button>
      )}
      {unsuspend.isError && (
        <p role="alert" className="text-body-sm text-destructive">
          {errorMessage(unsuspend.error)}
        </p>
      )}
    </div>
  );
}
