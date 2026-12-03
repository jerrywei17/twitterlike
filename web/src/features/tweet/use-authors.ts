"use client";

import { useQuery } from "@connectrpc/connect-query";

import { UserService, type Profile } from "@/gen/twitterlike/user/v1/user_pb";

/** 貼文作者：SSR 已帶的直接用，之後出現的新作者再批次查詢。 */
export function useAuthors(initial: Profile[], ids: bigint[]): Map<bigint, Profile> {
  const known = new Map(initial.map((p) => [p.userId, p]));
  const missing = [...new Set(ids.filter((id) => id !== 0n && !known.has(id)))].sort();
  const q = useQuery(UserService.method.batchGetProfiles, { userIds: missing }, { enabled: missing.length > 0 });
  for (const p of q.data?.profiles ?? []) known.set(p.userId, p);
  return known;
}
