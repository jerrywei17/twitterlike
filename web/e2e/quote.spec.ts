import { expect, test } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

// A 發文；B 在單則貼文頁引用；A 收到通知；計數與引用列表；A 刪除原文後引用顯示無法顯示。
test("引用轉推", async ({ browser }, testInfo) => {
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "qa");
  await signUp(b, testInfo, "qb");
  const original = `原文 ${Date.now()}`;
  await a.getByLabel("貼文內容").fill(original);
  await a.getByRole("button", { name: "發佈" }).click();
  const card = visible(a.locator("article").filter({ hasText: original }));
  await expect(card).toHaveCount(1);
  await card.getByText(original).click();
  await expect(a).toHaveURL(/\/status\/\d+$/);
  const statusUrl = a.url();

  // B：轉推選單 → 引用
  await b.goto(statusUrl);
  await b.getByRole("button", { name: "轉推或引用" }).click();
  await expect(b.getByRole("menuitem", { name: "轉推" })).toBeVisible();
  await b.getByRole("menuitem", { name: "引用" }).click();
  const dialog = b.getByRole("dialog", { name: "引用貼文" });
  await expect(dialog.getByRole("group", { name: /引用的貼文/ })).toContainText(original);
  const comment = `我的看法 ${Date.now()}`;
  await expect(dialog.getByLabel("引用內容")).toBeFocused();
  await dialog.getByLabel("引用內容").fill(comment);
  await dialog.getByRole("button", { name: "發佈" }).click();
  const done = b.getByRole("dialog", { name: "已發佈" });
  await expect(done.getByRole("status")).toHaveText(/你的引用已發佈/);
  await done.getByRole("link", { name: "查看" }).click();

  // 引用的單則頁：嵌入原文，點了前往原文
  await expect(b).toHaveURL(/\/status\/\d+$/);
  await expect(visible(b.getByText(comment, { exact: true }))).toBeVisible();
  const quoteUrl = b.url();
  const embedded = b.getByRole("group", { name: /引用的貼文/ });
  await expect(embedded).toContainText(original);
  await embedded.click();
  await expect(b).toHaveURL(statusUrl);

  // 原文：引用數與引用列表
  await b.getByRole("link", { name: /1\s*引用/ }).click();
  await expect(b).toHaveURL(/\/quotes$/);
  await expect(b.getByRole("link", { name: "引用" })).toHaveAttribute("aria-current", "page");
  await expect(visible(b.locator("article").filter({ hasText: comment }))).toHaveCount(1);

  // A 收到引用通知（事件非同步）
  await expect(async () => {
    await a.goto("/notifications");
    await expect(visible(a.getByText("引用了你的貼文"))).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 20_000 });
  await expect(visible(a.locator("article").filter({ hasText: comment }))).toContainText(original);

  // A 刪除原文：引用保留，嵌入處顯示無法顯示
  await a.goto(statusUrl);
  await visible(a.locator("article")).first().getByRole("button", { name: "更多" }).click();
  await a.getByRole("menuitem", { name: "刪除" }).click();
  await a.getByRole("dialog").getByRole("button", { name: "刪除" }).click();
  await b.goto(quoteUrl);
  await expect(visible(b.getByText(comment, { exact: true }))).toBeVisible();
  await expect(visible(b.getByText("無法顯示這則貼文。"))).toBeVisible();
});
