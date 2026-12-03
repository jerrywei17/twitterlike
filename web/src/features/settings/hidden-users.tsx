"use client";

import { useInfiniteQuery } from "@connectrpc/connect-query";

import { GraphService } from "@/gen/twitterlike/graph/v1/graph_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { Button } from "@/components/ui/button";
import { LinkTabs } from "@/components/tabs";
import { useBlockMute, useRelationship } from "@/features/profile/relationship";
import { UserIdPages } from "@/features/profile/user-list";

export type HiddenKind = "blocked" | "muted";

const kinds = {
  blocked: { method: GraphService.method.listBlockedUsers, label: "封鎖", empty: "你沒有封鎖任何人。" },
  muted: { method: GraphService.method.listMutedUsers, label: "靜音", empty: "你沒有將任何人靜音。" },
} as const;

/** 封鎖／靜音的帳號，可在這裡解除。解除後該列保留並可再次封鎖／靜音（避免誤按後找不到人）。 */
export function HiddenUsers({ kind }: { kind: HiddenKind }) {
  // 兩個 RPC 的請求與回應形狀相同
  const q = useInfiniteQuery(
    kinds[kind].method as typeof GraphService.method.listBlockedUsers,
    { pageSize: 20, pageToken: "" },
    // 解除時不重新取得（列會消失）；每次進入頁面才更新
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined, refetchOnMount: "always" },
  );
  return (
    <>
      <LinkTabs
        label="封鎖與靜音"
        current={kind}
        tabs={(Object.keys(kinds) as HiddenKind[]).map((k) => ({ key: k, href: `/settings/${k}`, label: kinds[k].label }))}
      />
      <UserIdPages query={q} empty={kinds[kind].empty} action={(p) => <Toggle profile={p} kind={kind} />} />
    </>
  );
}

function Toggle({ profile, kind }: { profile: Profile; kind: HiddenKind }) {
  const rel = useRelationship(profile.userId);
  const { run, pending, dialog } = useBlockMute(profile.userId, profile.handle);
  if (!rel) return <Button variant="outline" disabled className="w-28" aria-busy />;
  const on = kind === "blocked" ? rel.blocking : rel.muting;
  const label = kind === "blocked" ? (on ? "解除封鎖" : "封鎖") : on ? "解除靜音" : "靜音";
  return (
    <>
      <Button
        variant={on ? "outline" : kind === "blocked" ? "destructive" : "secondary"}
        className="w-28"
        disabled={pending}
        aria-label={`${label} @${profile.handle}`}
        onClick={() => run(kind === "blocked" ? (on ? "unblock" : "block") : on ? "unmute" : "mute")}
      >
        {label}
      </Button>
      {dialog}
    </>
  );
}
