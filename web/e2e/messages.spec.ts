import { expect, test } from "./test";

import { signUp } from "./helpers";

// 私訊：對方沒追蹤你時是訊息請求；B 追蹤 A 後 A 傳訊息，B 的導覽列即時出現未讀、讀了之後回覆，A 即時看到回覆與「已讀」。
test("私訊", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "ma");
  const userB = await signUp(b, testInfo, "mb");

  // A 從 B 的個人檔案進入對話：B 沒有追蹤 A，傳出去會是訊息請求（見 message-requests.spec.ts）
  await a.goto(`/${userB.handle}`);
  await a.getByRole("link", { name: "傳送訊息" }).click();
  await expect(a).toHaveURL(new RegExp(`/messages/${userB.handle}$`));
  await expect(a.getByText(/這是訊息請求/)).toBeVisible();
  await expect(a.getByRole("button", { name: "加入圖片" })).toHaveCount(0);

  // B 追蹤 A，B 停在首頁
  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
  await b.goto("/home");
  const bNav = b.getByRole("link", { name: /^訊息/ }).filter({ visible: true });
  await expect(bNav).toHaveAccessibleName("訊息");

  // A 重新整理後可以傳；Enter 送出
  await a.reload();
  const input = a.getByLabel("訊息內容");
  await input.fill("哈囉，B");
  await input.press("Enter");
  const aThread = a.getByRole("list", { name: /的訊息$/ });
  await expect(aThread.getByText("哈囉，B", { exact: true })).toBeVisible();
  await expect(input).toHaveValue("");

  // B 的導覽列即時出現未讀
  await expect(bNav).toHaveAccessibleName("訊息（1 個對話未讀）", { timeout: 15_000 });
  await bNav.click();
  await expect(b).toHaveURL(/\/messages$/);
  await b.getByRole("link", { name: new RegExp(`@${userA.handle}）的對話，1 則未讀$`) }).click();
  await expect(b.getByRole("list", { name: /的訊息$/ }).getByText("哈囉，B", { exact: true })).toBeVisible();
  // 讀了之後未讀消失
  await expect(bNav).toHaveAccessibleName("訊息", { timeout: 15_000 });

  // A 看到「已讀」；B 回覆，A 即時看到
  await expect(aThread.getByText(/已讀/)).toBeVisible({ timeout: 15_000 });
  await b.getByLabel("訊息內容").fill("嗨，A");
  await b.getByRole("button", { name: "傳送" }).click();
  await expect(aThread.getByText("嗨，A", { exact: true })).toBeVisible({ timeout: 15_000 });

  // A 的對話列表：最新一則是 B 的回覆（A 正在看，已讀）
  await a.getByRole("link", { name: "返回訊息" }).click();
  const row = a.getByRole("link", { name: new RegExp(`@${userB.handle}）的對話$`) });
  await expect(row).toBeVisible();
  await expect(row).toContainText("嗨，A");
});
