"use client";

import { useMutation } from "@connectrpc/connect-query";
import { useEffect, useRef, useState } from "react";

import { MediaPurpose } from "@/gen/twitterlike/media/v1/media_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/input";
import { IMAGE_TYPES } from "@/features/media/upload";
import { checkImageFile, MAX_MB, uploadErrorMessage, useImageUpload } from "@/features/media/use-image-upload";
import { useCurrentUser } from "@/features/session/current-user";
import { useSetMyProfile } from "@/features/settings/me-cache";

/**
 * 頭像：選檔 → CreateUpload → 直傳物件儲存 → CompleteUpload（服務端裁成正方形並縮圖）→ SetAvatar。
 * 上傳期間先以本機預覽顯示。
 */
export function AvatarField({ disabled }: { disabled: boolean }) {
  const { profile } = useCurrentUser();
  const setMe = useSetMyProfile();
  const inputRef = useRef<HTMLInputElement>(null);
  const [preview, setPreview] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState<string | null>(null);

  const uploadImage = useImageUpload();
  const setAvatar = useMutation(UserService.method.setAvatar);
  const removeAvatar = useMutation(UserService.method.removeAvatar);

  useEffect(() => () => void (preview && URL.revokeObjectURL(preview)), [preview]);

  const upload = async (file: File) => {
    setError(null);
    setStatus(null);
    const invalid = checkImageFile(file);
    if (invalid) return setError(invalid);

    setBusy(true);
    setPreview(URL.createObjectURL(file));
    try {
      const media = await uploadImage(file, MediaPurpose.AVATAR);
      const res = await setAvatar.mutateAsync({ mediaId: media.mediaId });
      if (res.profile) setMe(res.profile);
      setStatus("已更新頭像");
    } catch (err) {
      setError(uploadErrorMessage(err));
    } finally {
      setBusy(false);
      setPreview(null);
    }
  };

  const remove = async () => {
    setError(null);
    setStatus(null);
    setBusy(true);
    try {
      const res = await removeAvatar.mutateAsync({});
      if (res.profile) setMe(res.profile);
      setStatus("已移除頭像");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex items-center gap-4">
      <Avatar
        src={preview ?? profile.avatarUrl}
        name={profile.displayName || profile.handle}
        size="lg"
        className={busy && preview ? "opacity-60" : undefined}
      />
      <div className="flex min-w-0 flex-col gap-2">
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" disabled={disabled || busy} onClick={() => inputRef.current?.click()}>
            {busy && preview ? "上傳中…" : profile.avatarUrl ? "更換頭像" : "上傳頭像"}
          </Button>
          {profile.avatarUrl && (
            <Button variant="ghost" size="sm" disabled={disabled || busy} onClick={remove}>
              移除頭像
            </Button>
          )}
        </div>
        <p className="text-caption text-muted-foreground">JPEG、PNG、WebP 或 GIF，{MAX_MB} MB 以內；會從中間裁成正方形。</p>
        <FormError>{error ?? undefined}</FormError>
        {status && !error && (
          <p role="status" className="text-body-sm text-muted-foreground">
            {status}
          </p>
        )}
      </div>
      <input
        ref={inputRef}
        type="file"
        // 只列出支援的格式：iOS Safari 會把 HEIC 照片轉成 JPEG
        accept={IMAGE_TYPES.join(",")}
        aria-label="選擇頭像圖片"
        className="hidden"
        onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = ""; // 讓同一個檔案可以再選一次
          if (file) void upload(file);
        }}
      />
    </div>
  );
}
