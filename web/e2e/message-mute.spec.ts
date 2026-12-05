import { expect, test } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

// 靜音與私訊：B 靜音 A 後仍收得到 A 的訊息，但導覽列不再計入未讀；列表與對話標示已靜音；在對話中解除靜音後恢復。
test("私訊與靜音", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "mma");
  const userB = await signUp(b, testInfo, "mmb");

  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  await a.goto(`/messages/${userB.handle}`);
  await a.getByLabel("訊息內容").fill("在嗎");
  await a.getByLabel("訊息內容").press("Enter");
  await expect(a.getByRole("list", { name: /的訊息$/ }).getByText("在嗎", { exact: true })).toBeVisible();

  const nav = visible(b.getByRole("link", { name: /^訊息(（.*未讀）)?$/ }));
  await expect(nav).toHaveAccessibleName(/1 個對話未讀/, { timeout: 15_000 });

  // B 從 A 的個人檔案靜音 A：導覽列的未讀消失（私訊副本約 1 秒後更新）
  await visible(b.getByRole("button", { name: `@${userA.handle} 的更多選項` })).click();
  await b.getByRole("menuitem", { name: `靜音 @${userA.handle}` }).click();
  await expect(nav).toHaveAccessibleName("訊息", { timeout: 15_000 });

  // 列表標示已靜音（未讀數仍在），對話中顯示提示
  await expect(async () => {
    await b.goto("/messages");
    await expect(visible(b.getByRole("link", { name: new RegExp(`@${userA.handle}）的對話，1 則未讀，已靜音`) }))).toBeVisible({
      timeout: 2_000,
    });
  }).toPass({ timeout: 15_000 });
  await visible(b.getByRole("link", { name: new RegExp(`@${userA.handle}）的對話`) })).click();
  await expect(b.getByRole("list", { name: /的訊息$/ }).getByText("在嗎", { exact: true })).toBeVisible();
  const notice = b.getByText(`你已靜音 @${userA.handle}：他的訊息不會計入未讀。`);
  await expect(notice).toBeVisible();

  // 靜音期間的新訊息也不計入（B 離開對話，避免直接標示已讀）
  await b.goto("/home");
  await a.getByLabel("訊息內容").fill("還在嗎");
  await a.getByLabel("訊息內容").press("Enter");
  await expect(a.getByRole("list", { name: /的訊息$/ }).getByText("還在嗎", { exact: true })).toBeVisible();
  await b.waitForTimeout(3_000);
  await expect(nav).toHaveAccessibleName("訊息");

  // 在對話中解除靜音：提示消失；離開後導覽列恢復未讀
  await b.goto(`/messages/${userA.handle}`);
  await b.getByRole("button", { name: "解除靜音" }).click();
  await expect(notice).toHaveCount(0);
  await b.goto("/home");
  await a.getByLabel("訊息內容").fill("第三則");
  await a.getByLabel("訊息內容").press("Enter");
  await expect(nav).toHaveAccessibleName(/1 個對話未讀/, { timeout: 15_000 });
});
