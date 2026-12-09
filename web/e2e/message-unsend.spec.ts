import { expect, test } from "./test";

import { signUp } from "./helpers";

// 收回與刪除：A 收回一則（B 即時看到「對方收回了一則訊息」）；B 刪除一則只對自己生效；B 刪除對話後，A 再傳時對話重新出現。
test("私訊收回與刪除", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "mua");
  const userB = await signUp(b, testInfo, "mub");

  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  await a.goto(`/messages/${userB.handle}`);
  const aThread = a.getByRole("list", { name: /的訊息$/ });
  for (const text of ["打錯字的訊息", "B 想刪掉的訊息"]) {
    await a.getByLabel("訊息內容").fill(text);
    await a.getByLabel("訊息內容").press("Enter");
    await expect(aThread.getByText(text, { exact: true })).toBeVisible();
  }

  await b.goto(`/messages/${userA.handle}`);
  const bThread = b.getByRole("list", { name: /的訊息$/ });
  await expect(bThread.getByText("打錯字的訊息", { exact: true })).toBeVisible();
  // 別人的訊息不能收回
  const bItem = bThread.getByRole("listitem").filter({ hasText: "打錯字的訊息" });
  await bItem.hover();
  await bItem.getByRole("button", { name: "訊息選項" }).click();
  await expect(b.getByRole("menuitem", { name: "收回" })).toHaveCount(0);
  await expect(b.getByRole("menuitem", { name: "刪除（只對你）" })).toBeVisible();
  await b.keyboard.press("Escape");

  // A 收回
  const aItem = aThread.getByRole("listitem").filter({ hasText: "打錯字的訊息" });
  await aItem.hover();
  await aItem.getByRole("button", { name: "訊息選項" }).click();
  await a.getByRole("menuitem", { name: "收回" }).click();
  await a.getByRole("dialog", { name: "要收回這則訊息嗎？" }).getByRole("button", { name: "收回" }).click();
  await expect(aThread.getByText("你收回了一則訊息")).toBeVisible();
  await expect(aThread.getByText("打錯字的訊息", { exact: true })).toHaveCount(0);
  // B 即時看到
  await expect(bThread.getByText("對方收回了一則訊息")).toBeVisible({ timeout: 15_000 });
  await expect(bThread.getByText("打錯字的訊息", { exact: true })).toHaveCount(0);

  // B 刪除一則（只對自己）：A 仍看得到
  const toDelete = bThread.getByRole("listitem").filter({ hasText: "B 想刪掉的訊息" });
  await toDelete.hover();
  await toDelete.getByRole("button", { name: "訊息選項" }).click();
  await b.getByRole("menuitem", { name: "刪除（只對你）" }).click();
  await b.getByRole("dialog", { name: "要刪除這則訊息嗎？" }).getByRole("button", { name: "刪除" }).click();
  await expect(bThread.getByText("B 想刪掉的訊息", { exact: true })).toHaveCount(0);
  await a.reload();
  await expect(a.getByRole("list", { name: /的訊息$/ }).getByText("B 想刪掉的訊息", { exact: true })).toBeVisible();

  // B 刪除對話：回到列表，對話不見
  await b.getByRole("button", { name: "對話選項" }).click();
  await b.getByRole("menuitem", { name: "刪除對話" }).click();
  await b.getByRole("dialog", { name: "要刪除對話嗎？" }).getByRole("button", { name: "刪除" }).click();
  await expect(b).toHaveURL(/\/messages$/);
  const row = b.getByRole("link", { name: new RegExp(`@${userA.handle}）的對話`) }).filter({ visible: true });
  await expect(row).toHaveCount(0);

  // A 再傳：對話重新出現，只有新的訊息
  await a.getByLabel("訊息內容").fill("還在嗎？");
  await a.getByLabel("訊息內容").press("Enter");
  await expect(row).toContainText("還在嗎？", { timeout: 15_000 });
  await row.click();
  const items = b
    .getByRole("list", { name: /的訊息$/ })
    .filter({ visible: true })
    .getByRole("listitem");
  await expect(items).toHaveCount(1);
  await expect(items).toContainText("還在嗎？");
});
