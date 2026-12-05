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

// 首頁新貼文數只算讀者看得到的：C 轉推 A 的貼文後，A 改為受保護 → 不追蹤 A 的 B 看不到那則轉推，也不計入。
test("即時更新：看不到的轉推不計入新貼文數", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const c = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "rva");
  await signUp(b, testInfo, "rvb");
  const userC = await signUp(c, testInfo, "rvc");

  // A 發文；B 追蹤 C（不追蹤 A），停在首頁
  const original = `之後會受保護 ${Date.now()}`;
  await a.getByLabel("貼文內容").fill(original);
  await a.getByRole("button", { name: "發佈" }).click();
  const card = visible(a.locator("article").filter({ hasText: original }));
  await expect(card).toHaveCount(1);
  await card.getByText(original).click();
  await expect(a).toHaveURL(/\/status\/\d+$/);
  const statusUrl = a.url();
  await b.goto(`/${userC.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
  await b.goto("/home");
  await expect(visible(b.getByText("歡迎來到 twitterlike"))).toBeVisible();

  // C 轉推 → B 的新貼文數 1
  await c.goto(statusUrl);
  await c.getByRole("button", { name: "轉推或引用" }).click();
  await c.getByRole("menuitem", { name: "轉推" }).click();
  const showNew = visible(b.getByRole("button", { name: /顯示 \d+\+? 則新貼文/ }));
  await expect(showNew).toHaveText(/顯示 1 則新貼文/, { timeout: 15_000 });

  // A 改為受保護；等 tweet 服務生效（C 不追蹤 A，看不到原文）
  await a.goto("/settings");
  const toggle = a.getByRole("checkbox", { name: /保護你的貼文/ });
  await expect(toggle).toBeEnabled();
  await toggle.check();
  await expect(toggle).toBeChecked();
  await expect(async () => {
    await c.goto(statusUrl);
    await expect(c.getByText("這則貼文受到保護")).toBeVisible({ timeout: 3_000 });
  }).toPass({ timeout: 20_000 });

  // C 再發兩則：B 的數量是 2（看不到的轉推不算），不是 3
  await c.goto("/home");
  for (const n of ["一", "二"]) {
    await c.getByLabel("貼文內容").fill(`C 的新貼文${n} ${Date.now()}`);
    await c.getByRole("button", { name: "發佈" }).click();
    await expect(visible(c.locator("article").filter({ hasText: `C 的新貼文${n}` }))).toHaveCount(1);
  }
  await expect(showNew).toHaveText(/顯示 2 則新貼文/, { timeout: 15_000 });
  await b.waitForTimeout(4_000); // 重新計算的最短間隔是 3 秒：確認不會再變成 3
  await expect(showNew).toHaveText(/顯示 2 則新貼文/);
  await showNew.click();
  await expect(visible(b.locator("article").filter({ hasText: "C 的新貼文" }))).toHaveCount(2);
  await expect(visible(b.locator("article").filter({ hasText: original }))).toHaveCount(0);
});
