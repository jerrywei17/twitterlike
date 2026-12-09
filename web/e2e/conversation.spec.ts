import { expect, test } from "./test";

import { signUp } from "./helpers";

// 兩個使用者：A 發文；B 追蹤 A、按讚、在單則貼文頁回覆；A 在通知頁看到這三件事。
test("單則貼文頁回覆 → 通知", async ({ browser, request }, testInfo) => {
  const ctxA = await browser.newContext();
  const ctxB = await browser.newContext();
  const a = await ctxA.newPage();
  const b = await ctxB.newPage();
  const text = `原文 ${Date.now()}`;
  const replyText = `回覆 ${Date.now()} 🙂`;

  // A 發文，點貼文進入單則貼文頁
  const userA = await signUp(a, testInfo, "a");
  await a.getByLabel("貼文內容").fill(text);
  await a.getByRole("button", { name: "發佈" }).click();
  await a.locator("article").filter({ hasText: text, visible: true }).getByText(text).click();
  await expect(a).toHaveURL(new RegExp(`/${userA.handle}/status/\\d+$`));
  const statusPath = new URL(a.url()).pathname;
  await expect(a.getByRole("article", { name: /的貼文$/ })).toContainText(text);

  // 單則貼文頁是 SSR：匿名的 HTML 就包含貼文
  await expect
    .poll(async () => (await (await request.get(statusPath, { headers: { cookie: "" } })).text()).includes(text), {
      message: "單則貼文頁 SSR HTML 應包含貼文",
    })
    .toBe(true);
  // 網址中的 handle 不符時導向正確的網址
  await a.goto(statusPath.replace(userA.handle, "someone_else"));
  await expect(a).toHaveURL(new RegExp(`${statusPath}$`));

  // B 追蹤 A、按讚、回覆
  const userB = await signUp(b, testInfo, "b");
  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  await b.goto(statusPath);
  const detail = b.getByRole("article", { name: /的貼文$/ });
  // 別人的貼文：「更多」選單沒有刪除，只有靜音／封鎖作者
  await expect(detail).toBeVisible();
  await detail.getByRole("button", { name: "更多" }).click();
  await expect(b.getByRole("menuitem", { name: `封鎖 @${userA.handle}` })).toBeVisible();
  await expect(b.getByRole("menuitem", { name: "刪除" })).toHaveCount(0);
  await b.keyboard.press("Escape");
  await expect(b.getByRole("menu")).toHaveCount(0);
  await detail.getByRole("button", { name: "喜歡" }).click();
  await expect(detail.getByRole("button", { name: "取消喜歡" })).toBeVisible();
  await detail.getByRole("button", { name: "回覆" }).click();
  await expect(b.getByLabel("回覆內容")).toBeFocused();
  await b.getByLabel("回覆內容").fill(replyText);
  await b.getByRole("button", { name: "回覆", exact: true }).last().click();
  await expect(b.locator("article").filter({ hasText: replyText, visible: true })).toBeVisible();
  await expect(detail.getByRole("button", { name: "回覆" })).toContainText("1");

  // 重新整理後回覆仍在（後端資料）
  await b.reload();
  await expect(b.locator("article").filter({ hasText: replyText, visible: true })).toBeVisible();

  // A：通知經事件非同步產生，先等後端的未讀數到 3（追蹤、按讚、回覆），再看導覽列的未讀數
  await expect
    .poll(
      () =>
        a.evaluate(async () => {
          const res = await fetch("/api/connect/twitterlike.notification.v1.NotificationService/GetUnreadNotificationCount", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: "{}",
          });
          return Number((await res.json()).count ?? 0);
        }),
      { message: "A 應有 3 則未讀通知", timeout: 20_000 },
    )
    .toBe(3);
  await a.goto("/home");
  await expect(a.getByRole("link", { name: "通知（3 則未讀）" }).first()).toBeVisible();

  await a.getByRole("link", { name: /^通知/ }).first().click();
  await expect(a).toHaveURL(/\/notifications$/);
  await expect(a.getByText("開始跟隨你")).toBeVisible();
  await expect(a.getByText("喜歡你的貼文")).toBeVisible();
  await expect(a.locator("article").filter({ hasText: replyText, visible: true })).toBeVisible();
  // 看過之後未讀數歸零
  await expect(a.getByRole("link", { name: "通知", exact: true }).first()).toBeVisible();

  // 點回覆進入回覆的單則貼文頁：上方顯示被回覆的原文
  await a.locator("article").filter({ hasText: replyText, visible: true }).getByText(replyText).click();
  await expect(a).toHaveURL(/\/status\/\d+$/);
  await expect(a.locator("article").filter({ hasText: text, visible: true }).first()).toBeVisible();
  await expect(a.getByRole("article", { name: /的貼文$/ })).toContainText(replyText);

  // 誰按讚：A 從原文的「1 喜歡」進入列表，看到 B；B 追蹤了 A，所以按鈕是「回追」
  await a.goto(statusPath);
  await a.getByRole("link", { name: "1 喜歡" }).click();
  await expect(a).toHaveURL(new RegExp(`${statusPath}/likes$`));
  const row = a.getByText(`@${userB.handle}`).filter({ visible: true });
  await expect(row).toBeVisible();
  await expect(a.getByRole("button", { name: "回追", exact: true }).filter({ visible: true })).toBeVisible();
  await a.getByRole("link", { name: "轉推" }).filter({ visible: true }).click();
  await expect(a).toHaveURL(new RegExp(`${statusPath}/retweets$`));
  await expect(a.getByText("還沒有人轉推這則貼文。")).toBeVisible();

  await ctxA.close();
  await ctxB.close();
});

test("不存在的貼文顯示找不到", async ({ page }) => {
  await page.goto("/nobody_here_404/status/123");
  await expect(page.getByText("這則貼文不存在")).toBeVisible();
  await page.goto("/nobody_here_404/status/abc");
  await expect(page.getByText("這則貼文不存在")).toBeVisible();
});
