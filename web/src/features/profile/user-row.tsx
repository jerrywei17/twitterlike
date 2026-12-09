"use client";

import Link from "next/link";
import type { ReactNode } from "react";

import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { Avatar } from "@/components/ui/avatar";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { FollowButton } from "@/features/profile/follow-button";
import { ProtectedBadge } from "@/features/profile/protected-badge";

/**
 * 使用者列表的一列：頭像、名稱、自我介紹；右側預設是追蹤按鈕（登入且不是自己時），可用 action 換掉。
 * @param note 名稱上方的小字（例如推薦的原因）
 */
export function UserRow({ profile, action, note }: { profile: Profile; action?: ReactNode; note?: ReactNode }) {
  const viewer = useOptionalCurrentUser();
  const name = profile.displayName || profile.handle;
  return (
    <div className="flex gap-3 border-b px-4 py-3 hover:bg-muted/50">
      <Link href={`/${profile.handle}`} className="shrink-0">
        <Avatar src={profile.avatarUrl} name={name} />
      </Link>
      <div className="min-w-0 flex-1">
        {note && <p className="truncate text-caption text-muted-foreground">{note}</p>}
        <div className="flex items-start justify-between gap-3">
          <Link href={`/${profile.handle}`} className="min-w-0">
            <p className="flex items-center gap-1 text-body-strong">
              <span className="truncate hover:underline">{name}</span>
              <ProtectedBadge profile={profile} />
            </p>
            <p className="truncate text-body text-muted-foreground">@{profile.handle}</p>
          </Link>
          {action ?? (viewer && viewer.profile.userId !== profile.userId && <FollowButton userId={profile.userId} />)}
        </div>
        {profile.bio && <p className="mt-1 line-clamp-2 text-body">{profile.bio}</p>}
      </div>
    </div>
  );
}
