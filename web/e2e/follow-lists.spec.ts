import { expect, test } from "./test";

import { signUp } from "./helpers";

// B 追蹤 A：A 的跟隨者清單有 B（A 看到「回追」），B 的跟隨中清單有 A；未登入也能看。
test("跟隨者／跟隨中清單", async ({ browser }, testInfo) => {
  const ctxA = await browser.newContext();
  const ctxB = await browser.newContext();
  const a = await ctxA.newPage();
  const b = await ctxB.newPage();
  const userA = await signUp(a, testInfo, "fa");
  const userB = await signUp(b, testInfo, "fb");

  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  // A 從自己的個人頁點「跟隨者」
  await a.goto(`/${userA.handle}`);
  await a
    .getByRole("link", { name: /位跟隨者/ })
    .filter({ visible: true })
    .click();
  await expect(a).toHaveURL(new RegExp(`/${userA.handle}/followers$`));
  const nav = a.getByRole("navigation", { name: "跟隨" }).filter({ visible: true });
  await expect(nav.getByRole("link", { name: "跟隨者" })).toHaveAttribute("aria-current", "page");
  const rowB = a.getByRole("link", { name: new RegExp(`@${userB.handle}`) }).filter({ visible: true });
  await expect(rowB.first()).toBeVisible();
  // 寬螢幕右側欄的推薦追蹤也可能有「回追 @B」：只看清單本身
  await expect(a.locator("main").getByRole("button", { name: "回追", exact: true }).filter({ visible: true })).toBeVisible();

  // 切到「跟隨中」：A 沒有追蹤任何人
  await nav.getByRole("link", { name: "跟隨中" }).click();
  await expect(a).toHaveURL(new RegExp(`/${userA.handle}/following$`));
  await expect(a.getByText("還沒有跟隨任何人。").filter({ visible: true })).toBeVisible();

  // B 的跟隨中有 A；handle 大小寫不同時導向正式網址
  await b.goto(`/${userB.handle.toUpperCase()}/following`);
  await expect(b).toHaveURL(new RegExp(`/${userB.handle}/following$`));
  await expect(
    b
      .getByRole("link", { name: new RegExp(`@${userA.handle}`) })
      .filter({ visible: true })
      .first(),
  ).toBeVisible();
  await expect(b.locator("main").getByRole("button", { name: "追蹤中", exact: true }).filter({ visible: true })).toBeVisible();

  // 未登入也能看清單（沒有追蹤按鈕）
  const anon = await (await browser.newContext()).newPage();
  await anon.goto(`/${userA.handle}/followers`);
  await expect(
    anon
      .getByRole("link", { name: new RegExp(`@${userB.handle}`) })
      .filter({ visible: true })
      .first(),
  ).toBeVisible();
  await expect(anon.getByRole("button", { name: /追蹤|回追/ })).toHaveCount(0);

  // 不存在的帳號
  await anon.goto("/no_such_user_x/followers");
  await expect(anon.getByText("這個帳號不存在").filter({ visible: true })).toBeVisible();
});
