"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useInfiniteQuery, useQuery } from "@connectrpc/connect-query";
import Link from "next/link";
import { Search } from "lucide-react";
import { useRouter, useSearchParams } from "next/navigation";
import { useMemo } from "react";

import { TweetService } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { errorMessage } from "@/lib/api/errors";
import { LinkTabs } from "@/components/tabs";
import { LoadMore } from "@/components/load-more";
import { UserRow } from "@/features/profile/user-row";
import { MAX_QUERY, parseTab, searchHref, type SearchTab } from "@/features/search/href";
import { TweetCard, TweetSkeleton } from "@/features/tweet/tweet-card";
import { useAuthors } from "@/features/tweet/use-authors";
import { useOptionalCurrentUser } from "@/features/session/current-user";
import { SuggestedUsers } from "@/features/suggestions/suggested-users";

function useSearchState() {
  const params = useSearchParams();
  return { q: (params.get("q") ?? "").trim(), tab: parseTab(params.get("f")) };
}

/** 頁首的搜尋框：送出後換到新查詢的網址（保留目前的分頁）。 */
export function SearchBox() {
  const router = useRouter();
  const { q, tab } = useSearchState();
  return (
    <form
      role="search"
      // key：從別處（例如瀏覽紀錄）換了查詢時，輸入框跟著重設
      key={q}
      onSubmit={(e) => {
        e.preventDefault();
        const next = String(new FormData(e.currentTarget).get("q") ?? "").trim();
        if (next) router.push(searchHref(next, tab));
      }}
      className="relative"
    >
      <Search className="pointer-events-none absolute top-1/2 left-4 size-icon-sm -translate-y-1/2 text-muted-foreground" aria-hidden />
      <input
        type="search"
        name="q"
        aria-label="搜尋"
        placeholder="搜尋貼文或使用者"
        defaultValue={q}
        maxLength={MAX_QUERY}
        autoFocus={!q}
        enterKeyHint="search"
        className="h-10 w-full rounded-full border border-input bg-muted pr-4 pl-11 text-body placeholder:text-muted-foreground focus-visible:border-ring focus-visible:bg-background focus-visible:outline-none"
      />
    </form>
  );
}

const tabs: { key: SearchTab; label: string }[] = [
  { key: "tweets", label: "貼文" },
  { key: "users", label: "使用者" },
];

/** 搜尋結果：上方切換貼文／使用者。 */
export function SearchResults() {
  const { q, tab } = useSearchState();
  if (!q)
    return (
      <>
        <Hint title="搜尋 twitterlike" body="輸入關鍵字搜尋貼文、以 #標籤 找同主題的貼文，或以名稱、@帳號搜尋使用者。" />
        <TrendingHashtags />
        <SearchSuggestions />
      </>
    );
  return (
    <>
      <LinkTabs label="搜尋結果" current={tab} tabs={tabs.map((t) => ({ ...t, href: searchHref(q, t.key) }))} />
      {tab === "users" ? <UserResults key={q} q={q} /> : <TweetResults key={q} q={q} />}
    </>
  );
}

const num = new Intl.NumberFormat("zh-Hant");

/** 已登入時的推薦追蹤（窄螢幕主要的入口；寬螢幕的右側欄已有）。 */
function SearchSuggestions() {
  const viewer = useOptionalCurrentUser();
  if (!viewer) return null;
  return <SuggestedUsers limit={3} moreHref="/connect" hideWhenEmpty className="border-t lg:hidden" />;
}

/** 最近 24 小時的熱門標籤；沒有任何標籤時不顯示。 */
function TrendingHashtags() {
  const r = useQuery(TweetService.method.listTrendingHashtags, { limit: 10 });
  const items = r.data?.hashtags ?? [];
  if (r.isPending) return <TweetSkeleton />;
  if (items.length === 0) return null;
  return (
    <section aria-labelledby="trending-title" className="border-t">
      <h2 id="trending-title" className="px-4 pt-4 pb-2 text-title">
        熱門標籤
      </h2>
      <ol>
        {items.map((h, i) => (
          <li key={h.tag}>
            <Link href={searchHref(`#${h.tag}`)} className="block px-4 py-3 hover:bg-muted">
              <span className="text-caption text-muted-foreground">{i + 1} · 過去 24 小時</span>
              <span className="block text-body-strong break-words">#{h.tag}</span>
              <span className="text-caption text-muted-foreground">
                {num.format(h.tweetCount)} 則貼文 · {num.format(h.userCount)} 人使用
              </span>
            </Link>
          </li>
        ))}
      </ol>
    </section>
  );
}

function TweetResults({ q }: { q: string }) {
  const r = useInfiniteQuery(
    TweetService.method.searchTweets,
    { query: q, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  const list = useMemo(() => r.data?.pages.flatMap((p) => p.tweets) ?? [], [r.data]);
  const authors = useAuthors(
    [],
    list.map((t) => t.authorId),
  );

  if (r.isPending) return <TweetSkeleton />;
  if (r.isError) return <ErrorText err={r.error} />;
  if (list.length === 0 && !r.hasNextPage) return <Hint title={`找不到「${q}」的相關貼文`} body="試試其他關鍵字，或減少關鍵字的數量。" />;
  return (
    <div>
      {list.map((t) => {
        const author = authors.get(t.authorId);
        return author ? <TweetCard key={String(t.id)} tweet={t} author={author} /> : <TweetSkeleton key={String(t.id)} />;
      })}
      {r.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void r.fetchNextPage()} disabled={!r.hasNextPage || r.isFetchingNextPage} />
    </div>
  );
}

function UserResults({ q }: { q: string }) {
  const r = useInfiniteQuery(
    UserService.method.searchUsers,
    { query: q, pageSize: 20, pageToken: "" },
    { pageParamKey: "pageToken", getNextPageParam: (last) => last.nextPageToken || undefined },
  );
  if (r.isPending) return <TweetSkeleton />;
  if (r.isError) return <ErrorText err={r.error} />;
  const list = r.data.pages.flatMap((p) => p.profiles);
  if (list.length === 0) return <Hint title={`找不到「${q}」的相關使用者`} body="試試名稱的一部分，或對方的 @帳號。" />;
  return (
    <div>
      {list.map((p) => (
        <UserRow key={String(p.userId)} profile={p} />
      ))}
      {r.isFetchingNextPage && <TweetSkeleton />}
      <LoadMore onVisible={() => void r.fetchNextPage()} disabled={!r.hasNextPage || r.isFetchingNextPage} />
    </div>
  );
}

function ErrorText({ err }: { err: unknown }) {
  const message =
    ConnectError.from(err).code === Code.InvalidArgument ? "無法搜尋這個關鍵字：最多 100 個字元、10 個關鍵字。" : errorMessage(err);
  return (
    <p role="alert" className="p-8 text-center text-body text-muted-foreground">
      {message}
    </p>
  );
}

function Hint({ title, body }: { title: string; body: string }) {
  return (
    <div className="p-8 text-center">
      <p className="text-title break-words">{title}</p>
      <p className="mt-2 text-body text-muted-foreground">{body}</p>
    </div>
  );
}
