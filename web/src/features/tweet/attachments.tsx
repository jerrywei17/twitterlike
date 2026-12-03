"use client";

import { ImagePlus, LoaderCircle, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { MediaPurpose } from "@/gen/twitterlike/media/v1/media_pb";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { IMAGE_TYPES } from "@/features/media/upload";
import { checkImageFile, uploadErrorMessage, useImageUpload } from "@/features/media/use-image-upload";

/** 與後端一致：每則貼文最多 4 張圖片，替代文字最多 1000 字。 */
export const MAX_ATTACHMENTS = 4;
export const MAX_ALT_TEXT = 1000;

export type Attachment = {
  key: string;
  /** 本機預覽（object URL）。 */
  preview: string;
  /** 上傳並處理完成後才有。 */
  mediaId?: bigint;
  alt: string;
  error?: string;
};

/**
 * 發文框的附加圖片：選檔後立即上傳，全部完成（且沒有失敗的）才能發文。
 */
export function useAttachments() {
  const uploadImage = useImageUpload();
  const [items, setItems] = useState<Attachment[]>([]);
  const [notice, setNotice] = useState<string | null>(null);
  const urls = useRef(new Set<string>());

  // 卸載時釋放所有預覽
  useEffect(() => {
    const all = urls.current;
    return () => all.forEach((u) => URL.revokeObjectURL(u));
  }, []);

  const update = (key: string, patch: Partial<Attachment>) => setItems((xs) => xs.map((x) => (x.key === key ? { ...x, ...patch } : x)));

  const release = (a: Attachment) => {
    URL.revokeObjectURL(a.preview);
    urls.current.delete(a.preview);
  };

  const add = (files: File[]) => {
    setNotice(null);
    const room = MAX_ATTACHMENTS - items.length;
    if (files.length > room) setNotice(`每則貼文最多 ${MAX_ATTACHMENTS} 張圖片。`);
    const added: Attachment[] = [];
    for (const file of files.slice(0, Math.max(0, room))) {
      const invalid = checkImageFile(file);
      if (invalid) {
        setNotice(invalid);
        continue;
      }
      const preview = URL.createObjectURL(file);
      urls.current.add(preview);
      const a: Attachment = { key: preview, preview, alt: "" };
      added.push(a);
      uploadImage(file, MediaPurpose.TWEET_IMAGE).then(
        (m) => update(a.key, { mediaId: m.mediaId }),
        (err) => update(a.key, { error: uploadErrorMessage(err) }),
      );
    }
    setItems((xs) => [...xs, ...added]);
  };

  const remove = (key: string) =>
    setItems((xs) => {
      const a = xs.find((x) => x.key === key);
      if (a) release(a);
      return xs.filter((x) => x.key !== key);
    });

  const reset = () => {
    items.forEach(release);
    setItems([]);
    setNotice(null);
  };

  return {
    items,
    notice,
    add,
    remove,
    reset,
    setAlt: (key: string, alt: string) => update(key, { alt }),
    uploading: items.some((a) => !a.mediaId && !a.error),
    failed: items.some((a) => a.error),
    full: items.length >= MAX_ATTACHMENTS,
  };
}

export type Attachments = ReturnType<typeof useAttachments>;

/** 加入圖片的按鈕（含隱藏的檔案選擇器）。 */
export function AddImagesButton({ attachments, disabled }: { attachments: Attachments; disabled?: boolean }) {
  const inputRef = useRef<HTMLInputElement>(null);
  return (
    <>
      <Button
        variant="ghost"
        size="icon"
        className="text-primary"
        aria-label="加入圖片"
        title="加入圖片"
        disabled={disabled || attachments.full}
        onClick={() => inputRef.current?.click()}
      >
        <ImagePlus className="size-icon-md" aria-hidden />
      </Button>
      <input
        ref={inputRef}
        type="file"
        multiple
        // 只列出支援的格式：iOS Safari 會把 HEIC 照片轉成 JPEG
        accept={IMAGE_TYPES.join(",")}
        aria-label="選擇圖片"
        className="hidden"
        onChange={(e) => {
          const files = [...(e.target.files ?? [])];
          e.target.value = ""; // 讓同一個檔案可以再選一次
          if (files.length) attachments.add(files);
        }}
      />
    </>
  );
}

/** 已加入的圖片：預覽、上傳狀態、移除、編輯替代文字。 */
export function AttachmentList({ attachments, disabled }: { attachments: Attachments; disabled?: boolean }) {
  const [editing, setEditing] = useState<Attachment | null>(null);
  const { items } = attachments;
  if (items.length === 0) return null;
  return (
    <>
      <ul className={cn("grid gap-2", items.length > 1 && "grid-cols-2")} aria-label="已加入的圖片">
        {items.map((a, i) => (
          <li key={a.key} className="relative overflow-hidden rounded-xl border bg-muted">
            {/* 本機預覽（blob: URL），不經過 next/image */}
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img
              src={a.preview}
              alt={a.alt || `第 ${i + 1} 張圖片`}
              className={cn("w-full object-cover", items.length > 1 ? "aspect-square" : "max-h-80", !a.mediaId && "opacity-60")}
            />
            {!a.mediaId && !a.error && (
              <span role="status" className="absolute inset-0 flex items-center justify-center">
                <LoaderCircle className="size-icon-lg animate-spin text-foreground" aria-hidden />
                <span className="sr-only">第 {i + 1} 張圖片上傳中</span>
              </span>
            )}
            {a.error && (
              <p role="alert" className="absolute inset-x-0 bottom-0 bg-destructive px-2 py-1 text-caption text-destructive-foreground">
                {a.error}
              </p>
            )}
            <button
              type="button"
              aria-label={`移除第 ${i + 1} 張圖片`}
              disabled={disabled}
              onClick={() => attachments.remove(a.key)}
              className="absolute top-1.5 right-1.5 flex size-8 items-center justify-center rounded-full bg-foreground/70 text-background hover:bg-foreground/85"
            >
              <X className="size-icon-sm" aria-hidden />
            </button>
            {a.mediaId && (
              <button
                type="button"
                aria-label={`編輯第 ${i + 1} 張圖片的替代文字`}
                disabled={disabled}
                onClick={() => setEditing(a)}
                className="absolute bottom-1.5 left-1.5 rounded-full bg-foreground/70 px-2.5 py-1 text-caption font-bold text-background hover:bg-foreground/85"
              >
                {a.alt ? "已加入說明" : "+ 說明"}
              </button>
            )}
          </li>
        ))}
      </ul>
      {editing && (
        <AltTextDialog
          key={editing.key}
          attachment={editing}
          onSave={(alt) => {
            attachments.setAlt(editing.key, alt);
            setEditing(null);
          }}
          onClose={() => setEditing(null)}
        />
      )}
    </>
  );
}

function AltTextDialog({ attachment, onSave, onClose }: { attachment: Attachment; onSave: (alt: string) => void; onClose: () => void }) {
  const [alt, setAlt] = useState(attachment.alt);
  return (
    <Dialog open title="圖片說明（替代文字）" onClose={onClose} className="w-[28rem]">
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src={attachment.preview} alt="" className="max-h-48 w-full rounded-lg object-contain" />
      {/* 對話框位在發文框的 <form> 內，不能再用 <form>（巢狀表單會送出外層的發文） */}
      <div className="flex flex-col gap-3">
        <textarea
          aria-label="替代文字"
          value={alt}
          maxLength={MAX_ALT_TEXT}
          rows={3}
          autoFocus
          onChange={(e) => setAlt(e.target.value)}
          placeholder="描述這張圖片，讓使用螢幕閱讀器的人也能理解。"
          className="w-full resize-none rounded-lg border bg-transparent p-2 text-body focus-visible:outline-2 focus-visible:outline-ring"
        />
        <p className="text-caption text-muted-foreground">
          {alt.length} / {MAX_ALT_TEXT}
        </p>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" size="sm" onClick={onClose}>
            取消
          </Button>
          <Button size="sm" onClick={() => onSave(alt.trim())}>
            儲存
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
