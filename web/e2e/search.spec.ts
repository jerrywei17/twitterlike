import { expect, test } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

test("搜尋貼文與使用者；未登入也能搜尋", async ({ page, browser }, testInfo) => {
  const { handle } = await signUp(page, testInfo, "search");
  const kw = `kw${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`;
  const text = `今天學了 ${kw} 的程式語言`;
  await page.getByLabel("貼文內容").fill(text);
  await page.getByRole("button", { name: "發佈" }).click();
  await expect(visible(page.locator("article").filter({ hasText: text }))).toHaveCount(1);

  // 從導覽列進入：還沒輸入時顯示說明，搜尋框已取得焦點
  await visible(page.getByRole("link", { name: "搜尋" }))
    .first()
    .click();
  await expect(page).toHaveURL(/\/search$/);
  await expect(page.getByText("搜尋 twitterlike")).toBeVisible();
  const box = page.getByRole("searchbox", { name: "搜尋" });
  await expect(box).toBeFocused();

  // 多個關鍵字（含中文、大小寫不同）都要相符
  await box.fill(`${kw.toUpperCase()} 語言`);
  await box.press("Enter");
  await expect(page).toHaveURL(new RegExp(`/search\\?q=${kw.toUpperCase()}\\+`));
  await expect(visible(page.locator("article").filter({ hasText: text }))).toHaveCount(1);
  await expect(page.getByRole("link", { name: "貼文" })).toHaveAttribute("aria-current", "page");

  await box.fill(`${kw} 不存在的詞`);
  await box.press("Enter");
  await expect(page.getByText(`找不到「${kw} 不存在的詞」的相關貼文`)).toBeVisible();

  // 使用者分頁：以 @handle 搜尋，切換分頁時保留查詢
  await box.fill(`@${handle}`);
  await box.press("Enter");
  await page.getByRole("link", { name: "使用者" }).click();
  await expect(page).toHaveURL(/f=users/);
  await expect(box).toHaveValue(`@${handle}`);
  const row = visible(page.getByRole("link", { name: new RegExp(`@${handle}`) }));
  await expect(row).toBeVisible();
  await row.click();
  await expect(page).toHaveURL(new RegExp(`/${handle}$`));

  // 瀏覽紀錄：上一頁回到結果，搜尋框跟著網址
  await page.goBack();
  await expect(box).toHaveValue(`@${handle}`);

  // 未登入
  const guest = await (await browser.newContext()).newPage();
  await guest.goto(`/search?q=${kw}`);
  await expect(guest.locator("article").filter({ hasText: text })).toHaveCount(1);
  await guest.getByRole("link", { name: "使用者" }).click();
  await expect(guest.getByText(`找不到「${kw}」的相關使用者`)).toBeVisible();
  await guest.context().close();
});

test("#標籤：連到搜尋頁，只找完全相符的標籤", async ({ page }, testInfo) => {
  await signUp(page, testInfo, "tag");
  const tag = `標籤${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`;
  const longer = `今天也是 #${tag}more 的一天`;
  const exact = `分享 #${tag.toUpperCase()} 心得`;
  for (const text of [longer, exact]) {
    await page.getByLabel("貼文內容").fill(text);
    await page.getByRole("button", { name: "發佈" }).click();
    await expect(visible(page.locator("article").filter({ hasText: text }))).toHaveCount(1);
  }

  // 點貼文中的標籤：進入搜尋頁，不會打開貼文
  const card = visible(page.locator("article").filter({ hasText: exact }));
  await card.getByRole("link", { name: `#${tag.toUpperCase()}` }).click();
  await expect(page).toHaveURL(/\/search\?q=%23/);
  await expect(page.getByRole("searchbox", { name: "搜尋" })).toHaveValue(`#${tag.toUpperCase()}`);
  await expect(visible(page.locator("article").filter({ hasText: exact }))).toHaveCount(1);
  await expect(visible(page.locator("article").filter({ hasText: longer }))).toHaveCount(0);

  // 不分大小寫；不帶 # 時是一般文字搜尋，兩則都找得到
  const box = page.getByRole("searchbox", { name: "搜尋" });
  await box.fill(tag);
  await box.press("Enter");
  await expect(visible(page.locator("article"))).toHaveCount(2);
});
