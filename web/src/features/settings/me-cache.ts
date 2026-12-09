"use client";

import { create } from "@bufbuild/protobuf";
import { useQueryClient } from "@tanstack/react-query";

import { GetMeResponseSchema, type Profile } from "@/gen/twitterlike/user/v1/user_pb";

const PROFILE_METHODS = new Set(["GetProfileByHandle", "GetProfile", "BatchGetProfiles"]);

function methodName(key: readonly unknown[]): string | undefined {
  return key[0] === "connect-query" ? (key[1] as { methodName?: string } | undefined)?.methodName : undefined;
}

/** 個人檔案更新後：直接換掉 GetMe 的快取（導覽列等立即更新），其他個人檔案查詢重新取得。 */
export function useSetMyProfile() {
  const queryClient = useQueryClient();
  return (profile: Profile) => {
    queryClient.setQueriesData({ predicate: (q) => methodName(q.queryKey) === "GetMe" }, () => create(GetMeResponseSchema, { profile }));
    void queryClient.invalidateQueries({ predicate: (q) => PROFILE_METHODS.has(methodName(q.queryKey) ?? "") });
  };
}
