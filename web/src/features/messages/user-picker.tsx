"use client";

import { useQuery } from "@connectrpc/connect-query";
import { Check, X } from "lucide-react";
import { useEffect, useState } from "react";

import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/cn";
import { Avatar } from "@/components/ui/avatar";
import { Input } from "@/components/ui/input";

/**
 * 搜尋並選取多位使用者。exclude 中的使用者（自己、已在群組中的）不出現在結果；選滿 max 位後不能再選。
 * 能不能加入（對方是否接受你的訊息）由後端判斷，送出後錯誤會指出是哪一位。
 */
export function UserPicker({
  selected,
  onChange,
  exclude,
  max,
}: {
  selected: Profile[];
  onChange: (next: Profile[]) => void;
  exclude: bigint[];
  max: number;
}) {
  const [text, setText] = useState("");
  const [query, setQuery] = useState("");
  useEffect(() => {
    const t = setTimeout(() => setQuery(text.trim().replace(/^@/, "")), 250);
    return () => clearTimeout(t);
  }, [text]);
  const q = useQuery(UserService.method.searchUsers, { query, pageSize: 10, pageToken: "" }, { enabled: query !== "" });
  const excluded = new Set(exclude.map(String));
  const chosen = new Set(selected.map((p) => String(p.userId)));
  const results = (q.data?.profiles ?? []).filter((p) => !excluded.has(String(p.userId)));
  const full = selected.length >= max;

  const toggle = (p: Profile) => {
    if (chosen.has(String(p.userId))) onChange(selected.filter((x) => x.userId !== p.userId));
    else if (!full) onChange([...selected, p]);
  };

  return (
    <div className="flex flex-col gap-2">
      {selected.length > 0 && (
        <ul aria-label="已選取" className="flex flex-wrap gap-2">
          {selected.map((p) => (
            <li key={String(p.userId)}>
              <button
                type="button"
                onClick={() => toggle(p)}
                aria-label={`移除 ${p.displayName || p.handle}`}
                className="flex items-center gap-1 rounded-full border py-1 pr-2 pl-1 text-body-sm hover:bg-muted"
              >
                <Avatar src={p.avatarUrl} name={p.displayName || p.handle} size="sm" />
                {p.displayName || `@${p.handle}`}
                <X className="size-icon-sm" aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
      <Input type="search" aria-label="搜尋使用者" placeholder="搜尋名稱或 @帳號" value={text} onChange={(e) => setText(e.target.value)} />
      {full && <p className="text-body-sm text-muted-foreground">已達人數上限。</p>}
      {query !== "" &&
        (q.isPending ? (
          <p className="text-body-sm text-muted-foreground">搜尋中…</p>
        ) : q.isError ? (
          <p className="text-body-sm text-destructive">{errorMessage(q.error)}</p>
        ) : results.length === 0 ? (
          <p className="text-body-sm text-muted-foreground">找不到符合的使用者。</p>
        ) : (
          <ul aria-label="搜尋結果" className="flex flex-col">
            {results.map((p) => {
              const on = chosen.has(String(p.userId));
              return (
                <li key={String(p.userId)}>
                  <button
                    type="button"
                    aria-pressed={on}
                    disabled={!on && full}
                    onClick={() => toggle(p)}
                    className={cn("flex w-full items-center gap-3 rounded-md px-2 py-2 text-left hover:bg-muted disabled:opacity-50")}
                  >
                    <Avatar src={p.avatarUrl} name={p.displayName || p.handle} />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-body-strong">{p.displayName || p.handle}</span>
                      <span className="block truncate text-body-sm text-muted-foreground">@{p.handle}</span>
                    </span>
                    {on && <Check className="size-icon-md text-primary" aria-hidden />}
                  </button>
                </li>
              );
            })}
          </ul>
        ))}
    </div>
  );
}
