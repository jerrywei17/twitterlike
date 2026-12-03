"use client";

import Link from "next/link";

import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { Avatar } from "@/components/ui/avatar";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { FollowButton } from "@/features/profile/follow-button";

/** 使用者列表的一列：頭像、名稱、自我介紹；登入時顯示追蹤按鈕（自己除外）。 */
export function UserRow({ profile }: { profile: Profile }) {
  const viewer = useOptionalCurrentUser();
  const name = profile.displayName || profile.handle;
  return (
    <div className="flex gap-3 border-b px-4 py-3 hover:bg-muted/50">
      <Link href={`/${profile.handle}`} className="shrink-0">
        <Avatar src={profile.avatarUrl} name={name} />
      </Link>
      <div className="min-w-0 flex-1">
        <div className="flex items-start justify-between gap-3">
          <Link href={`/${profile.handle}`} className="min-w-0">
            <p className="truncate text-body-strong hover:underline">{name}</p>
            <p className="truncate text-body text-muted-foreground">@{profile.handle}</p>
          </Link>
          {viewer && viewer.profile.userId !== profile.userId && <FollowButton userId={profile.userId} />}
        </div>
        {profile.bio && <p className="mt-1 line-clamp-2 text-body">{profile.bio}</p>}
      </div>
    </div>
  );
}
