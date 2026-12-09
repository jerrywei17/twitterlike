/** 物件儲存拒絕上傳（檔案太大、上傳位址過期等）。 */
export class UploadRejectedError extends Error {
  constructor(readonly status: number) {
    super(`upload rejected with status ${status}`);
    this.name = "UploadRejectedError";
  }
}

/** 與後端一致：媒體服務接受的格式與預設大小上限（實際上限以 CreateUpload 回傳的為準）。 */
export const IMAGE_TYPES = ["image/jpeg", "image/png", "image/webp", "image/gif"];
export const VIDEO_TYPES = ["video/mp4", "video/quicktime", "video/webm", "video/x-matroska"];
export const DEFAULT_MAX_BYTES = 5 * 1024 * 1024;

/** 貼文媒體的種類：GIF 檔案當成動畫上傳（服務端轉成循環播放的影片）。 */
export type MediaKind = "image" | "video" | "gif";

export const MAX_BYTES: Record<MediaKind, number> = { image: DEFAULT_MAX_BYTES, video: 100 * 1024 * 1024, gif: 15 * 1024 * 1024 };
/** 長度上限（秒），與後端一致。 */
export const MAX_SECONDS: Record<Exclude<MediaKind, "image">, number> = { video: 140, gif: 60 };

const VIDEO_EXT = /\.(mp4|m4v|mov|webm|mkv)$/i;
const IMAGE_EXT = /\.(jpe?g|png|webp)$/i;

/** 依 MIME 類型（部分瀏覽器沒有時改看副檔名）判斷貼文媒體的種類；不支援回傳 null。 */
export function mediaKindOf(file: { type: string; name: string }): MediaKind | null {
  const type = file.type.toLowerCase();
  if (type === "image/gif") return "gif";
  if (IMAGE_TYPES.includes(type)) return "image";
  if (VIDEO_TYPES.includes(type)) return "video";
  if (type) return null;
  if (/\.gif$/i.test(file.name)) return "gif";
  if (VIDEO_EXT.test(file.name)) return "video";
  if (IMAGE_EXT.test(file.name)) return "image";
  return null;
}

/**
 * 依 MediaService.CreateUpload 的結果，把檔案以 multipart POST 直傳物件儲存（不經過 Next.js 與 gateway）。
 * 表單欄位必須在檔案之前，檔案欄位名稱為 "file"。
 */
export async function postToStorage(
  upload: { uploadUrl: string; formFields: Record<string, string> },
  file: Blob,
  fetchFn: typeof fetch = fetch,
): Promise<void> {
  const form = new FormData();
  for (const [k, v] of Object.entries(upload.formFields)) form.append(k, v);
  form.append("file", file);
  const res = await fetchFn(upload.uploadUrl, { method: "POST", body: form });
  if (!res.ok) throw new UploadRejectedError(res.status);
}
