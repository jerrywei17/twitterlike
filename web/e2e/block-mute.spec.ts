import { expect, test, type Page } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

/** 首頁出現（或不出現）某則貼文：fan-out 是非同步的，重新整理直到符合。 */
async function expectInHome(page: Page, text: string, present: boolean) {
  await expect(async () => {
    await page.goto("/home");
    const card = visible(page.locator("article").filter({ hasText: text }));
    if (present) await expect(card).toHaveCount(1, { timeout: 1_500 });
    else {
      await expect(visible(page.locator("article")).first()).toBeVisible({ timeout: 1_500 }); // 首頁已載入（至少有自己的貼文）
      await expect(card).toHaveCount(0);
    }
  }).toPass({ timeout: 20_000 });
}

// A 發文；B 追蹤 A。B 靜音 A（首頁看不到）→ 解除；B 封鎖 A（雙方互相取消追蹤、看不到對方）→ 在設定解除。
test("靜音與封鎖", async ({ browser }, testInfo) => {
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "ma");
  const userB = await signUp(b, testInfo, "mb");
  const textA = `A 的貼文 ${Date.now()}`;
  await a.getByLabel("貼文內容").fill(textA);
  await a.getByRole("button", { name: "發佈" }).click();
  await expect(visible(a.locator("article").filter({ hasText: textA }))).toHaveCount(1);
  // B 也發一則，讓 B 的首頁不是空的
  await b.getByLabel("貼文內容").fill(`B 的貼文 ${Date.now()}`);
  await b.getByRole("button", { name: "發佈" }).click();

  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
  await expectInHome(b, textA, true);

  // 從首頁貼文的選單靜音 A：A 的貼文從首頁消失
  const card = visible(b.locator("article").filter({ hasText: textA }));
  await card.getByRole("button", { name: "更多" }).click();
  await b.getByRole("menuitem", { name: `靜音 @${userA.handle}` }).click();
  await expect(card).toHaveCount(0);
  await expectInHome(b, textA, false);

  // 個人頁顯示已靜音，貼文仍看得到；追蹤不受影響
  await b.goto(`/${userA.handle}`);
  await expect(visible(b.getByText(`你已將 @${userA.handle} 靜音`))).toBeVisible();
  await expect(visible(b.locator("article").filter({ hasText: textA }))).toHaveCount(1);
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  // 設定 → 靜音的帳號 → 解除靜音
  await b.goto("/settings");
  await b.getByRole("link", { name: "靜音的帳號" }).click();
  await expect(b).toHaveURL(/\/settings\/muted$/);
  await visible(b.getByRole("button", { name: `解除靜音 @${userA.handle}` })).click();
  await expect(visible(b.getByRole("button", { name: `靜音 @${userA.handle}` }))).toBeVisible();
  await expectInHome(b, textA, true);

  // 從個人頁封鎖 A（先確認）
  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: `@${userA.handle} 的更多選項` }).click();
  await b.getByRole("menuitem", { name: `封鎖 @${userA.handle}` }).click();
  const dialog = b.getByRole("dialog", { name: `要封鎖 @${userA.handle} 嗎？` });
  await dialog.getByRole("button", { name: "封鎖", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(visible(b.getByText(`你已封鎖 @${userA.handle}`))).toBeVisible();
  await expect(visible(b.locator("article").filter({ hasText: textA }))).toHaveCount(0);
  await expect(b.getByRole("button", { name: "解除封鎖" })).toBeVisible();
  await expectInHome(b, textA, false);

  // A 看 B：被封鎖，沒有追蹤按鈕
  await a.goto(`/${userB.handle}`);
  await expect(visible(a.getByText(`@${userB.handle} 已封鎖你`))).toBeVisible();
  await expect(a.getByRole("button", { name: /^(追蹤|回追)$/ })).toHaveCount(0);

  // 設定 → 封鎖的帳號 → 解除封鎖；追蹤不會恢復
  await b.goto("/settings/blocked");
  await visible(b.getByRole("button", { name: `解除封鎖 @${userA.handle}` })).click();
  await expect(visible(b.getByRole("button", { name: `封鎖 @${userA.handle}` }))).toBeVisible();
  await b.goto(`/${userA.handle}`);
  await expect(visible(b.locator("article").filter({ hasText: textA }))).toHaveCount(1);
  await expect(b.getByRole("button", { name: "追蹤", exact: true })).toBeVisible();
});
