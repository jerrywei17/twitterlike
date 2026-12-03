/** 物件儲存拒絕上傳（檔案太大、上傳位址過期等）。 */
export class UploadRejectedError extends Error {
  constructor(readonly status: number) {
    super(`upload rejected with status ${status}`);
    this.name = "UploadRejectedError";
  }
}

/** 與後端一致：媒體服務接受的格式與預設大小上限（實際上限以 CreateUpload 回傳的為準）。 */
export const IMAGE_TYPES = ["image/jpeg", "image/png", "image/webp", "image/gif"];
export const DEFAULT_MAX_BYTES = 5 * 1024 * 1024;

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
