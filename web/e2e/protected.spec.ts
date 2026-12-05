import { expect, test } from "./test";

import { signUp } from "./helpers";

// 私人帳號：A 保護貼文後，B 只能送出追蹤請求；A 核准後 B 看得到貼文但不能轉推；未登入看不到。
test("私人帳號", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const anon = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "pa");
  await signUp(b, testInfo, "pb");

  // A 開啟「保護你的貼文」並發文
  await a.goto("/settings");
  const toggle = a.getByRole("checkbox", { name: /保護你的貼文/ });
  await expect(toggle).toBeEnabled();
  await toggle.check();
  await expect(toggle).toBeChecked();
  const text = `受保護的貼文 ${Date.now()}`;
  await a.goto("/home");
  await a.getByLabel("貼文內容").fill(text);
  await a.getByRole("button", { name: "發佈" }).click();
  await expect(a.getByText(text)).toBeVisible();

  // B 看 A 的個人頁：受保護（事件同步到其他服務約 1 秒，必要時重新整理）
  await expect(async () => {
    await b.goto(`/${userA.handle}`);
    await expect(b.getByText("這些貼文受到保護")).toBeVisible({ timeout: 3_000 });
  }).toPass({ timeout: 20_000 });
  await expect(b.getByRole("img", { name: "受保護的帳號" }).first()).toBeVisible();
  await expect(b.getByText(text)).toHaveCount(0);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "已送出請求", exact: true })).toBeVisible();

  // A 在通知頁看到追蹤請求並核准
  await a.goto("/notifications");
  await a.getByRole("link", { name: /追蹤請求/ }).click();
  await expect(a).toHaveURL(/\/follow-requests$/);
  await a.getByRole("button", { name: /^核准 @/ }).click();
  await expect(a.getByRole("status").filter({ hasText: "已核准" })).toBeVisible();

  // B 重新整理：看得到貼文、按鈕是「追蹤中」、不能轉推
  await b.reload();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
  const card = b.getByRole("article").filter({ hasText: text });
  await expect(card).toBeVisible();
  await expect(card.getByRole("img", { name: "受保護的貼文無法轉推" })).toBeVisible();

  // 未登入：個人頁與單則貼文都看不到
  const href = await card.locator('a[href*="/status/"]').first().getAttribute("href");
  expect(href).toBeTruthy();
  await anon.goto(`/${userA.handle}`);
  await expect(anon.getByText("這些貼文受到保護")).toBeVisible();
  await anon.goto(href!);
  await expect(anon.getByText("這則貼文受到保護")).toBeVisible();
  await expect(anon.getByText(text)).toHaveCount(0);

  // B（公開帳號）回覆 A 的貼文；B 的回覆頁往上的討論串：追蹤者 B 看得到 A 的貼文，未登入只看到「受到保護」
  const reply = `回覆受保護的貼文 ${Date.now()}`;
  await b.goto(href!);
  const replyBox = b.locator("form").filter({ has: b.getByPlaceholder("發佈你的回覆") });
  await replyBox.getByPlaceholder("發佈你的回覆").fill(reply);
  await replyBox.getByRole("button", { name: "回覆", exact: true }).click();
  const replyCard = b.getByRole("article").filter({ hasText: reply, visible: true });
  await expect(replyCard).toBeVisible();
  const replyHref = await replyCard.locator('a[href*="/status/"]').first().getAttribute("href");
  expect(replyHref).toBeTruthy();
  await b.goto(replyHref!);
  await expect(b.getByRole("article").filter({ hasText: reply, visible: true })).toBeVisible();
  await expect(b.getByRole("article").filter({ hasText: text, visible: true })).toBeVisible();
  await expect(b.getByText("這則貼文已刪除")).toHaveCount(0);
  await anon.goto(replyHref!);
  await expect(anon.getByRole("article").filter({ hasText: reply, visible: true })).toBeVisible();
  await expect(anon.getByText("這則貼文受到保護，只有作者核准的追蹤者才能看到。")).toBeVisible();
  await expect(anon.getByText(text)).toHaveCount(0);
});
