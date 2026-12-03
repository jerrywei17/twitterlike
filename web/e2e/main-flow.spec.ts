import { expect, test } from "@playwright/test";

import { latestVerificationCode } from "./mailpit";

test("註冊 → 驗證 email → 發文 → 按讚 → 個人頁 SSR → 登出 → 登入", async ({ page, request }, testInfo) => {
  const email = `e2e-${testInfo.project.name}-${Date.now()}@example.com`;
  const password = "correct horse battery";
  const text = `hello from e2e ${Date.now()} 你好 👋`;

  // 註冊後導向驗證頁
  await page.goto("/signup");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼").fill(password);
  await page.getByRole("button", { name: "建立帳號" }).click();
  await expect(page).toHaveURL(/\/verify-email$/);
  await expect(page.getByText(email)).toBeVisible();

  // 以信中的驗證碼完成驗證
  await page.getByLabel("驗證碼").fill(await latestVerificationCode(email));
  await page.getByRole("button", { name: "驗證", exact: true }).click();
  await expect(page).toHaveURL(/\/home$/);

  // 發文：立即出現在首頁最上方
  await page.getByLabel("貼文內容").fill(text);
  await page.getByRole("button", { name: "發佈" }).click();
  const tweet = page.locator("article").filter({ hasText: text });
  await expect(tweet).toBeVisible();

  // 按讚（樂觀更新），重新整理後仍為已按讚（後端狀態）
  await tweet.getByRole("button", { name: "喜歡" }).click();
  await expect(tweet.getByRole("button", { name: "取消喜歡" })).toHaveAttribute("aria-pressed", "true");
  await page.waitForLoadState("networkidle");
  await page.reload();
  await expect(page.locator("article").filter({ hasText: text }).getByRole("button", { name: "取消喜歡" })).toBeVisible();

  // 個人頁：SSR 的 HTML（匿名、無 cookie）就包含貼文內容
  const handle = await page.evaluate(async () => {
    const res = await fetch("/api/connect/twitterlike.user.v1.UserService/GetMe", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    });
    return (await res.json()).profile.handle as string;
  });
  await expect
    .poll(async () => (await (await request.get(`/${handle}`, { headers: { cookie: "" } })).text()).includes("hello from e2e"), {
      message: "個人頁 SSR HTML 應包含貼文",
    })
    .toBe(true);
  await page.goto(`/${handle}`);
  await expect(page.locator("article").filter({ hasText: text })).toBeVisible();
  // 登入的使用者看到自己的按讚狀態（瀏覽器以自己的身分重新取得）
  await expect(page.locator("article").filter({ hasText: text }).getByRole("button", { name: "取消喜歡" })).toBeVisible();

  // 登出後，需登入頁導向登入頁
  if (testInfo.project.name === "desktop") {
    await page.getByRole("button", { name: "登出" }).click();
    await expect(page).toHaveURL(/\/login$/);
  } else {
    // 窄螢幕沒有側欄的登出按鈕（帳號選單之後再做），直接清 cookie 模擬登出
    await page.context().clearCookies();
  }
  await page.goto("/home");
  await expect(page).toHaveURL(/\/login\?next=%2Fhome$/);

  // 登入後回到原本要去的頁面
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼").fill(password);
  await page.getByRole("button", { name: "登入" }).click();
  await expect(page).toHaveURL(/\/home$/);
  await expect(page.locator("article").filter({ hasText: text })).toBeVisible();
});

test("未登入可以看公開個人頁，看不到首頁", async ({ page }) => {
  await page.goto("/home");
  await expect(page).toHaveURL(/\/login\?next=%2Fhome$/);
  await page.goto("/nobody_here_404");
  await expect(page.getByText("這個帳號不存在")).toBeVisible();
});
