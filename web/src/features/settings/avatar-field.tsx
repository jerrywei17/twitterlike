"use client";

import { useMutation } from "@connectrpc/connect-query";

import { MediaPurpose } from "@/gen/twitterlike/media/v1/media_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { Avatar } from "@/components/ui/avatar";
import { MAX_MB } from "@/features/media/use-image-upload";
import { useCurrentUser } from "@/features/session/current-user";
import { ImageFieldControls } from "@/features/settings/image-field-controls";
import { useProfileImage } from "@/features/settings/use-profile-image";

/**
 * 頭像：選檔 → CreateUpload → 直傳物件儲存 → CompleteUpload（服務端裁成正方形並縮圖）→ SetAvatar。
 * 上傳期間先以本機預覽顯示。
 */
export function AvatarField({ disabled }: { disabled: boolean }) {
  const { profile } = useCurrentUser();
  const setAvatar = useMutation(UserService.method.setAvatar);
  const removeAvatar = useMutation(UserService.method.removeAvatar);
  const img = useProfileImage({
    purpose: MediaPurpose.AVATAR,
    noun: "頭像",
    set: (mediaId) => setAvatar.mutateAsync({ mediaId }),
    remove: () => removeAvatar.mutateAsync({}),
  });

  return (
    <div className="flex items-center gap-4">
      <Avatar
        src={img.preview ?? profile.avatarUrl}
        name={profile.displayName || profile.handle}
        size="lg"
        className={img.busy && img.preview ? "opacity-60" : undefined}
      />
      <ImageFieldControls
        img={img}
        disabled={disabled}
        noun="頭像"
        hasImage={!!profile.avatarUrl}
        hint={`JPEG、PNG、WebP 或 GIF，${MAX_MB} MB 以內；會從中間裁成正方形。`}
      />
    </div>
  );
}
