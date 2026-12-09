"use client";

import { ChartBar, Plus, X } from "lucide-react";
import { useId } from "react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

// 與後端一致
export const MAX_POLL_OPTIONS = 4;
export const MAX_POLL_OPTION_LENGTH = 25;
export const POLL_DURATIONS = [
  { minutes: 5, label: "5 分鐘" },
  { minutes: 60, label: "1 小時" },
  { minutes: 24 * 60, label: "1 天" },
  { minutes: 3 * 24 * 60, label: "3 天" },
  { minutes: 7 * 24 * 60, label: "7 天" },
];

export type PollDraft = { options: string[]; durationMinutes: number };

export const emptyPoll = (): PollDraft => ({ options: ["", ""], durationMinutes: 24 * 60 });

/** 所有選項都有內容（去掉空白後 1–25 字）。 */
export function pollReady(p: PollDraft) {
  return p.options.every((o) => o.trim() !== "" && [...o.trim()].length <= MAX_POLL_OPTION_LENGTH);
}

/** 發文框的「加入投票」按鈕。 */
export function AddPollButton({ onClick, disabled }: { onClick: () => void; disabled?: boolean }) {
  return (
    <Button
      variant="ghost"
      size="icon"
      className="text-primary"
      aria-label="加入投票"
      title="加入投票"
      disabled={disabled}
      onClick={onClick}
    >
      <ChartBar className="size-icon-md" aria-hidden />
    </Button>
  );
}

/** 投票的選項與期間。 */
export function PollEditor({
  poll,
  onChange,
  onRemove,
  disabled,
}: {
  poll: PollDraft;
  onChange: (p: PollDraft) => void;
  onRemove: () => void;
  disabled?: boolean;
}) {
  const durationId = useId();
  const setOption = (i: number, v: string) =>
    onChange({ ...poll, options: poll.options.map((o, j) => (j === i ? v.replace(/[\r\n]+/g, " ") : o)) });
  return (
    <fieldset className="flex flex-col gap-2 rounded-lg border p-3" aria-label="投票" disabled={disabled}>
      {poll.options.map((o, i) => (
        <div key={i} className="flex items-center gap-2">
          <Input
            value={o}
            onChange={(e) => setOption(i, e.target.value)}
            maxLength={MAX_POLL_OPTION_LENGTH}
            placeholder={`選項 ${i + 1}${i >= 2 ? "（選填）" : ""}`}
            aria-label={`選項 ${i + 1}`}
          />
          {i >= 2 && (
            <Button
              variant="ghost"
              size="icon"
              aria-label={`移除選項 ${i + 1}`}
              onClick={() => onChange({ ...poll, options: poll.options.filter((_, j) => j !== i) })}
            >
              <X className="size-icon-sm" aria-hidden />
            </Button>
          )}
        </div>
      ))}
      <div className="flex flex-wrap items-center justify-between gap-2">
        {poll.options.length < MAX_POLL_OPTIONS ? (
          <Button variant="ghost" size="sm" className="text-primary" onClick={() => onChange({ ...poll, options: [...poll.options, ""] })}>
            <Plus className="size-icon-sm" aria-hidden />
            新增選項
          </Button>
        ) : (
          <span />
        )}
        <label htmlFor={durationId} className="flex items-center gap-2 text-body-sm text-muted-foreground">
          投票期間
          <select
            id={durationId}
            value={poll.durationMinutes}
            onChange={(e) => onChange({ ...poll, durationMinutes: Number(e.target.value) })}
            className="rounded-md border border-input bg-background px-2 py-1 text-body-sm text-foreground"
          >
            {POLL_DURATIONS.map((d) => (
              <option key={d.minutes} value={d.minutes}>
                {d.label}
              </option>
            ))}
          </select>
        </label>
      </div>
      <Button variant="ghost" size="sm" className="self-start text-destructive" onClick={onRemove}>
        移除投票
      </Button>
    </fieldset>
  );
}
