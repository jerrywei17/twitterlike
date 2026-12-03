"use client";

import { useEffect, useState } from "react";

import type { MediaPurpose } from "@/gen/twitterlike/media/v1/media_pb";
import type { Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { checkImageFile, uploadErrorMessage, useImageUpload } from "@/features/media/use-image-upload";
import { useSetMyProfile } from "@/features/settings/me-cache";

/**
 * 個人檔案圖片（頭像、封面）：選檔 → 上傳並由服務端處理 → set；remove 移除。上傳期間 preview 是本機預覽。
 * @param noun 用在狀態訊息（「已更新頭像」）
 */
export function useProfileImage({
  purpose,
  noun,
  set,
  remove,
}: {
  purpose: MediaPurpose;
  noun: string;
  set: (mediaId: bigint) => Promise<{ profile?: Profile }>;
  remove: () => Promise<{ profile?: Profile }>;
}) {
  const setMe = useSetMyProfile();
  const uploadImage = useImageUpload();
  const [preview, setPreview] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState<string | null>(null);

  useEffect(() => () => void (preview && URL.revokeObjectURL(preview)), [preview]);

  const upload = async (file: File) => {
    setError(null);
    setStatus(null);
    const invalid = checkImageFile(file);
    if (invalid) return setError(invalid);
    setBusy(true);
    setPreview(URL.createObjectURL(file));
    try {
      const media = await uploadImage(file, purpose);
      const res = await set(media.mediaId);
      if (res.profile) setMe(res.profile);
      setStatus(`已更新${noun}`);
    } catch (err) {
      setError(uploadErrorMessage(err));
    } finally {
      setBusy(false);
      setPreview(null);
    }
  };

  const clear = async () => {
    setError(null);
    setStatus(null);
    setBusy(true);
    try {
      const res = await remove();
      if (res.profile) setMe(res.profile);
      setStatus(`已移除${noun}`);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return { preview, busy, error, status, upload, clear };
}
