"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useEffect, useState } from "react";

import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { Button } from "@/components/ui/button";
import { FormError, Input } from "@/components/ui/input";
import { useCurrentUser } from "@/features/session/current-user";
import { Field } from "@/features/settings/profile-form";
import { useSetMyProfile } from "@/features/settings/me-cache";

// 與後端一致：4–15 個英文字母、數字、底線。保留字由後端判斷。
const HANDLE_RE = /^[A-Za-z0-9_]{4,15}$/;
const DEBOUNCE_MS = 400;

const reasons: Record<string, string> = {
  INVALID: "只能使用 4–15 個英文字母、數字或底線。",
  RESERVED: "這個名稱無法使用。",
  TAKEN: "這個名稱已被使用。",
};

/** 變更 @handle：輸入時檢查是否可用，送出後立即生效。 */
export function HandleForm({ disabled }: { disabled: boolean }) {
  const { profile } = useCurrentUser();
  const [value, setValue] = useState(profile.handle);
  const handle = value.trim().replace(/^@/, "");
  const debounced = useDebounced(handle, DEBOUNCE_MS);
  const formatOk = HANDLE_RE.test(handle);
  // 只改大小寫也算變更（後端保留使用者輸入的大小寫）
  const changed = handle !== profile.handle;
  const sameUser = handle.toLowerCase() === profile.handle.toLowerCase();

  const check = useQuery(
    UserService.method.checkHandleAvailability,
    { handle: debounced },
    { enabled: !disabled && changed && !sameUser && HANDLE_RE.test(debounced), staleTime: 10_000 },
  );
  const setMe = useSetMyProfile();
  const change = useMutation(UserService.method.changeHandle, {
    onSuccess: (res) => {
      if (res.profile) setMe(res.profile);
    },
  });

  const checking = !sameUser && formatOk && (debounced !== handle || check.isFetching);
  const available = sameUser || (check.data?.available === true && debounced === handle);
  let hint: string | undefined;
  if (changed && !formatOk) hint = reasons.INVALID;
  else if (changed && !checking && check.data && !check.data.available && debounced === handle)
    hint = reasons[check.data.reason] ?? "無法使用。";

  const mutationError = change.error
    ? ConnectError.from(change.error).code === Code.AlreadyExists
      ? reasons.TAKEN
      : ConnectError.from(change.error).code === Code.InvalidArgument
        ? reasons.RESERVED
        : errorMessage(change.error)
    : undefined;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (changed && formatOk && available) change.mutate({ handle });
      }}
    >
      <Field label="使用者名稱" htmlFor="handle">
        <div className="relative">
          <span className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-body text-muted-foreground">@</span>
          <Input
            id="handle"
            value={value}
            disabled={disabled}
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            maxLength={16}
            aria-invalid={hint ? true : undefined}
            aria-describedby="handle-hint"
            onChange={(e) => {
              setValue(e.target.value);
              change.reset();
            }}
            className="pl-7"
          />
        </div>
      </Field>
      <p id="handle-hint" aria-live="polite" className="-mt-2 min-h-5 text-body-sm">
        {hint ? (
          <span className="text-destructive">{hint}</span>
        ) : changed && checking ? (
          <span className="text-muted-foreground">檢查中…</span>
        ) : changed && available ? (
          <span className="text-success">可以使用</span>
        ) : change.isSuccess ? (
          <span className="text-muted-foreground">已更新。舊的個人檔案網址將無法使用。</span>
        ) : (
          <span className="text-muted-foreground">你的個人檔案網址：/{profile.handle}</span>
        )}
      </p>
      <FormError>{mutationError}</FormError>
      <div className="flex justify-end">
        <Button type="submit" disabled={disabled || !changed || !formatOk || !available || checking || change.isPending}>
          變更
        </Button>
      </div>
    </form>
  );
}

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return v;
}
