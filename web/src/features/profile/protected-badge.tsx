import { Lock } from "lucide-react";

import { cn } from "@/lib/cn";

/** 受保護的帳號（私人帳號）：名稱旁的鎖頭。 */
export function ProtectedBadge({ profile, className }: { profile: { protected: boolean }; className?: string }) {
  if (!profile.protected) return null;
  return <Lock role="img" aria-label="受保護的帳號" className={cn("size-icon-sm shrink-0 self-center", className)} />;
}
