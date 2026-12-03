"use client";

import { useMutation } from "@connectrpc/connect-query";

import { MediaPurpose } from "@/gen/twitterlike/media/v1/media_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { cn } from "@/lib/cn";
import { MAX_MB } from "@/features/media/use-image-upload";
import { useCurrentUser } from "@/features/session/current-user";
import { ImageFieldControls } from "@/features/settings/image-field-controls";
import { useProfileImage } from "@/features/settings/use-profile-image";

/** 個人頁封面圖（3:1）：流程同頭像，服務端置中裁成 1500×500。 */
export function BannerField({ disabled }: { disabled: boolean }) {
  const { profile } = useCurrentUser();
  const setBanner = useMutation(UserService.method.setBanner);
  const removeBanner = useMutation(UserService.method.removeBanner);
  const img = useProfileImage({
    purpose: MediaPurpose.PROFILE_BANNER,
    noun: "封面",
    set: (mediaId) => setBanner.mutateAsync({ mediaId }),
    remove: () => removeBanner.mutateAsync({}),
  });
  const src = img.preview ?? profile.bannerUrl;

  return (
    <div className="flex flex-col gap-3">
      <div className={cn("aspect-3/1 w-full overflow-hidden rounded-md bg-muted", img.busy && img.preview && "opacity-60")}>
        {/* eslint-disable-next-line @next/next/no-img-element -- 來源是媒體 CDN，與頭像相同先用 <img> */}
        {src && <img src={src} alt="" className="size-full object-cover" />}
      </div>
      <ImageFieldControls
        img={img}
        disabled={disabled}
        noun="封面"
        hasImage={!!profile.bannerUrl}
        hint={`JPEG、PNG、WebP 或 GIF，${MAX_MB} MB 以內；會從中間裁成 3:1。`}
      />
    </div>
  );
}
