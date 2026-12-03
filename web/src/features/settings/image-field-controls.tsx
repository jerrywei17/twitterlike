"use client";

import { useRef } from "react";

import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/input";
import { IMAGE_TYPES } from "@/features/media/upload";
import type { useProfileImage } from "@/features/settings/use-profile-image";

/** 頭像與封面共用的按鈕、說明、錯誤與狀態訊息，以及隱藏的檔案選擇。 */
export function ImageFieldControls({
  img,
  disabled,
  noun,
  hasImage,
  hint,
}: {
  img: ReturnType<typeof useProfileImage>;
  disabled: boolean;
  noun: string;
  hasImage: boolean;
  hint: string;
}) {
  const inputRef = useRef<HTMLInputElement>(null);
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" size="sm" disabled={disabled || img.busy} onClick={() => inputRef.current?.click()}>
          {img.busy && img.preview ? "上傳中…" : hasImage ? `更換${noun}` : `上傳${noun}`}
        </Button>
        {hasImage && (
          <Button variant="ghost" size="sm" disabled={disabled || img.busy} onClick={() => void img.clear()}>
            移除{noun}
          </Button>
        )}
      </div>
      <p className="text-caption text-muted-foreground">{hint}</p>
      <FormError>{img.error ?? undefined}</FormError>
      {img.status && !img.error && (
        <p role="status" className="text-body-sm text-muted-foreground">
          {img.status}
        </p>
      )}
      <input
        ref={inputRef}
        type="file"
        // 只列出支援的格式：iOS Safari 會把 HEIC 照片轉成 JPEG
        accept={IMAGE_TYPES.join(",")}
        aria-label={`選擇${noun}圖片`}
        className="hidden"
        onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = ""; // 讓同一個檔案可以再選一次
          if (file) void img.upload(file);
        }}
      />
    </div>
  );
}
