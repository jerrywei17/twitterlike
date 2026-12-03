import type { Locator, Page } from "@playwright/test";

import { expect, test } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

async function post(page: Page, text: string) {
  await page.getByLabel("貼文內容").fill(text);
  await page.getByRole("button", { name: "發佈" }).click();
  await expect(visible(page.locator("article").filter({ hasText: text }))).toHaveCount(1);
}

async function menu(card: Locator, item: string) {
  await card.getByRole("button", { name: "更多" }).click();
  await card.page().getByRole("menuitem", { name: item }).click();
}

// A 發兩則；在個人頁釘選較舊的一則 → 顯示在最上方且只出現一次；改釘另一則會取代；B 也看得到；取消釘選後回到時間順序。
test("釘選貼文", async ({ browser }, testInfo) => {
  const a = await (await browser.newContext()).newPage();
  const { handle } = await signUp(a, testInfo, "pa");
  const older = `較舊的 ${Date.now()}`;
  const newer = `較新的 ${Date.now()}`;
  await post(a, older);
  await post(a, newer);

  await a.goto(`/${handle}`);
  const articles = visible(a.locator("article"));
  await expect(articles.first()).toContainText(newer);
  await menu(visible(articles.filter({ hasText: older })), "釘選到個人檔案");

  await expect(articles.first()).toContainText("已釘選");
  await expect(articles.first()).toContainText(older);
  await expect(articles.filter({ hasText: older })).toHaveCount(1);
  await expect(articles.nth(1)).toContainText(newer);

  // 別人也看得到（個人頁 SSR 有短暫快取：重新載入直到出現）
  const b = await (await browser.newContext()).newPage();
  await signUp(b, testInfo, "pb");
  await expect(async () => {
    await b.goto(`/${handle}`);
    await expect(visible(b.locator("article")).first()).toContainText("已釘選", { timeout: 2_000 });
  }).toPass({ timeout: 20_000 });
  await expect(visible(b.locator("article")).first()).toContainText(older);
  // 別人的貼文選單沒有釘選
  await visible(b.locator("article")).first().getByRole("button", { name: "更多" }).click();
  await expect(b.getByRole("menuitem", { name: "釘選到個人檔案" })).toHaveCount(0);

  // 改釘較新的：取代
  await menu(visible(articles.filter({ hasText: newer })), "釘選到個人檔案");
  await expect(articles.first()).toContainText(newer);
  await expect(articles.filter({ hasText: "已釘選" })).toHaveCount(1);

  // 取消釘選
  await menu(articles.first(), "從個人檔案取消釘選");
  await expect(articles.filter({ hasText: "已釘選" })).toHaveCount(0);
  await expect(articles.first()).toContainText(newer);
  await expect(articles.nth(1)).toContainText(older);
});
