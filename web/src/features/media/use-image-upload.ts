"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation } from "@connectrpc/connect-query";

import { MediaService, type Media, type MediaPurpose } from "@/gen/twitterlike/media/v1/media_pb";
import { errorMessage } from "@/lib/api/errors";
import { DEFAULT_MAX_BYTES, IMAGE_TYPES, postToStorage, UploadRejectedError } from "@/features/media/upload";

export const MAX_MB = DEFAULT_MAX_BYTES / 1024 / 1024;
export const UNSUPPORTED = "不支援這個檔案，請選擇 JPEG、PNG、WebP 或 GIF 圖片。";
export const TOO_LARGE = `檔案太大，請選擇 ${MAX_MB} MB 以內的圖片。`;

/** 上傳前在瀏覽器先檢查；檔案類型未知（部分瀏覽器）時交給服務端判斷。回傳錯誤訊息或 null。 */
export function checkImageFile(file: File): string | null {
  if (file.type && !IMAGE_TYPES.includes(file.type)) return UNSUPPORTED;
  if (file.size > DEFAULT_MAX_BYTES) return TOO_LARGE;
  return null;
}

/**
 * 上傳一張圖片：CreateUpload → 直傳物件儲存 → CompleteUpload（服務端轉正、縮圖、重新編碼）。
 * 回傳處理完成的媒體；失敗時丟出錯誤，用 uploadErrorMessage 轉成訊息。
 */
export function useImageUpload() {
  const createUpload = useMutation(MediaService.method.createUpload);
  const completeUpload = useMutation(MediaService.method.completeUpload);
  return async (file: File, purpose: MediaPurpose): Promise<Media> => {
    const up = await createUpload.mutateAsync({ purpose });
    if (file.size > Number(up.maxSizeBytes)) throw new UploadRejectedError(413);
    await postToStorage(up, file);
    const res = await completeUpload.mutateAsync({ mediaId: up.mediaId });
    if (!res.media) throw new Error("CompleteUpload returned no media");
    return res.media;
  };
}

export function uploadErrorMessage(err: unknown): string {
  if (err instanceof UploadRejectedError) return err.status === 413 ? TOO_LARGE : `上傳失敗，請確認檔案在 ${MAX_MB} MB 以內後再試一次。`;
  if (err instanceof TypeError) return "無法連線到上傳伺服器，請稍後再試。"; // fetch 網路錯誤
  const e = ConnectError.from(err);
  if (e.code === Code.InvalidArgument) return UNSUPPORTED;
  if (e.code === Code.FailedPrecondition) return "上傳逾時，請再試一次。";
  return errorMessage(e);
}
