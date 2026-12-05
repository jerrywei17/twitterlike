"use client";

import { ImagePlus, LoaderCircle, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import type { MediaPurpose } from "@/gen/twitterlike/media/v1/media_pb";
import { MediaType, type MediaAttachment } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { IMAGE_TYPES, VIDEO_TYPES, type MediaKind } from "@/features/media/upload";
import { checkImageFile, checkTweetFile, PURPOSE, uploadErrorMessage, useMediaUpload } from "@/features/media/use-image-upload";

/** 與後端一致：每則貼文最多 4 張圖片，或 1 支影片、1 個 GIF（不能和圖片一起）；替代文字最多 1000 字。 */
export const MAX_ATTACHMENTS = 4;
export const MAX_ALT_TEXT = 1000;
export const SOLO_ONLY = "影片或 GIF 一則貼文只能附加一個，且不能和圖片一起。";

export type Attachment = {
  key: string;
  kind: MediaKind;
  /** 預覽：新選的檔案是本機 object URL；已在貼文上的媒體是它的網址。 */
  preview: string;
  /** 已在貼文上的影片與 GIF：以封面圖預覽。 */
  poster?: string;
  /** 上傳並處理完成後才有。 */
  mediaId?: bigint;
  /** 已上傳、服務端轉檔中（影片與 GIF）。 */
  processing?: boolean;
  alt: string;
  error?: string;
};

/** 附加媒體的名稱（標籤與提示用）。 */
export function attachmentName(a: Pick<Attachment, "kind">, i: number) {
  return a.kind === "video" ? "影片" : a.kind === "gif" ? "GIF" : `第 ${i + 1} 張圖片`;
}

/** 貼文上已有的媒體轉成附件（編輯貼文用）。 */
export function existingAttachments(media: MediaAttachment[]): Attachment[] {
  return media.map((m) => ({
    key: `media:${m.mediaId}`,
    kind: m.type === MediaType.VIDEO ? "video" : m.type === MediaType.GIF ? "gif" : "image",
    preview: m.url,
    poster: m.type === MediaType.IMAGE ? undefined : m.posterUrl || undefined,
    mediaId: m.mediaId,
    alt: m.altText,
  }));
}

export type AttachmentOptions = {
  /** 只接受圖片，並以這個用途上傳（私訊圖片）；未設定時是貼文媒體（圖片、影片、GIF）。 */
  imagePurpose?: MediaPurpose;
  /** 提示中的單位，例如「貼文」「訊息」。 */
  unit?: string;
};

/**
 * 發文框的附加媒體：選檔後立即上傳，全部完成（且沒有失敗的）才能發文。
 * @param initial 一開始就有的媒體（編輯貼文時是貼文目前的媒體）；新選的接在後面。
 */
export function useAttachments(initial: Attachment[] = [], { imagePurpose, unit = "貼文" }: AttachmentOptions = {}) {
  const upload = useMediaUpload();
  const [items, setItems] = useState<Attachment[]>(initial);
  const [notice, setNotice] = useState<string | null>(null);
  const urls = useRef(new Set<string>());

  // 卸載時釋放所有預覽
  useEffect(() => {
    const all = urls.current;
    return () => all.forEach((u) => URL.revokeObjectURL(u));
  }, []);

  const update = (key: string, patch: Partial<Attachment>) => setItems((xs) => xs.map((x) => (x.key === key ? { ...x, ...patch } : x)));

  const release = (a: Attachment) => {
    if (!urls.current.has(a.preview)) return; // 已在貼文上的媒體不是 object URL
    URL.revokeObjectURL(a.preview);
    urls.current.delete(a.preview);
  };

  const add = (files: File[]) => {
    setNotice(null);
    const checked: { file: File; kind: MediaKind }[] = [];
    for (const file of files) {
      if (imagePurpose !== undefined) {
        const error = checkImageFile(file);
        if (error) setNotice(error);
        else checked.push({ file, kind: "image" });
        continue;
      }
      const r = checkTweetFile(file);
      if ("error" in r) setNotice(r.error);
      else checked.push({ file, kind: r.kind });
    }
    if (checked.length === 0) return;
    // 影片與 GIF 只能單獨一個
    if (items.some((a) => a.kind !== "image") || (checked.some((c) => c.kind !== "image") && items.length + checked.length > 1)) {
      setNotice(SOLO_ONLY);
      return;
    }
    const room = MAX_ATTACHMENTS - items.length;
    if (checked.length > room) setNotice(`每則${unit}最多 ${MAX_ATTACHMENTS} 張圖片。`);
    const added: Attachment[] = [];
    for (const { file, kind } of checked.slice(0, Math.max(0, room))) {
      const preview = URL.createObjectURL(file);
      urls.current.add(preview);
      const a: Attachment = { key: preview, kind, preview, alt: "" };
      added.push(a);
      upload(file, imagePurpose ?? PURPOSE[kind], { onProcessing: () => update(a.key, { processing: true }) }).then(
        (m) => update(a.key, { mediaId: m.mediaId, processing: false }),
        (err) => update(a.key, { error: uploadErrorMessage(err, imagePurpose === undefined ? kind : undefined), processing: false }),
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
    imagesOnly: imagePurpose !== undefined,
    items,
    notice,
    add,
    remove,
    reset,
    setAlt: (key: string, alt: string) => update(key, { alt }),
    uploading: items.some((a) => !a.mediaId && !a.error),
    failed: items.some((a) => a.error),
    full: items.length >= MAX_ATTACHMENTS || items.some((a) => a.kind !== "image"),
  };
}

export type Attachments = ReturnType<typeof useAttachments>;

/** 加入圖片或影片的按鈕（含隱藏的檔案選擇器）；只接受圖片時只能選圖片。 */
export function AddImagesButton({ attachments, disabled }: { attachments: Attachments; disabled?: boolean }) {
  const inputRef = useRef<HTMLInputElement>(null);
  const what = attachments.imagesOnly ? "圖片" : "圖片或影片";
  return (
    <>
      <Button
        variant="ghost"
        size="icon"
        className="text-primary"
        aria-label={`加入${what}`}
        title={`加入${what}`}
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
        accept={(attachments.imagesOnly ? IMAGE_TYPES : [...IMAGE_TYPES, ...VIDEO_TYPES, ".mov", ".mkv"]).join(",")}
        aria-label={`選擇${what}`}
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

/** 已加入的媒體：預覽、上傳與轉檔狀態、移除、編輯替代文字。 */
export function AttachmentList({ attachments, disabled }: { attachments: Attachments; disabled?: boolean }) {
  const [editing, setEditing] = useState<Attachment | null>(null);
  const { items } = attachments;
  if (items.length === 0) return null;
  return (
    <>
      <ul className={cn("grid gap-2", items.length > 1 && "grid-cols-2")} aria-label="已加入的媒體">
        {items.map((a, i) => (
          <li key={a.key} className="relative overflow-hidden rounded-xl border bg-muted">
            <Preview
              attachment={a}
              label={a.alt || attachmentName(a, i)}
              className={cn("w-full object-cover", items.length > 1 ? "aspect-square" : "max-h-80", !a.mediaId && "opacity-60")}
            />
            {!a.mediaId && !a.error && (
              <span role="status" className="absolute inset-0 flex flex-col items-center justify-center gap-1">
                <LoaderCircle className="size-icon-lg animate-spin text-foreground" aria-hidden />
                {a.processing ? (
                  <span className="rounded-full bg-background/80 px-2 text-caption">{attachmentName(a, i)}處理中</span>
                ) : (
                  <span className="sr-only">{attachmentName(a, i)}上傳中</span>
                )}
              </span>
            )}
            {a.error && (
              <p role="alert" className="absolute inset-x-0 bottom-0 bg-destructive px-2 py-1 text-caption text-destructive-foreground">
                {a.error}
              </p>
            )}
            <button
              type="button"
              aria-label={`移除${attachmentName(a, i)}`}
              disabled={disabled}
              onClick={() => attachments.remove(a.key)}
              className="absolute top-1.5 right-1.5 flex size-8 items-center justify-center rounded-full bg-foreground/70 text-background hover:bg-foreground/85"
            >
              <X className="size-icon-sm" aria-hidden />
            </button>
            {a.mediaId && (
              <button
                type="button"
                aria-label={`編輯${attachmentName(a, i)}的替代文字`}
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
    <Dialog
      open
      title={`${attachment.kind === "image" ? "圖片" : attachmentName(attachment, 0)}說明（替代文字）`}
      onClose={onClose}
      className="w-[28rem]"
    >
      <Preview attachment={attachment} label="" className="max-h-48 w-full rounded-lg object-contain" />
      {/* 對話框位在發文框的 <form> 內，不能再用 <form>（巢狀表單會送出外層的發文） */}
      <div className="flex flex-col gap-3">
        <textarea
          aria-label="替代文字"
          value={alt}
          maxLength={MAX_ALT_TEXT}
          rows={3}
          autoFocus
          onChange={(e) => setAlt(e.target.value)}
          placeholder={`描述這${attachment.kind === "image" ? "張圖片" : attachment.kind === "video" ? "支影片" : "個 GIF"}，讓使用螢幕閱讀器的人也能理解。`}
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

/** 預覽（不經過 next/image）：已在貼文上的影片與 GIF 顯示封面；新選的影片顯示第一格（不播放），圖片與 GIF 直接顯示。 */
function Preview({ attachment: a, label, className }: { attachment: Attachment; label: string; className?: string }) {
  if (a.poster) {
    // eslint-disable-next-line @next/next/no-img-element
    return <img src={a.poster} alt={label} className={className} />;
  }
  if (a.kind === "video") {
    return <video src={a.preview} muted playsInline preload="metadata" aria-label={label || undefined} className={className} />;
  }
  // eslint-disable-next-line @next/next/no-img-element
  return <img src={a.preview} alt={label} className={className} />;
}
