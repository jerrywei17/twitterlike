"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useInfiniteQuery, useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Info, LogOut, ShieldCheck, ShieldOff, Trash2, UserMinus, UserPlus, Users } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { DirectMessageService, GroupEventType, type DirectMessage, type Group } from "@/gen/twitterlike/dm/v1/dm_pb";
import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorInfoMetadata, errorInfoReason, errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Dialog } from "@/components/ui/dialog";
import { FormError, Input, Label } from "@/components/ui/input";
import { MoreMenu } from "@/components/ui/menu";
import { invalidateDm, useInboxSync, useTypingUsers } from "@/features/messages/inbox";
import { Bubble, MessageComposer, useMarkRead, useScrollToNewest } from "@/features/messages/thread";
import { UserPicker } from "@/features/messages/user-picker";
import { useBlockedUsers } from "@/features/profile/relationship";
import { useCurrentUser } from "@/features/session/current-user";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";

export const MAX_GROUP_MEMBERS = 50;
export const MAX_GROUP_NAME_LENGTH = 50;

type Profiles = Map<string, Profile>;

/** 批次取得 userIds 的個人檔案（帳號已不存在的不會出現）。 */
export function useProfiles(userIds: bigint[]): { profiles: Profiles; pending: boolean } {
  const ids = [...new Set(userIds.filter((id) => id > 0n).map(String))].sort().map(BigInt);
  const q = useQuery(UserService.method.batchGetProfiles, { userIds: ids }, { enabled: ids.length > 0 });
  return {
    profiles: new Map((q.data?.profiles ?? []).map((p) => [String(p.userId), p])),
    pending: ids.length > 0 && q.isPending,
  };
}

function displayName(id: bigint, profiles: Profiles, myId: bigint): string {
  if (id === myId) return "你";
  const p = profiles.get(String(id));
  return p ? p.displayName || `@${p.handle}` : "已刪除的帳號";
}

/** 群組的標題：有名稱用名稱，否則列出其他成員（最多 3 位）。 */
export function groupTitle(g: Group, profiles: Profiles, myId: bigint): string {
  if (g.name) return g.name;
  const others = g.members.filter((m) => m.userId !== myId);
  const names = others.slice(0, 3).map((m) => displayName(m.userId, profiles, myId));
  if (names.length === 0) return "只有你的群組";
  return others.length > 3 ? `${names.join("、")} 等 ${others.length} 人` : names.join("、");
}

/** 群組頭像：一般大小的圓形人群圖示。 */
export function GroupAvatar({ className }: { className?: string }) {
  return (
    <span className={cn("flex size-avatar-md shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground", className)}>
      <Users className="size-icon-md" aria-hidden />
    </span>
  );
}

/** 系統訊息（成員變更、改名、管理員）的文字。 */
export function eventText(m: DirectMessage, profiles: Profiles, myId: bigint): string {
  const ev = m.groupEvent!;
  const actor = displayName(m.senderId, profiles, myId);
  const targets = ev.targetUserIds.map((id) => displayName(id, profiles, myId)).join("、");
  switch (ev.type) {
    case GroupEventType.CREATED:
      return `${actor}建立了群組`;
    case GroupEventType.MEMBERS_ADDED:
      return `${actor}新增了 ${targets}`;
    case GroupEventType.MEMBER_REMOVED:
      return `${actor}將 ${targets} 移出群組`;
    case GroupEventType.MEMBER_LEFT:
      return `${actor}退出了群組`;
    case GroupEventType.RENAMED:
      return ev.name ? `${actor}將群組名稱改為「${ev.name}」` : `${actor}移除了群組名稱`;
    case GroupEventType.ADMIN_GRANTED:
      return m.senderId === 0n ? `${targets} 成為管理員` : `${actor}將 ${targets} 設為管理員`;
    case GroupEventType.ADMIN_REVOKED:
      return `${actor}取消了 ${targets} 的管理員`;
    default:
      return "群組有更新";
  }
}

/** 對話列表與系統訊息需要的使用者：成員、傳送者、系統訊息提到的人。 */
function userIdsOf(group: Group | undefined, messages: DirectMessage[]): bigint[] {
  return [...(group?.members.map((m) => m.userId) ?? []), ...messages.flatMap((m) => [m.senderId, ...(m.groupEvent?.targetUserIds ?? [])])];
}

function notFoundText(err: unknown): string {
  return ConnectError.from(err).code === Code.NotFound ? "找不到這個群組，你可能已經不在群組中。" : errorMessage(err);
}

