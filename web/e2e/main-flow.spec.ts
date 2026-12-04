import { expect, test } from "./test";

import { logOut, PASSWORD, signUp } from "./helpers";

test("註冊 → 驗證 email → 發文 → 按讚 → 個人頁 SSR → 登出 → 登入", async ({ page, request }, testInfo) => {
  const text = `hello from e2e ${Date.now()} 你好 👋`;

  // 註冊、以信中的驗證碼完成驗證
  const { email, handle } = await signUp(page, testInfo, "main");

  // 發文：立即出現在首頁最上方
  await page.getByLabel("貼文內容").fill(text);
  await page.getByRole("button", { name: "發佈" }).click();
  const tweet = page.locator("article").filter({ hasText: text, visible: true });
  await expect(tweet).toBeVisible();

  // 按讚（樂觀更新），重新整理後仍為已按讚（後端狀態）。
  // 瀏覽器以 protobuf binary 呼叫 API（轉傳的服務還不認得的新欄位才不會在 JSON 編碼時遺失，見 src/lib/api/client.ts）
  const likeRequest = page.waitForRequest((r) => r.url().endsWith("/api/connect/twitterlike.tweet.v1.TweetService/LikeTweet"));
  await tweet.getByRole("button", { name: "喜歡" }).click();
  expect((await likeRequest).headers()["content-type"]).toBe("application/proto");
  await expect(tweet.getByRole("button", { name: "取消喜歡" })).toHaveAttribute("aria-pressed", "true");
  await page.waitForLoadState("networkidle");
  await page.reload();
  await expect(page.locator("article").filter({ hasText: text, visible: true }).getByRole("button", { name: "取消喜歡" })).toBeVisible();

  // 個人頁：SSR 的 HTML（匿名、無 cookie）就包含貼文內容
  await expect
    .poll(async () => (await (await request.get(`/${handle}`, { headers: { cookie: "" } })).text()).includes("hello from e2e"), {
      message: "個人頁 SSR HTML 應包含貼文",
    })
    .toBe(true);
  await page.goto(`/${handle}`);
  await expect(page.locator("article").filter({ hasText: text, visible: true })).toBeVisible();
  // 登入的使用者看到自己的按讚狀態（瀏覽器以自己的身分重新取得）
  await expect(page.locator("article").filter({ hasText: text, visible: true }).getByRole("button", { name: "取消喜歡" })).toBeVisible();

  // 登出後，需登入頁導向登入頁
  await logOut(page, testInfo);
  await page.goto("/home");
  await expect(page).toHaveURL(/\/login\?next=%2Fhome$/);

  // 登入後回到原本要去的頁面
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼").fill(PASSWORD);
  await page.getByRole("button", { name: "登入" }).click();
  await expect(page).toHaveURL(/\/home$/);
  await expect(page.locator("article").filter({ hasText: text, visible: true })).toBeVisible();
});

test("未登入可以看公開個人頁，看不到首頁", async ({ page }) => {
  await page.goto("/home");
  await expect(page).toHaveURL(/\/login\?next=%2Fhome$/);
  await page.goto("/nobody_here_404");
  await expect(page.getByText("這個帳號不存在")).toBeVisible();
});
