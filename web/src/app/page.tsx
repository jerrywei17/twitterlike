import Link from "next/link";

import { Button } from "@/components/ui/button";

// 未登入的首頁（已登入時 proxy 會導向 /home）。
export default function LandingPage() {
  return (
    <main className="mx-auto flex min-h-dvh max-w-sm flex-col justify-center gap-6 px-6">
      <h1 className="text-display text-primary">twitterlike</h1>
      <p className="text-title">看看大家現在在聊什麼。</p>
      <div className="flex flex-col gap-3">
        <Link href="/signup">
          <Button size="lg" className="w-full">
            建立帳號
          </Button>
        </Link>
        <Link href="/login">
          <Button size="lg" variant="outline" className="w-full">
            登入
          </Button>
        </Link>
      </div>
    </main>
  );
}
