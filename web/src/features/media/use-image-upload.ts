"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation } from "@connectrpc/connect-query";

import { MediaPurpose, MediaService, MediaState, type Media } from "@/gen/twitterlike/media/v1/media_pb";
import { errorMessage } from "@/lib/api/errors";
import {
  DEFAULT_MAX_BYTES,
  IMAGE_TYPES,
  MAX_BYTES,
  MAX_SECONDS,
  mediaKindOf,
  postToStorage,
  UploadRejectedError,
  type MediaKind,
} from "@/features/media/upload";

export const MAX_MB = DEFAULT_MAX_BYTES / 1024 / 1024;
export const UNSUPPORTED = "不支援這個檔案，請選擇 JPEG、PNG、WebP 或 GIF 圖片。";
export const TOO_LARGE = `檔案太大，請選擇 ${MAX_MB} MB 以內的圖片。`;
export const UNSUPPORTED_MEDIA = "不支援這個檔案，請選擇圖片（JPEG、PNG、WebP、GIF）或影片（MP4、MOV、WebM）。";

const mb = (kind: MediaKind) => MAX_BYTES[kind] / 1024 / 1024;
const label: Record<MediaKind, string> = { image: "圖片", video: "影片", gif: "GIF" };

/** 服務端轉檔中時，每隔多久再呼叫一次 CompleteUpload，以及最多等多久。 */
export const POLL_INTERVAL_MS = 1500;
export const POLL_TIMEOUT_MS = 12 * 60 * 1000;

export const PURPOSE: Record<MediaKind, MediaPurpose> = {
  image: MediaPurpose.TWEET_IMAGE,
  video: MediaPurpose.TWEET_VIDEO,
  gif: MediaPurpose.TWEET_GIF,
};

/** 上傳前在瀏覽器先檢查；檔案類型未知（部分瀏覽器）時交給服務端判斷。回傳錯誤訊息或 null。 */
export function checkImageFile(file: File): string | null {
  if (file.type && !IMAGE_TYPES.includes(file.type)) return UNSUPPORTED;
  if (file.size > DEFAULT_MAX_BYTES) return TOO_LARGE;
  return null;
}

/** 貼文媒體的檢查：回傳種類，或錯誤訊息。 */
export function checkTweetFile(file: File): { kind: MediaKind } | { error: string } {
  const kind = mediaKindOf(file);
  if (!kind) return { error: UNSUPPORTED_MEDIA };
  if (file.size > MAX_BYTES[kind]) return { error: tooLarge(kind) };
  return { kind };
}

function tooLarge(kind: MediaKind) {
  return `檔案太大，${label[kind]}請選擇 ${mb(kind)} MB 以內的檔案。`;
}

class ProcessingTimeoutError extends Error {}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/**
 * 上傳一個媒體：CreateUpload → 直傳物件儲存 → CompleteUpload。
 * 圖片在 CompleteUpload 內處理完成；影片與 GIF 在背景轉檔，持續呼叫 CompleteUpload 直到 READY（期間呼叫 onProcessing）。
 * 回傳處理完成的媒體；失敗時丟出錯誤，用 uploadErrorMessage 轉成訊息。
 */
export function useMediaUpload() {
  const createUpload = useMutation(MediaService.method.createUpload);
  const completeUpload = useMutation(MediaService.method.completeUpload);
  return async (file: File, purpose: MediaPurpose, opts: { onProcessing?: () => void } = {}): Promise<Media> => {
    const up = await createUpload.mutateAsync({ purpose });
    if (file.size > Number(up.maxSizeBytes)) throw new UploadRejectedError(413);
    await postToStorage(up, file);
    const deadline = Date.now() + POLL_TIMEOUT_MS;
    for (;;) {
      const { media } = await completeUpload.mutateAsync({ mediaId: up.mediaId });
      if (!media) throw new Error("CompleteUpload returned no media");
      if (media.state !== MediaState.PROCESSING) return media;
      opts.onProcessing?.();
      if (Date.now() > deadline) throw new ProcessingTimeoutError();
      await sleep(POLL_INTERVAL_MS);
    }
  };
}

/** 上傳一張圖片（頭像等）。 */
export const useImageUpload = useMediaUpload;

/** 把上傳錯誤轉成訊息；kind 是貼文媒體的種類（頭像等不給）。 */
export function uploadErrorMessage(err: unknown, kind?: MediaKind): string {
  if (err instanceof UploadRejectedError) {
    if (!kind) return err.status === 413 ? TOO_LARGE : `上傳失敗，請確認檔案在 ${MAX_MB} MB 以內後再試一次。`;
    return err.status === 413 ? tooLarge(kind) : `上傳失敗，請確認檔案在 ${mb(kind)} MB 以內後再試一次。`;
  }
  if (err instanceof ProcessingTimeoutError) return "處理時間過長，請稍後再試一次。";
  if (err instanceof TypeError) return "無法連線到上傳伺服器，請稍後再試。"; // fetch 網路錯誤
  const e = ConnectError.from(err);
  if (e.code === Code.InvalidArgument) {
    if (!kind || kind === "image") return kind ? UNSUPPORTED_MEDIA : UNSUPPORTED;
    // 影片與 GIF：訊息帶服務端的原因代碼
    const msg = e.rawMessage;
    if (msg.includes("TOO_LONG")) return `${label[kind]}太長，最長 ${MAX_SECONDS[kind]} 秒。`;
    if (msg.includes("TOO_LARGE")) return `${label[kind]}的檔案或解析度太大（最大 ${mb(kind)} MB、長邊 4096 像素）。`;
    if (msg.includes("PROCESSING_FAILED")) return `${label[kind]}處理失敗，請再試一次。`;
    return kind === "video" ? "無法處理這個影片，請選擇 MP4、MOV 或 WebM 影片。" : "無法處理這個 GIF 檔案。";
  }
  if (e.code === Code.FailedPrecondition) return "上傳逾時，請再試一次。";
  return errorMessage(e);
}
