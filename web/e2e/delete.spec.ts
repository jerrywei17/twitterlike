import { expect, test } from "@playwright/test";

import { signUp } from "./helpers";

test("刪除自己的貼文", async ({ page }, testInfo) => {
  const { handle } = await signUp(page, testInfo, "del");
  const text = `要刪除的貼文 ${Date.now()}`;
  await page.getByLabel("貼文內容").fill(text);
  await page.getByRole("button", { name: "發佈" }).click();
  // 前一個頁面會被保留在背景（隱藏），只看畫面上可見的
  const card = page.locator("article").filter({ hasText: text, visible: true });
  await expect(card).toBeVisible();

  // 進單則貼文頁取得網址，再回首頁刪除
  await card.getByText(text).click();
  await expect(page).toHaveURL(/\/status\/\d+$/);
  const statusPath = new URL(page.url()).pathname;
  await page.goBack();

  // 取消不會刪除
  await card.getByRole("button", { name: "更多" }).click();
  await page.getByRole("menuitem", { name: "刪除" }).click();
  await expect(page.getByRole("dialog", { name: "要刪除貼文嗎？" })).toBeVisible();
  await page.getByRole("button", { name: "取消" }).click();
  await expect(page.getByRole("dialog")).toBeHidden();
  await expect(card).toBeVisible();

  await card.getByRole("button", { name: "更多" }).click();
  await page.getByRole("menuitem", { name: "刪除" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "刪除" }).click();
  await expect(card).toBeHidden();

  // 後端已刪除：重新整理、個人頁都看不到；單則貼文頁顯示不存在（SSR 快取最多數秒）
  await page.reload();
  await expect(page.getByLabel("貼文內容")).toBeVisible();
  await expect(card).toBeHidden();
  await expect
    .poll(
      async () => {
        await page.goto(`/${handle}`);
        return page
          .getByText("還沒有貼文。")
          .filter({ visible: true })
          .waitFor({ timeout: 3_000 })
          .then(
            () => true,
            () => false,
          );
      },
      { timeout: 20_000 },
    )
    .toBe(true);
  await expect
    .poll(
      async () => {
        await page.goto(statusPath);
        return page
          .getByText("這則貼文不存在")
          .filter({ visible: true })
          .waitFor({ timeout: 3_000 })
          .then(
            () => true,
            () => false,
          );
      },
      { timeout: 20_000 },
    )
    .toBe(true);
});
