import { expect, test } from "./test";

import { signUp } from "./helpers";

// 訊息請求：沒有追蹤 B 的 A 傳訊息 → B 的「訊息請求」（不算未讀）→ B 接受後移到收件匣、A 看到已讀。
// C 的請求被 B 刪除；B 關閉訊息請求後，C 不能再傳。
test("訊息請求", async ({ browser }, testInfo) => {
  test.setTimeout(120_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const c = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "mra");
  const userB = await signUp(b, testInfo, "mrb");
  const userC = await signUp(c, testInfo, "mrc");

  // A → B：訊息請求，只能傳文字
  await a.goto(`/messages/${userB.handle}`);
  await expect(a.getByText(/這是訊息請求/)).toBeVisible();
  await expect(a.getByRole("button", { name: "加入圖片" })).toHaveCount(0);
  await a.getByLabel("訊息內容").fill("你好，我是 A");
  await a.getByLabel("訊息內容").press("Enter");
  const aThread = a.getByRole("list", { name: /的訊息$/ });
  await expect(aThread.getByText("你好，我是 A", { exact: true })).toBeVisible();

  // B：不算未讀；收件匣上方出現「訊息請求 1」
  await b.goto("/messages");
  const requestsLink = b.getByRole("link", { name: /^訊息請求/ }).filter({ visible: true });
  await expect(requestsLink).toContainText("1", { timeout: 15_000 });
  // 導覽列的「訊息」沒有未讀數字
  await expect(b.getByRole("link", { name: /^訊息(（.*未讀）)?$/ }).filter({ visible: true })).toHaveAccessibleName("訊息");
  await expect(b.getByRole("link", { name: new RegExp(`@${userA.handle}）的對話`) })).toHaveCount(0);
  await requestsLink.click();
  await expect(b).toHaveURL(/\/messages\/requests$/);
  await b
    .getByRole("link", { name: new RegExp(`@${userA.handle}）的對話`) })
    .filter({ visible: true })
    .click();

  // B 打開請求：只能接受或刪除；A 還看不到已讀
  const request = b.getByRole("region", { name: "訊息請求" });
  await expect(request).toBeVisible();
  await expect(b.getByLabel("訊息內容")).toHaveCount(0);
  await expect(b.getByRole("list", { name: /的訊息$/ }).getByText("你好，我是 A", { exact: true })).toBeVisible();
  await a.reload();
  await expect(a.getByRole("list", { name: /的訊息$/ }).getByText("你好，我是 A", { exact: true })).toBeVisible();
  await expect(a.getByRole("list", { name: /的訊息$/ }).getByText(/已讀/)).toHaveCount(0);

  // B 接受：可以回覆；A 看到已讀與回覆
  await request.getByRole("button", { name: "接受" }).click();
  await expect(request).toHaveCount(0);
  await b.getByLabel("訊息內容").fill("嗨 A");
  await b.getByLabel("訊息內容").press("Enter");
  await expect(a.getByRole("list", { name: /的訊息$/ }).getByText("嗨 A", { exact: true })).toBeVisible({ timeout: 15_000 });
  await expect(a.getByRole("list", { name: /的訊息$/ }).getByText(/已讀/)).toBeVisible({ timeout: 15_000 });
  await expect(a.getByText(/這是訊息請求/)).toHaveCount(0);
  await b.goto("/messages");
  await expect(b.getByRole("link", { name: new RegExp(`@${userA.handle}）的對話`) }).filter({ visible: true })).toBeVisible();

  // C → B 的請求被 B 刪除
  await c.goto(`/messages/${userB.handle}`);
  await c.getByLabel("訊息內容").fill("要不要買保險");
  await c.getByLabel("訊息內容").press("Enter");
  await expect(c.getByRole("list", { name: /的訊息$/ }).getByText("要不要買保險", { exact: true })).toBeVisible();
  await b.goto(`/messages/${userC.handle}`);
  await b.getByRole("region", { name: "訊息請求" }).getByRole("button", { name: "刪除" }).click();
  await expect(b).toHaveURL(/\/messages\/requests$/);
  await expect(b.getByText("沒有訊息請求").filter({ visible: true })).toBeVisible();

  // B 關閉訊息請求：C 不能再傳
  await b.goto("/settings");
  const toggle = b.getByRole("checkbox", { name: /接受訊息請求/ });
  await expect(toggle).toBeChecked();
  await toggle.uncheck();
  await expect(toggle).not.toBeChecked();
  await expect(toggle).toBeEnabled();
  await c.reload();
  await expect(c.getByText("對方只接受追蹤的人或聊過的人傳來的訊息。")).toBeVisible();
  await expect(c.getByLabel("訊息內容")).toHaveCount(0);
});
