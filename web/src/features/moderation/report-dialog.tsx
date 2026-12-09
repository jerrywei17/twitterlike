"use client";

import { useMutation } from "@connectrpc/connect-query";
import { useId, useState } from "react";

import { ModerationService, ReportReason } from "@/gen/twitterlike/moderation/v1/moderation_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Label } from "@/components/ui/input";
import { MAX_REPORT_COMMENT, REPORT_REASONS } from "@/features/moderation/reasons";

export type ReportTarget =
  | { kind: "tweet"; tweetId: bigint }
  | { kind: "user"; userId: bigint; handle: string }
  /** 一對一（peerUserId 是傳送者）或群組（groupId）中別人傳的訊息。 */
  | { kind: "message"; peerUserId?: bigint; groupId?: bigint; messageId: bigint };

const NOUN = { tweet: "則貼文", user: "個帳號", message: "則訊息" } as const;

/** 檢舉貼文、帳號或收到的私訊：選擇原因、填寫補充說明（選填）。送出後顯示確認訊息。 */
export function ReportDialog({ target, onClose }: { target: ReportTarget; onClose: () => void }) {
  const [reason, setReason] = useState<ReportReason>(ReportReason.UNSPECIFIED);
  const [comment, setComment] = useState("");
  const commentId = useId();
  const reportTweet = useMutation(ModerationService.method.reportTweet);
  const reportUser = useMutation(ModerationService.method.reportUser);
  const reportMessage = useMutation(ModerationService.method.reportDirectMessage);
  const m = target.kind === "tweet" ? reportTweet : target.kind === "user" ? reportUser : reportMessage;
  const len = [...comment.trim()].length;
  const valid = reason !== ReportReason.UNSPECIFIED && len <= MAX_REPORT_COMMENT;
  const title = target.kind === "tweet" ? "檢舉貼文" : target.kind === "user" ? `檢舉 @${target.handle}` : "檢舉訊息";

  if (m.isSuccess) {
    return (
      <Dialog open title="已收到你的檢舉" onClose={onClose}>
        <p className="text-body">
          我們會盡快審查。感謝你協助維護社群。
          {target.kind === "message" &&
            (target.groupId
              ? " 審查人員只會看到你檢舉的這則訊息。如果不想再看到對方的訊息，可以封鎖對方或退出群組。"
              : " 審查人員只會看到你檢舉的這則訊息。如果不想再收到對方的訊息，可以封鎖對方。")}
        </p>
        <Button size="lg" onClick={onClose}>
          關閉
        </Button>
      </Dialog>
    );
  }

  return (
    <Dialog open title={title} pending={m.isPending} onClose={onClose}>
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (!valid) return;
          if (target.kind === "tweet") reportTweet.mutate({ tweetId: target.tweetId, reason, comment });
          else if (target.kind === "user") reportUser.mutate({ userId: target.userId, reason, comment });
          else
            reportMessage.mutate({
              peerUserId: target.peerUserId,
              groupId: target.groupId,
              messageId: target.messageId,
              reason,
              comment,
            });
        }}
      >
        <fieldset className="flex flex-col gap-1" aria-label="檢舉原因">
          <legend className="mb-2 text-body-strong">這{NOUN[target.kind]}有什麼問題？</legend>
          {REPORT_REASONS.map((r) => (
            <label key={r.value} className="flex items-start gap-3 rounded-md px-2 py-2 hover:bg-muted">
              <input
                type="radio"
                name="reason"
                value={r.value}
                checked={reason === r.value}
                onChange={() => setReason(r.value)}
                className="mt-1 size-4"
              />
              <span>
                <span className="block text-body">{r.label}</span>
                <span className="block text-body-sm text-muted-foreground">{r.description}</span>
              </span>
            </label>
          ))}
        </fieldset>
        <div className="flex flex-col gap-1.5">
          <div className="flex justify-between">
            <Label htmlFor={commentId}>補充說明（選填）</Label>
            <span className={cn("text-caption tabular-nums", len > MAX_REPORT_COMMENT ? "text-destructive" : "text-muted-foreground")}>
              {len}/{MAX_REPORT_COMMENT}
            </span>
          </div>
          <textarea
            id={commentId}
            value={comment}
            rows={3}
            onChange={(e) => setComment(e.target.value)}
            className="w-full resize-none rounded-md border border-input bg-background px-3 py-2 text-body focus-visible:border-ring focus-visible:outline-none"
          />
        </div>
        {m.isError && (
          <p role="alert" className="text-body-sm text-destructive">
            {errorMessage(m.error)}
          </p>
        )}
        <div className="flex flex-col gap-2">
          <Button type="submit" size="lg" disabled={!valid || m.isPending}>
            送出檢舉
          </Button>
          <Button variant="outline" size="lg" onClick={onClose} disabled={m.isPending}>
            取消
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