/** 群組對話頁。 */
export function GroupThreadPage({ groupId }: { groupId: bigint }) {
  const { profile: me, account } = useCurrentUser();
  const { live } = useInboxSync();
  const q = useInfiniteQuery(
    DirectMessageService.method.listDirectMessages,
    { groupId, pageSize: 30, pageToken: "" },
    {
      pageParamKey: "pageToken",
      getNextPageParam: (last) => last.nextPageToken || undefined,
      refetchInterval: live ? false : 10_000,
      retry: (n, err) => ConnectError.from(err).code !== Code.NotFound && n < 3,
    },
  );
  const group = q.data?.pages[0]?.group;
  const messages = (q.data?.pages.flatMap((p) => p.messages) ?? []).slice().reverse();
  const { profiles, pending } = useProfiles(userIdsOf(group, messages));
  // 你封鎖的成員（與傳送者）：訊息摺疊、不顯示正在輸入
  const blocked = useBlockedUsers(userIdsOf(group, messages).filter((id) => id !== me.userId));
  useMarkRead({ groupId }, messages, me.userId);
  const end = useScrollToNewest(messages.at(-1)?.id);
  const title = group ? groupTitle(group, profiles, me.userId) : "群組";

  // 每位其他成員的已讀位置：顯示在他讀到的最新一則一般訊息下方（不顯示在他自己傳的訊息下）
  const readers = new Map<bigint, Profile[]>();
  for (const member of group?.members ?? []) {
    if (member.userId === me.userId) continue;
    const at = messages.findLast((m) => !m.groupEvent && m.id <= member.lastReadMessageId);
    const p = profiles.get(String(member.userId));
    if (!at || !p || at.senderId === member.userId) continue;
    readers.set(at.id, [...(readers.get(at.id) ?? []), p]);
  }

  return (
    <AppShell
      fill
      title={
        <div className="flex items-center gap-3">
          <Link href="/messages" aria-label="返回訊息" className="-m-2 rounded-full p-2 hover:bg-muted">
            <ArrowLeft className="size-icon-md" aria-hidden />
          </Link>
          <span className="min-w-0 truncate">{title}</span>
          {group && (
            <Link
              href={`/messages/g/${groupId}/info`}
              aria-label="群組資訊"
              className="-m-2 ml-auto shrink-0 rounded-full p-2 hover:bg-muted"
            >
              <Info className="size-icon-md" aria-hidden />
            </Link>
          )}
          {group && account.emailVerified && <GroupConversationMenu groupId={groupId} />}
        </div>
      }
    >
      {q.isPending || (pending && messages.length > 0) ? (
        <TweetSkeleton />
      ) : q.isError ? (
        <p className="p-8 text-center text-body text-muted-foreground">{notFoundText(q.error)}</p>
      ) : (
        <div className="flex flex-1 flex-col">
          <div className="flex-1 px-4 py-3">
            {q.hasNextPage && (
              <div className="mb-3 text-center">
                <Button variant="ghost" size="sm" onClick={() => void q.fetchNextPage()} disabled={q.isFetchingNextPage}>
                  載入較早的訊息
                </Button>
              </div>
            )}
            <ol aria-label={`${title} 的訊息`} className="flex flex-col gap-2">
              {messages.map((m, i) =>
                m.groupEvent ? (
                  <li key={String(m.id)} className="py-1 text-center text-caption text-muted-foreground">
                    {eventText(m, profiles, me.userId)}
                  </li>
                ) : (
                  <Bubble
                    key={String(m.id)}
                    m={m}
                    target={{ groupId }}
                    mine={m.senderId === me.userId}
                    blocked={blocked.has(String(m.senderId))}
                    // 別人的訊息標上名字；同一人連續傳時只標第一則
                    sender={
                      m.senderId !== me.userId && (messages[i - 1]?.senderId !== m.senderId || !!messages[i - 1]?.groupEvent)
                        ? profiles.get(String(m.senderId))
                        : undefined
                    }
                    readers={readers.get(m.id)}
                  />
                ),
              )}
            </ol>
            <GroupTypingStatus groupId={groupId} profiles={profiles} blocked={blocked} />
            <div ref={end} />
          </div>
          <div className="sticky bottom-14 border-t bg-background sm:bottom-0">
            {!account.emailVerified ? (
              <p className="px-4 py-3 text-body-sm text-muted-foreground">
                驗證 email 後就可以傳送訊息。
                <Link href="/verify-email" className="ml-1 text-link hover:underline">
                  前往驗證
                </Link>
              </p>
            ) : (
              <MessageComposer target={{ groupId }} />
            )}
          </div>
        </div>
      )}
    </AppShell>
  );
}

