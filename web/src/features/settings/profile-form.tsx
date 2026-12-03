"use client";

import { useMutation } from "@connectrpc/connect-query";
import { useState } from "react";

import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { FormError, Input, Label } from "@/components/ui/input";
import { useCurrentUser } from "@/features/session/current-user";
import { useSetMyProfile } from "@/features/settings/me-cache";
import { tweetLength } from "@/features/tweet/format";

// 與後端一致（以 Unicode code point 計算）
const MAX_NAME = 50;
const MAX_BIO = 160;

/** 顯示名稱與自我介紹。 */
export function ProfileForm({ disabled }: { disabled: boolean }) {
  const { profile } = useCurrentUser();
  const [name, setName] = useState(profile.displayName);
  const [bio, setBio] = useState(profile.bio);
  const [saved, setSaved] = useState(false);
  const setMe = useSetMyProfile();
  const update = useMutation(UserService.method.updateProfile, {
    onSuccess: (res) => {
      if (res.profile) {
        setMe(res.profile);
        // 以後端正規化後的值為準（例如去掉頭尾空白）
        setName(res.profile.displayName);
        setBio(res.profile.bio);
      }
      setSaved(true);
    },
  });

  const nameLen = tweetLength(name);
  const bioLen = tweetLength(bio);
  const changed = name !== profile.displayName || bio !== profile.bio;
  const valid = nameLen <= MAX_NAME && bioLen <= MAX_BIO;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (!changed || !valid) return;
        setSaved(false);
        update.mutate({
          displayName: name !== profile.displayName ? name.trim() : undefined,
          bio: bio !== profile.bio ? bio : undefined,
        });
      }}
    >
      <div className="flex items-center gap-4">
        <Avatar src={profile.avatarUrl} name={name || profile.handle} size="lg" />
        <p className="text-body-sm text-muted-foreground">頭像目前會使用 Google 帳號的大頭貼，上傳功能之後提供。</p>
      </div>

      <Field label="顯示名稱" htmlFor="displayName" count={nameLen} max={MAX_NAME}>
        <Input
          id="displayName"
          value={name}
          disabled={disabled}
          // 顯示名稱不可含換行；貼上時把換行換成空白
          onChange={(e) => {
            setName(e.target.value.replace(/[\r\n]+/g, " "));
            setSaved(false);
          }}
          placeholder={profile.handle}
        />
      </Field>

      <Field label="自我介紹" htmlFor="bio" count={bioLen} max={MAX_BIO}>
        <textarea
          id="bio"
          value={bio}
          disabled={disabled}
          rows={3}
          onChange={(e) => {
            setBio(e.target.value);
            setSaved(false);
          }}
          className="w-full resize-none rounded-md border border-input bg-background px-3 py-2 text-body placeholder:text-muted-foreground focus-visible:border-ring focus-visible:outline-none disabled:opacity-50"
        />
      </Field>

      {update.isError && <FormError>{errorMessage(update.error)}</FormError>}
      <div className="flex items-center justify-end gap-3">
        {saved && !changed && (
          <p role="status" className="text-body-sm text-muted-foreground">
            已儲存
          </p>
        )}
        <Button type="submit" disabled={disabled || !changed || !valid || update.isPending}>
          儲存
        </Button>
      </div>
    </form>
  );
}

export function Field({
  label,
  htmlFor,
  count,
  max,
  children,
}: {
  label: string;
  htmlFor: string;
  count?: number;
  max?: number;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex justify-between">
        <Label htmlFor={htmlFor}>{label}</Label>
        {max !== undefined && count !== undefined && (
          <span className={cn("text-caption tabular-nums", count > max ? "text-destructive" : "text-muted-foreground")}>
            {count}/{max}
          </span>
        )}
      </div>
      {children}
    </div>
  );
}
