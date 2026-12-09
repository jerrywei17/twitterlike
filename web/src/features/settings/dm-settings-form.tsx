"use client";

import { create } from "@bufbuild/protobuf";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";

import { DirectMessageService, GetDirectMessageSettingsResponseSchema } from "@/gen/twitterlike/dm/v1/dm_pb";
import { errorMessage } from "@/lib/api/errors";
import { FormError } from "@/components/ui/input";

/** 私訊：是否接受訊息請求（沒有追蹤你、也沒聊過的人傳來的訊息）。 */
export function DirectMessageSettingsForm({ disabled }: { disabled: boolean }) {
  const queryClient = useQueryClient();
  const id = useId();
  const settings = useQuery(DirectMessageService.method.getDirectMessageSettings, {});
  // 點擊時立刻反映（受控元件），結果以伺服器為準
  const [optimistic, setOptimistic] = useState<boolean | null>(null);
  const update = useMutation(DirectMessageService.method.updateDirectMessageSettings, {
    onSuccess: (res) => {
      queryClient.setQueriesData(
        {
          predicate: (q) =>
            q.queryKey[0] === "connect-query" && (q.queryKey[1] as { methodName?: string })?.methodName === "GetDirectMessageSettings",
        },
        () => create(GetDirectMessageSettingsResponseSchema, { settings: res.settings }),
      );
      setOptimistic(null);
    },
    onError: () => setOptimistic(null),
  });
  const checked = optimistic ?? settings.data?.settings?.allowMessageRequests ?? true;

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-start gap-3">
        <input
          id={id}
          type="checkbox"
          className="mt-1 size-icon-sm accent-primary"
          checked={checked}
          disabled={disabled || settings.isPending || update.isPending}
          onChange={(e) => {
            setOptimistic(e.target.checked);
            update.mutate({ settings: { allowMessageRequests: e.target.checked } });
          }}
        />
        <label htmlFor={id} className="flex flex-col gap-1">
          <span className="text-body-strong">接受訊息請求</span>
          <span className="text-body-sm text-muted-foreground">
            開啟時，沒有追蹤你、也沒和你聊過的人可以傳訊息請求給你，接受後才會移到收件匣。
            關閉後只有你追蹤的人、和你聊過的人能傳訊息給你；已收到的請求不受影響。
          </span>
        </label>
      </div>
      {settings.isError && <FormError>{errorMessage(settings.error)}</FormError>}
      {update.isError && <FormError>{errorMessage(update.error)}</FormError>}
    </div>
  );
}