/** 群組中正在輸入的成員（不含你封鎖的人）。 */
function GroupTypingStatus({ groupId, profiles, blocked }: { groupId: bigint; profiles: Profiles; blocked: Set<string> }) {
  const typing = useTypingUsers({ groupId }).filter((id) => !blocked.has(String(id)) && profiles.has(String(id)));
  const names = typing.map((id) => {
    const p = profiles.get(String(id))!;
    return p.displayName || `@${p.handle}`;
  });
  const text =
    names.length === 0 ? "" : names.length <= 2 ? `${names.join("、")} 正在輸入…` : `${names[0]} 和其他 ${names.length - 1} 人正在輸入…`;
  return (
    <p role="status" className="mt-2 min-h-5 text-body-sm text-muted-foreground">
      {text}
    </p>
  );
}

/** 群組對話頁標題列的選單：刪除對話（只對自己，仍在群組中）。 */
function GroupConversationMenu({ groupId }: { groupId: bigint }) {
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
        className="shrink-0"
        items={[{ label: "刪除對話", icon: Trash2, destructive: true, onSelect: () => (del.reset(), setConfirming(true)) }]}
      />
      {confirming && (
        <ConfirmDialog
          open
          title="要刪除對話嗎？"
          description="目前的訊息會從你的對話中刪除，其他成員仍看得到。你仍在群組中：有新訊息時對話會重新出現。要離開群組請在群組資訊中退出。"
          confirmLabel="刪除"
          destructive
          pending={del.isPending}
          error={del.isError ? errorMessage(del.error) : undefined}
          onConfirm={() => del.mutate({ groupId })}
          onClose={() => setConfirming(false)}
        />
      )}
    </>
  );
}

/** 加入成員失敗的訊息：指出是哪一位。 */
export function addMembersError(err: unknown, picked: Profile[]): string {
  const e = ConnectError.from(err);
  const reason = errorInfoReason(e);
  if (reason === "GROUP_FULL") return `群組最多 ${MAX_GROUP_MEMBERS} 人。`;
  if (e.code === Code.PermissionDenied && reason?.startsWith("DM_DENIED_REASON_")) {
    const id = errorInfoMetadata(e, "user_id");
    const p = picked.find((x) => String(x.userId) === id);
    const who = p ? p.displayName || `@${p.handle}` : "其中一位";
    if (reason === "DM_DENIED_REASON_SUSPENDED") return `無法加入 ${who}：這個帳號已被停權。`;
    if (reason === "DM_DENIED_REASON_BLOCKED") return `無法加入 ${who}。`;
    return `無法加入 ${who}：只能加入你可以直接傳訊息的人（對方追蹤你，或你們聊過）。`;
  }
  return errorMessage(e);
}

