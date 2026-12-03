import { create } from "@bufbuild/protobuf";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { MentionSchema } from "@/gen/twitterlike/tweet/v1/tweet_pb";
import { TweetText } from "@/features/tweet/tweet-text";

const mention = (start: number, end: number) => create(MentionSchema, { userId: 1n, start, end });
const render = (text: string, mentions = [] as ReturnType<typeof mention>[]) =>
  renderToStaticMarkup(<TweetText text={text} mentions={mentions} />);

describe("TweetText", () => {
  it("把 @提及 轉成個人頁連結", () => {
    const html = render("hi @bob!", [mention(3, 7)]);
    expect(html).toContain('href="/bob"');
    expect(html).toContain(">@bob</a>!");
  });

  it("位置以 code point 計算：前面有 emoji 時仍切在正確位置", () => {
    // 👋 是 1 個 code point、2 個 UTF-16 單位；以 UTF-16 切會變成 "@bo" 之類的錯誤
    const html = render("👋 @bob 你好", [mention(2, 6)]);
    expect(html).toContain(">@bob</a> 你好");
    expect(html).toContain("👋 ");
  });

  it("多個提及不論順序都正確，超出範圍或重疊的忽略", () => {
    const html = render("@a1 and @b2", [mention(8, 11), mention(0, 3), mention(1, 4), mention(9, 99)]);
    expect(html.match(/<a /g)).toHaveLength(2);
    expect(html).toContain('href="/a1"');
    expect(html).toContain('href="/b2"');
  });

  it("內文會被跳脫，不會插入 HTML", () => {
    expect(render("<img src=x onerror=alert(1)>")).not.toContain("<img");
  });
});
