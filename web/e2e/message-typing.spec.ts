import { expect, test } from "./test";

import { signUp } from "./helpers";

// 正在輸入：B 追蹤 A，A 在對話中輸入時 B 看到「正在輸入…」；清空後消失；再輸入並送出後消失、訊息出現。
// 訊息請求（還沒被接受）：C 輸入時 A 看不到。
test("私訊正在輸入", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "tya");
  const userB = await signUp(b, testInfo, "tyb");

  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  await a.goto(`/messages/${userB.handle}`);
  await b.goto(`/messages/${userA.handle}`);
  const typing = b.getByRole("status").filter({ hasText: "正在輸入" });
  await expect(b.getByLabel("訊息內容")).toBeVisible();
  await expect(typing).toHaveCount(0);

  const input = a.getByLabel("訊息內容");
  await input.fill("我想");
  await expect(typing).toHaveText(/ 正在輸入…$/, { timeout: 15_000 });
  await input.fill("");
  await expect(typing).toHaveCount(0, { timeout: 15_000 });

  await input.fill("晚上要不要吃飯");
  await expect(typing).toBeVisible({ timeout: 15_000 });
  await input.press("Enter");
  await expect(b.getByRole("list", { name: /的訊息$/ }).getByText("晚上要不要吃飯", { exact: true })).toBeVisible({ timeout: 15_000 });
  await expect(typing).toHaveCount(0);

  // 反方向也可以（B 回覆）
  await b.getByLabel("訊息內容").fill("好啊");
  const aTyping = a.getByRole("status").filter({ hasText: "正在輸入" });
  await expect(aTyping).toBeVisible({ timeout: 15_000 });
  await b.getByLabel("訊息內容").fill("");
  await expect(aTyping).toHaveCount(0, { timeout: 15_000 });

  // C 和 A 沒有關係：C 輸入的會是訊息請求，A 看不到
  const c = await (await browser.newContext()).newPage();
  const userC = await signUp(c, testInfo, "tyc");
  await a.goto(`/messages/${userC.handle}`);
  await c.goto(`/messages/${userA.handle}`);
  await expect(c.getByText(/這是訊息請求/)).toBeVisible();
  await c.getByLabel("訊息內容").fill("嗨，認識一下");
  await a.waitForTimeout(5_000); // 足以涵蓋串流延遲；期間不應出現
  await expect(a.getByRole("status").filter({ hasText: "正在輸入" })).toHaveCount(0);
});