/** 群組資訊：名稱、成員、管理員操作、新增成員、退出。 */
export function GroupInfoPage({ groupId }: { groupId: bigint }) {
  const { profile: me, account } = useCurrentUser();
  useInboxSync();
  const q = useQuery(
    DirectMessageService.method.getGroup,
    { groupId },
    { retry: (n, err) => ConnectError.from(err).code !== Code.NotFound && n < 3 },
  );
  const group = q.data?.group;
  const { profiles, pending } = useProfiles(group?.members.map((m) => m.userId) ?? []);
  const self = group?.members.find((m) => m.userId === me.userId);
  const admin = !!self?.admin && account.emailVerified;
  const [adding, setAdding] = useState(false);
  const [leaving, setLeaving] = useState(false);

  return (
    <AppShell
      title={
        <div className="flex items-center gap-3">
          <Link href={`/messages/g/${groupId}`} aria-label="返回對話" className="-m-2 rounded-full p-2 hover:bg-muted">
            <ArrowLeft className="size-icon-md" aria-hidden />
          </Link>
          <span>群組資訊</span>
        </div>
      }
    >
      {q.isPending || pending ? (
        <TweetSkeleton />
      ) : q.isError || !group ? (
        <p className="p-8 text-center text-body text-muted-foreground">{q.isError ? notFoundText(q.error) : "找不到這個群組。"}</p>
      ) : (
        <div className="flex flex-col">
          {admin ? (
            <RenameForm key={group.name} group={group} />
          ) : (
            <div className="border-b px-4 py-4">
              <p className="text-title">{groupTitle(group, profiles, me.userId)}</p>
              {!self?.admin && <p className="mt-1 text-body-sm text-muted-foreground">只有管理員可以改名、移除成員。</p>}
            </div>
          )}
          <div className="flex items-center justify-between px-4 pt-4 pb-2">
            <h2 className="text-body-strong">
              成員（{group.members.length}/{MAX_GROUP_MEMBERS}）
            </h2>
            {account.emailVerified && group.members.length < MAX_GROUP_MEMBERS && (
              <Button variant="outline" size="sm" onClick={() => setAdding(true)}>
                <UserPlus className="size-icon-sm" aria-hidden />
                新增成員
              </Button>
            )}
          </div>
          <ul aria-label="成員">
            {group.members.map((m) => {
              const p = profiles.get(String(m.userId));
              const name = p ? p.displayName || p.handle : "已刪除的帳號";
              return (
                <li key={String(m.userId)} className="flex items-center gap-3 px-4 py-2">
                  <Avatar src={p?.avatarUrl} name={name} />
                  <div className="min-w-0 flex-1">
                    {p ? (
                      <Link href={`/${p.handle}`} className="block truncate text-body-strong hover:underline">
                        {name}
                        {m.userId === me.userId && "（你）"}
                      </Link>
                    ) : (
                      <span className="block truncate text-body-strong">{name}</span>
                    )}
                    {p && <span className="block truncate text-body-sm text-muted-foreground">@{p.handle}</span>}
                  </div>
                  {m.admin && <span className="shrink-0 rounded-full bg-muted px-2 text-caption leading-5">管理員</span>}
                  {admin && m.userId !== me.userId && <MemberMenu groupId={groupId} userId={m.userId} name={name} isAdmin={m.admin} />}
                </li>
              );
            })}
          </ul>
          {account.emailVerified && (
            <div className="mt-4 border-t px-4 py-3">
              <Button variant="ghost" className="text-destructive" onClick={() => setLeaving(true)}>
                <LogOut className="size-icon-sm" aria-hidden />
                退出群組
              </Button>
            </div>
          )}
          {adding && <AddMembersDialog group={group} onClose={() => setAdding(false)} />}
          {leaving && <LeaveDialog groupId={groupId} onClose={() => setLeaving(false)} />}
        </div>
      )}
    </AppShell>
  );
}

function RenameForm({ group }: { group: Group }) {
  const queryClient = useQueryClient();
  const [name, setName] = useState(group.name);
  const rename = useMutation(DirectMessageService.method.renameGroup, { onSuccess: () => void invalidateDm(queryClient) });
  const over = [...name].length > MAX_GROUP_NAME_LENGTH;
  return (
    <form
      className="flex flex-col gap-2 border-b px-4 py-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (!over) rename.mutate({ groupId: group.id, name: name.trim() });
      }}
    >
      <Label htmlFor="group-name">群組名稱</Label>
      <div className="flex gap-2">
        <Input id="group-name" value={name} placeholder="沒有名稱時顯示成員的名字" onChange={(e) => setName(e.target.value)} />
        <Button type="submit" disabled={rename.isPending || over || name.trim() === group.name}>
          儲存
        </Button>
      </div>
      {over && <FormError>{`最多 ${MAX_GROUP_NAME_LENGTH} 個字。`}</FormError>}
      {rename.isError && <FormError>{errorMessage(rename.error)}</FormError>}
    </form>
  );
}

function MemberMenu({ groupId, userId, name, isAdmin }: { groupId: bigint; userId: bigint; name: string; isAdmin: boolean }) {
  const queryClient = useQueryClient();
  const [removing, setRemoving] = useState(false);
  const done = () => {
    setRemoving(false);
    void invalidateDm(queryClient);
  };
  const setAdmin = useMutation(DirectMessageService.method.setGroupAdmin, { onSuccess: done });
  const remove = useMutation(DirectMessageService.method.removeGroupMember, { onSuccess: done });
  return (
    <>
      <MoreMenu
        label={`${name} 的選項`}
        className="shrink-0"
        items={[
          isAdmin
            ? { label: "取消管理員", icon: ShieldOff, onSelect: () => setAdmin.mutate({ groupId, userId, admin: false }) }
            : { label: "設為管理員", icon: ShieldCheck, onSelect: () => setAdmin.mutate({ groupId, userId, admin: true }) },
          { label: "從群組移除", icon: UserMinus, destructive: true, onSelect: () => (remove.reset(), setRemoving(true)) },
        ]}
      />
      {setAdmin.isError && <FormError>{errorMessage(setAdmin.error)}</FormError>}
      {removing && (
        <ConfirmDialog
          open
          title={`要將 ${name} 移出群組嗎？`}
          description="對方會從群組中移除，也看不到這個對話了。"
          confirmLabel="移除"
          destructive
          pending={remove.isPending}
          error={remove.isError ? errorMessage(remove.error) : undefined}
          onConfirm={() => remove.mutate({ groupId, userId })}
          onClose={() => setRemoving(false)}
        />
      )}
    </>
  );
}

