"use client";

import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useMutation } from "@connectrpc/connect-query";
import { useState } from "react";

import { TweetService, type Tweet } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { AddImagesButton, AttachmentList, existingAttachments, useAttachments } from "@/features/tweet/attachments";
import { markEdited } from "@/features/tweet/edited";
import { MAX_TWEET_LENGTH, tweetLength } from "@/features/tweet/format";

/** 作者現在是否還能編輯 t（時限與次數由後端的 editable_until 決定）。 */
export function canEdit(t: Tweet, now = Date.now()) {
  return !!t.editableUntil && now < timestampDate(t.editableUntil).getTime();
}

/**
 * 編輯貼文：文字與媒體。目前的媒體可以移除、修改說明（順序不變），新的媒體接在後面；有投票的貼文不能加入媒體。
 * 有媒體時可以清空文字。只改說明不算一次編輯。
 */
export function EditTweetDialog({ tweet, onClose }: { tweet: Tweet; onClose: () => void }) {
  const [text, setText] = useState(tweet.text);
  const [initial] = useState(() => existingAttachments(tweet.media));
  const attachments = useAttachments(initial);
  const edit = useMutation(TweetService.method.editTweet, {
    onSuccess: (res) => {
      if (res.tweet) markEdited(res.tweet);
      onClose();
    },
  });
  const len = tweetLength(text);
  const items = attachments.items;
  const mediaChanged =
    items.length !== tweet.media.length || items.some((a, i) => a.mediaId !== tweet.media[i]?.mediaId || a.alt !== tweet.media[i]?.altText);
  const empty = text.trim() === "" && items.length === 0;
  const invalid = len > MAX_TWEET_LENGTH || empty || (text === tweet.text && !mediaChanged) || attachments.uploading || attachments.failed;
  const left = 5 - tweet.editCount;

  return (
    <Dialog open title="編輯貼文" pending={edit.isPending} onClose={onClose}>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (invalid) return;
          edit.mutate({
            tweetId: tweet.id,
            text,
            media: mediaChanged ? { items: items.map((a) => ({ mediaId: a.mediaId!, altText: a.alt })) } : undefined,
          });
        }}
      >
        <textarea
          aria-label="編輯貼文內容"
          value={text}
          rows={4}
          autoFocus
          onChange={(e) => setText(e.target.value)}
          className="w-full resize-none rounded-md border border-input bg-background px-3 py-2 text-body focus-visible:border-ring focus-visible:outline-none"
        />
        <AttachmentList attachments={attachments} disabled={edit.isPending} />
        {attachments.notice && (
          <p role="alert" className="text-body-sm text-destructive">
            {attachments.notice}
          </p>
        )}
        {attachments.failed && (
          <p role="alert" className="text-body-sm text-destructive">
            有檔案上傳失敗，請移除後再試一次。
          </p>
        )}
        <div className="flex items-center justify-between gap-2 text-caption text-muted-foreground">
          {!tweet.poll && <AddImagesButton attachments={attachments} disabled={edit.isPending} />}
          <span className="flex-1">發文後 30 分鐘內可以編輯，還可以編輯 {left} 次。</span>
          <span className={cn("tabular-nums", len > MAX_TWEET_LENGTH && "text-destructive")}>{MAX_TWEET_LENGTH - len}</span>
        </div>
        {edit.isError && (
          <p role="alert" className="text-body-sm text-destructive">
            {errorMessage(edit.error)}
          </p>
        )}
        <div className="flex flex-col gap-2">
          <Button type="submit" size="lg" disabled={invalid || edit.isPending}>
            儲存
          </Button>
          <Button type="button" variant="outline" size="lg" onClick={onClose} disabled={edit.isPending}>
            取消
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
