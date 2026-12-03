import { expect, test } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

// 即時更新（SSE）：不重新整理頁面，首頁出現「顯示 N 則新貼文」、導覽列未讀數增加。
// 輪詢間隔是 60 秒，以 15 秒內出現確認是即時推送。
test("即時更新：首頁新貼文與未讀通知", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "ra");
  const userB = await signUp(b, testInfo, "rb");

  // A 追蹤 B，回到首頁（目前沒有貼文）
  await a.goto(`/${userB.handle}`);
  await a.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(a.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
  await a.goto("/home");
  await expect(visible(a.getByText("歡迎來到 twitterlike"))).toBeVisible();

  // B 發文 → A 的首頁出現按鈕
  const first = `即時一 ${Date.now()}`;
  await b.getByLabel("貼文內容").fill(first);
  await b.getByRole("button", { name: "發佈" }).click();
  const showNew = visible(a.getByRole("button", { name: /顯示 \d+\+? 則新貼文/ }));
  await expect(showNew).toHaveText(/顯示 1 則新貼文/, { timeout: 15_000 });
  await showNew.click();
  await expect(visible(a.locator("article").filter({ hasText: first }))).toHaveCount(1);
  await expect(showNew).toHaveCount(0);

  // 再發兩則：數量累計
  for (const n of ["二", "三"]) {
    await b.getByLabel("貼文內容").fill(`即時${n} ${Date.now()}`);
    await b.getByRole("button", { name: "發佈" }).click();
    await expect(visible(b.locator("article").filter({ hasText: `即時${n}` }))).toHaveCount(1);
  }
  await expect(showNew).toHaveText(/顯示 2 則新貼文/, { timeout: 15_000 });

  // B 追蹤 A（A 已追蹤 B，按鈕是「回追」）→ A 的導覽列未讀數即時增加
  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "回追", exact: true }).click();
  await expect(visible(a.getByRole("link", { name: "通知（1 則未讀）" })).first()).toBeVisible({ timeout: 15_000 });

  // 看過通知後歸零
  await visible(a.getByRole("link", { name: /^通知/ }))
    .first()
    .click();
  await expect(visible(a.getByText("開始跟隨你"))).toBeVisible();
  await expect(visible(a.getByRole("link", { name: "通知", exact: true })).first()).toBeVisible({ timeout: 15_000 });
});