function AddMembersDialog({ group, onClose }: { group: Group; onClose: () => void }) {
  const queryClient = useQueryClient();
  const [picked, setPicked] = useState<Profile[]>([]);
  const add = useMutation(DirectMessageService.method.addGroupMembers, {
    onSuccess: () => {
      onClose();
      void invalidateDm(queryClient);
    },
  });
  return (
    <Dialog open title="新增成員" pending={add.isPending} onClose={onClose} className="w-md">
      <p className="text-body-sm text-muted-foreground">新成員只看得到加入之後的訊息。</p>
      <UserPicker
        selected={picked}
        onChange={setPicked}
        exclude={group.members.map((m) => m.userId)}
        max={MAX_GROUP_MEMBERS - group.members.length}
      />
      {add.isError && <FormError>{addMembersError(add.error, picked)}</FormError>}
      <div className="flex flex-col gap-2">
        <Button
          size="lg"
          disabled={picked.length === 0 || add.isPending}
          onClick={() => add.mutate({ groupId: group.id, userIds: picked.map((p) => p.userId) })}
        >
          新增
        </Button>
        <Button size="lg" variant="outline" onClick={onClose} disabled={add.isPending}>
          取消
        </Button>
      </div>
    </Dialog>
  );
}

function LeaveDialog({ groupId, onClose }: { groupId: bigint; onClose: () => void }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const leave = useMutation(DirectMessageService.method.leaveGroup, {
    onSuccess: () => {
      // 先關閉：Next 會保留前一頁的隱藏副本，開著的 modal 會讓新頁面無法操作
      onClose();
      void invalidateDm(queryClient);
      router.push("/messages");
    },
  });
  return (
    <ConfirmDialog
      open
      title="要退出群組嗎？"
      description="退出後群組會從你的訊息中移除，其他成員會看到你退出。除非有人再把你加回來，否則無法再看到這個對話。"
      confirmLabel="退出"
      destructive
      pending={leave.isPending}
      error={leave.isError ? errorMessage(leave.error) : undefined}
      onConfirm={() => leave.mutate({ groupId })}
      onClose={onClose}
    />
  );
}

/** 建立群組。 */
export function NewGroupPage() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const { profile: me, account } = useCurrentUser();
  const [picked, setPicked] = useState<Profile[]>([]);
  const [name, setName] = useState("");
  const create = useMutation(DirectMessageService.method.createGroup, {
    onSuccess: (res) => {
      void invalidateDm(queryClient);
      router.push(`/messages/g/${res.group!.id}`);
    },
  });
  const over = [...name].length > MAX_GROUP_NAME_LENGTH;
  const enough = picked.length >= 2;
  return (
    <AppShell
      title={
        <div className="flex items-center gap-3">
          <Link href="/messages" aria-label="返回訊息" className="-m-2 rounded-full p-2 hover:bg-muted">
            <ArrowLeft className="size-icon-md" aria-hidden />
          </Link>
          <span>建立群組</span>
        </div>
      }
    >
      {!account.emailVerified ? (
        <p className="p-8 text-center text-body text-muted-foreground">
          驗證 email 後就可以建立群組。
          <Link href="/verify-email" className="ml-1 text-link hover:underline">
            前往驗證
          </Link>
        </p>
      ) : (
        <form
          className="flex flex-col gap-4 px-4 py-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (enough && !over) create.mutate({ memberUserIds: picked.map((p) => p.userId), name: name.trim() });
          }}
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor="new-group-name">群組名稱（選填）</Label>
            <Input id="new-group-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="沒有名稱時顯示成員的名字" />
            {over && <FormError>{`最多 ${MAX_GROUP_NAME_LENGTH} 個字。`}</FormError>}
          </div>
          <div className="flex flex-col gap-2">
            <span className="text-label">成員（至少 2 位，最多 {MAX_GROUP_MEMBERS - 1} 位）</span>
            <p className="text-body-sm text-muted-foreground">只能加入你可以直接傳訊息的人：對方追蹤你，或你們聊過。</p>
            <UserPicker selected={picked} onChange={setPicked} exclude={[me.userId]} max={MAX_GROUP_MEMBERS - 1} />
          </div>
          {create.isError && <FormError>{addMembersError(create.error, picked)}</FormError>}
          <Button type="submit" size="lg" disabled={!enough || over || create.isPending}>
            建立群組
          </Button>
        </form>
      )}
    </AppShell>
  );
}
