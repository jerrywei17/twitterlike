import { expect, test } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

// A 發文；B 在單則貼文頁加入書籤，從導覽列進書籤頁看到；A 的書籤頁是空的；B 在書籤頁移除後消失。
test("書籤", async ({ browser }, testInfo) => {
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "ba");
  await signUp(b, testInfo, "bb");
  const text = `收藏這則 ${Date.now()}`;
  await a.getByLabel("貼文內容").fill(text);
  await a.getByRole("button", { name: "發佈" }).click();
  const card = visible(a.locator("article").filter({ hasText: text }));
  await expect(card).toHaveCount(1);
  await card.getByText(text).click();
  await expect(a).toHaveURL(/\/status\/\d+$/);
  const statusUrl = a.url();

  // B 加入書籤：按鈕狀態在重新載入後仍保留
  await b.goto(statusUrl);
  const add = visible(b.getByRole("button", { name: "加入書籤" }));
  await expect(add).toHaveAttribute("aria-pressed", "false");
  await add.click();
  await expect(visible(b.getByRole("button", { name: "移除書籤" }))).toHaveAttribute("aria-pressed", "true");
  await b.reload();
  await expect(visible(b.getByRole("button", { name: "移除書籤" }))).toHaveAttribute("aria-pressed", "true");

  // 導覽列（窄螢幕：帳號選單）→ 書籤頁
  if (testInfo.project.name === "mobile") {
    await b.getByRole("button", { name: "帳號選單" }).click();
    await b.getByRole("menuitem", { name: "書籤" }).click();
  } else {
    await visible(b.getByRole("link", { name: "書籤" })).click();
  }
  await expect(b).toHaveURL(/\/bookmarks$/);
  const saved = visible(b.locator("article").filter({ hasText: text }));
  await expect(saved).toHaveCount(1);

  // 書籤只有自己看得到
  await a.goto("/bookmarks");
  await expect(visible(a.getByText("儲存貼文以便之後查看"))).toBeVisible();

  // 在書籤頁移除：重新取得後消失
  await saved.getByRole("button", { name: "移除書籤" }).click();
  await expect(saved).toHaveCount(0);
  await b.reload();
  await expect(visible(b.getByText("儲存貼文以便之後查看"))).toBeVisible();
});

test("未登入點書籤前往登入", async ({ browser }, testInfo) => {
  const a = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "bc");
  const text = `公開貼文 ${Date.now()}`;
  await a.getByLabel("貼文內容").fill(text);
  await a.getByRole("button", { name: "發佈" }).click();
  const card = visible(a.locator("article").filter({ hasText: text }));
  await card.getByText(text).click();
  await expect(a).toHaveURL(/\/status\/\d+$/);

  const anon = await (await browser.newContext()).newPage();
  await anon.goto(a.url());
  await visible(anon.getByRole("button", { name: "加入書籤" })).click();
  await expect(anon).toHaveURL(/\/login\?next=/);
});
