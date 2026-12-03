"use client";

import { useState, useTransition } from "react";

import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { FormError, Input, Label } from "@/components/ui/input";
import { deleteAccount } from "@/lib/session/actions";
import { GoogleButton } from "@/features/auth/google-button";
import { useCurrentUser } from "@/features/session/current-user";
import { useSessionChange } from "@/features/session/use-session-change";

/**
 * 永久刪除帳號。需再次確認身分：有密碼的帳號輸入密碼；只用 Google 登入的帳號重新以 Google 驗證。
 * @param googleClientId 未設定時，只用 Google 登入的帳號無法在這裡刪除
 */
export function DeleteAccount({ googleClientId }: { googleClientId?: string }) {
  const { account } = useCurrentUser();
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string>();
  const [next, setNext] = useState<string>();
  const [pending, startTransition] = useTransition();
  useSessionChange(next);

  const close = () => {
    if (pending) return;
    setOpen(false);
    setPassword("");
    setError(undefined);
  };

  return (
    <div className="flex flex-col items-start gap-2">
      <p className="text-body-sm text-muted-foreground">
        永久刪除你的帳號，以及你的貼文、按讚、轉推、追蹤關係、通知與頭像。刪除後無法復原。
      </p>
      <Button variant="outline" className="border-destructive text-destructive hover:bg-destructive/10" onClick={() => setOpen(true)}>
        刪除帳號
      </Button>

      <Dialog open={open} title="永久刪除帳號？" pending={pending || !!next} onClose={close}>
        <p className="text-body text-muted-foreground">所有資料都會被刪除且無法復原，其他人將看不到你的個人檔案與貼文。</p>
        {account.hasPassword ? (
          <form
            className="flex flex-col gap-3"
            onSubmit={(e) => {
              e.preventDefault();
              startTransition(async () => {
                setError(undefined);
                const res = await deleteAccount({ password });
                if (res.error) setError(res.error);
                else setNext(res.next);
              });
            }}
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor="delete-password">輸入密碼以確認</Label>
              <Input
                id="delete-password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
              />
            </div>
            <FormError>{error}</FormError>
            <Button type="submit" variant="destructive" size="lg" disabled={!password || pending || !!next}>
              {pending || next ? "刪除中…" : "永久刪除"}
            </Button>
            <Button variant="outline" size="lg" onClick={close} disabled={pending || !!next}>
              取消
            </Button>
          </form>
        ) : googleClientId ? (
          <div className="flex flex-col gap-3">
            <p className="text-body-sm">請用綁定的 Google 帳號再次驗證，驗證後會立即刪除。</p>
            {open && (
              <GoogleButton
                clientId={googleClientId}
                context="use"
                onCredential={async (credential) => {
                  const res = await deleteAccount({ googleCredential: credential });
                  if (res.next) setNext(res.next);
                  return res;
                }}
              />
            )}
            <Button variant="outline" size="lg" onClick={close} disabled={!!next}>
              取消
            </Button>
          </div>
        ) : (
          <div className="flex flex-col gap-3">
            <p role="alert" className="text-body-sm text-destructive">
              目前無法用 Google 確認身分，請稍後再試。
            </p>
            <Button variant="outline" size="lg" onClick={close}>
              關閉
            </Button>
          </div>
        )}
      </Dialog>
    </div>
  );
}
