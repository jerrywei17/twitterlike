import { expect, test } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

// 新帳號的首頁有推薦追蹤；A 追蹤 B 之後，B 追蹤的 C 排在推薦頁第一位並標示原因；從推薦追蹤 C。
test("推薦追蹤", async ({ browser }, testInfo) => {
  test.setTimeout(60_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const c = await (await browser.newContext()).newPage();
  const userB = await signUp(b, testInfo, "sb");
  const userC = await signUp(c, testInfo, "sc");
  await b.goto(`/${userC.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  // A 是新帳號：首頁（窄螢幕在空白首頁中、寬螢幕在右側欄）有推薦（至少有 C 這個有追蹤者的帳號）
  await signUp(a, testInfo, "sa");
  const box = visible(a.getByRole("region", { name: "推薦追蹤" }));
  await expect(box).toHaveCount(1);
  await expect(box.getByRole("button", { name: /^(追蹤|回追) @/ }).first()).toBeVisible();

  // A 追蹤 B → C 成為第一位推薦，標示「B 在追蹤」
  await a.goto(`/${userB.handle}`);
  await a.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(a.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
  const relRequests: string[] = [];
  a.on("request", (r) => {
    if (r.url().endsWith("/twitterlike.graph.v1.GraphService/GetRelationships")) relRequests.push(r.url());
  });
  await a.goto("/connect");
  await expect(a).toHaveTitle(/推薦追蹤/);
  const main = a.locator("main");
  await expect(main.getByText(/在追蹤$/).first()).toBeVisible();
  await expect(main.getByRole("button", { name: /^(追蹤|回追) @/ }).first()).toHaveAccessibleName(`追蹤 @${userC.handle}`);
  // 每一列的追蹤按鈕合併成一個關係查詢（寬螢幕的側欄推薦可能另外一個），不是一人一個
  await a.waitForLoadState("networkidle");
  const rows = await main.getByRole("button", { name: /^(追蹤|回追) @/ }).count();
  expect(relRequests.length).toBeLessThanOrEqual(2);
  if (rows > 2) expect(relRequests.length).toBeLessThan(rows);

  // 從推薦追蹤 C
  await main.getByRole("button", { name: `追蹤 @${userC.handle}` }).click();
  await expect(main.getByRole("button", { name: `追蹤中 @${userC.handle}` })).toBeVisible();
  // 之後的推薦不再有 C（等列表載入：可能還有別人，也可能已沒有可推薦的人）
  await a.reload();
  await expect(
    main
      .getByRole("button", { name: /^(追蹤|回追) @/ })
      .or(main.getByText("目前沒有可推薦的人。"))
      .first(),
  ).toBeVisible();
  await expect(main.getByRole("button", { name: `追蹤 @${userC.handle}` })).toHaveCount(0);
});

// A 追蹤 B、B 追蹤 C：C 出現在 A 的推薦；略過後立即消失，重新整理後也不再推薦。
test("略過推薦", async ({ browser }, testInfo) => {
  test.setTimeout(60_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const c = await (await browser.newContext()).newPage();
  const userB = await signUp(b, testInfo, "db");
  const userC = await signUp(c, testInfo, "dc");
  await b.goto(`/${userC.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  await signUp(a, testInfo, "da");
  await a.goto(`/${userB.handle}`);
  await a.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(a.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  await a.goto("/connect");
  const main = a.locator("main");
  await expect(main.getByRole("button", { name: `追蹤 @${userC.handle}` })).toBeVisible();
  await main.getByRole("button", { name: `略過推薦 @${userC.handle}` }).click();
  await expect(main.getByRole("button", { name: `追蹤 @${userC.handle}` })).toHaveCount(0);
  await expect(main.getByText(`已略過 @${userC.handle}，之後不會再推薦`)).toHaveCount(1);
  // 焦點留在推薦區塊內（下一列的略過按鈕，或區塊本身）
  await expect(main.getByRole("region", { name: "推薦追蹤" }).locator(":focus").or(main.locator("section:focus"))).toHaveCount(1);

  await a.reload();
  await expect(
    main
      .getByRole("button", { name: /^(追蹤|回追) @/ })
      .or(main.getByText("目前沒有可推薦的人。"))
      .first(),
  ).toBeVisible();
  await expect(main.getByRole("button", { name: `追蹤 @${userC.handle}` })).toHaveCount(0);
});
