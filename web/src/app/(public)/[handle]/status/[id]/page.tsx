import type { Metadata } from "next";
import { notFound, redirect } from "next/navigation";
import { Suspense } from "react";

import { getStatusPage } from "@/features/status/data";
import { ProtectedStatus } from "@/features/status/protected-status";
import { StatusView } from "@/features/status/status-view";
import { AppShell } from "@/features/shell/app-shell";
import { TweetSkeleton } from "@/features/tweet/tweet-card";
import { tweetHref } from "@/features/tweet/format";

type Params = PageProps<"/[handle]/status/[id]">["params"];

const EXCERPT_LENGTH = 50;

export async function generateMetadata({ params }: PageProps<"/[handle]/status/[id]">): Promise<Metadata> {
  const data = await getStatusPage((await params).id);
  if (data?.kind === "protected") return { title: "受保護的貼文", robots: { index: false } };
  if (data?.kind !== "tweet") return { title: "找不到這則貼文" };
  const author = data.authors.find((p) => p.userId === data.tweet.authorId);
  const name = author ? author.displayName || author.handle : "";
  const { text, media } = data.tweet;
  const body = text || (media.length > 0 ? `${media.length} 張圖片` : "");
  const cps = Array.from(body);
  const excerpt = cps.length > EXCERPT_LENGTH ? cps.slice(0, EXCERPT_LENGTH).join("") + "…" : body;
  const title = `${name}：「${excerpt}」`;
  // 分享預覽：有圖片時用貼文的圖片，否則用作者頭像
  const images =
    media.length > 0
      ? media.map((m) => ({ url: m.url, width: m.width, height: m.height, alt: m.altText }))
      : author?.avatarUrl
        ? [author.avatarUrl]
        : undefined;
  return {
    title,
    description: body,
    openGraph: { title, description: body, type: "article", images },
    twitter: { card: media.length > 0 ? "summary_large_image" : "summary" },
  };
}

export default function StatusPage({ params }: PageProps<"/[handle]/status/[id]">) {
  return (
    <AppShell title="貼文">
      <Suspense fallback={<TweetSkeleton />}>
        <Status params={params} />
      </Suspense>
    </AppShell>
  );
}

async function Status({ params }: { params: Params }) {
  const { handle, id } = await params;
  const data = await getStatusPage(id);
  if (!data) notFound();
  if (data.kind === "protected") return <ProtectedStatus id={data.id} />;
  // 轉推本身沒有內容：導向原文（作者 handle 不符時下一次請求會再導正）。
  if (data.kind === "retweet") redirect(tweetHref(handle, data.tweet.retweetOfTweetId));
  // 網址中的 handle 以作者目前的 handle 為準（打錯或對方改過 handle）。
  const author = data.authors.find((p) => p.userId === data.tweet.authorId);
  if (!author) notFound();
  if (author.handle !== handle) redirect(tweetHref(author.handle, data.tweet.id));
  return <StatusView initial={data} />;
}
