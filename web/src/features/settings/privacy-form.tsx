"use client";

import { create } from "@bufbuild/protobuf";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useId, useState } from "react";

import { GetPrivacySettingsResponseSchema, GraphService } from "@/gen/twitterlike/graph/v1/graph_pb";
import { errorMessage } from "@/lib/api/errors";
import { FormError } from "@/components/ui/input";
import { useCurrentUser } from "@/features/session/current-user";
import { useSetMyProfile } from "@/features/settings/me-cache";

/** 隱私：保護貼文（私人帳號）。改變後直接更新自己的個人檔案快取（user 服務的副本約 1 秒後才更新）。 */
export function PrivacyForm({ disabled }: { disabled: boolean }) {
  const { profile } = useCurrentUser();
  const queryClient = useQueryClient();
  const setMyProfile = useSetMyProfile();
  const id = useId();
  const settings = useQuery(GraphService.method.getPrivacySettings, {});
  // 點擊時立刻反映（受控元件），結果以伺服器為準
  const [optimistic, setOptimistic] = useState<boolean | null>(null);
  const update = useMutation(GraphService.method.updatePrivacySettings, {
    onSuccess: (res) => {
      queryClient.setQueriesData(
        {
          predicate: (q) =>
            q.queryKey[0] === "connect-query" && (q.queryKey[1] as { methodName?: string })?.methodName === "GetPrivacySettings",
        },
        () => create(GetPrivacySettingsResponseSchema, { protected: res.protected }),
      );
      setMyProfile({ ...profile, protected: res.protected });
      setOptimistic(null);
    },
    onError: () => setOptimistic(null),
  });
  const checked = optimistic ?? !!settings.data?.protected;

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
            update.mutate({ protected: e.target.checked });
          }}
        />
        <label htmlFor={id} className="flex flex-col gap-1">
          <span className="text-body-strong">保護你的貼文</span>
          <span className="text-body-sm text-muted-foreground">
            開啟後，只有你核准的追蹤者看得到你的貼文、喜歡與追蹤清單，也不能轉推或引用你的貼文；既有的追蹤者不受影響。
            關閉時，所有尚未處理的追蹤請求會自動核准。
          </span>
        </label>
      </div>
      {settings.isError && <FormError>{errorMessage(settings.error)}</FormError>}
      {update.isError && <FormError>{errorMessage(update.error)}</FormError>}
      <Link href="/follow-requests" className="text-body text-link hover:underline">
        追蹤請求
      </Link>
    </div>
  );
}
