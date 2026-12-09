import { expect, test, type Page } from "./test";

import { PASSWORD, logOut, signUp } from "./helpers";

// 以假 Google（e2e/fake-google/server.mjs）測試 Google 登入。
// 需要：web 以環境變數 GOOGLE_CLIENT_ID 啟動，auth 以 GOOGLE_CLIENT_IDS（含同一個 ID）與 GOOGLE_JWKS_URL=<fake>/certs 啟動。
const FAKE_GOOGLE = process.env.FAKE_GOOGLE_URL ?? "http://localhost:9876";
const FAKE_CLIENT_ID = "e2e-web.apps.googleusercontent.com";

type GoogleUser = { sub: string; email: string; email_verified?: boolean; name?: string; nonce?: string };

async function useFakeGoogle(page: Page, user: GoogleUser) {
  await page.route("https://accounts.google.com/gsi/client", async (route) =>
    route.fulfill({ response: await route.fetch({ url: `${FAKE_GOOGLE}/gsi/client` }) }),
  );
  await page.addInitScript((u) => {
    (window as unknown as { __fakeGoogleUser: GoogleUser }).__fakeGoogleUser = u;
  }, user);
}

const googleButton = (page: Page) => page.getByRole("button", { name: "使用 Google 帳號繼續（測試）" });

function uniq(tag: string, testInfo: { project: { name: string } }) {
  return `${tag}-${testInfo.project.name}-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
}

test.beforeEach(async ({ page }) => {
  await page.goto("/login");
  // 未設定 Google client ID 時登入頁不顯示 Google 區塊（分隔線）；設定的是真的 client ID（本機手動測試用）時
  // 假 Google 簽的 token 不會被接受。兩種情況這組測試都跳過。
  const configured = await page
    .getByRole("separator")
    .waitFor({ timeout: 5_000 })
    .then(
      () => true,
      () => false,
    );
  test.skip(!configured, "web 未設定 GOOGLE_CLIENT_ID");
  test.skip(!(await page.content()).includes(FAKE_CLIENT_ID), `web 的 GOOGLE_CLIENT_ID 不是 ${FAKE_CLIENT_ID}`);
});

test("Google 新使用者：建立帳號並前往設定", async ({ page }, testInfo) => {
  const id = uniq("g-new", testInfo);
  await useFakeGoogle(page, { sub: id, email: `${id}@gmail.example`, name: "Google 使用者" });
  await page.goto("/login");
  await googleButton(page).click();
  await expect(page).toHaveURL(/\/settings$/);
  await expect(page.getByLabel("顯示名稱")).toHaveValue("Google 使用者");
  await expect(page.getByText(`${id}@gmail.example`)).toBeVisible();
  await expect(page.getByText("已驗證")).toBeVisible();
  await expect(page.getByRole("definition").filter({ hasText: "Google" })).toBeVisible();

  // 登出後再用 Google 登入：同一個帳號，回到首頁
  await logOut(page, testInfo);
  await googleButton(page).click();
  await expect(page).toHaveURL(/\/home$/);
});

test("nonce 不符的 ID token 被拒絕", async ({ page }, testInfo) => {
  const id = uniq("g-nonce", testInfo);
  await useFakeGoogle(page, { sub: id, email: `${id}@gmail.example`, nonce: "not-the-server-nonce" });
  await page.goto("/login");
  await googleButton(page).click();
  await expect(page.getByText("Google 登入失敗，請再試一次。")).toBeVisible();
  await expect(page).toHaveURL(/\/login$/);
});

test("email 未驗證的密碼帳號：Google 登入被擋，先用密碼登入再綁定", async ({ page }, testInfo) => {
  // 註冊但不驗證 email
  const email = `e2e-${uniq("g-link", testInfo)}@example.com`;
  await page.goto("/signup");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼").fill(PASSWORD);
  await page.getByRole("button", { name: "建立帳號" }).click();
  await expect(page).toHaveURL(/\/verify-email$/);
  await page.context().clearCookies();

  const sub = uniq("g-link-sub", testInfo);
  await useFakeGoogle(page, { sub, email });
  await page.goto("/login");
  await googleButton(page).click();
  await expect(page.getByText("這個 email 已經有帳號。請先用密碼登入，再到「設定」綁定 Google。")).toBeVisible();

  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼").fill(PASSWORD);
  await page.getByRole("button", { name: "登入", exact: true }).click();
  await expect(page).toHaveURL(/\/home$/);
  await page.goto("/settings");
  await expect(page.getByText("未驗證")).toBeVisible();
  await googleButton(page).click();
  await expect(page.getByText("已綁定 Google。")).toBeVisible();
  // Google 帳號的 email 與帳號相同：帳號 email 也一併視為已驗證
  await expect(page.getByText("已驗證")).toBeVisible();
  await expect(page.getByRole("definition").filter({ hasText: "密碼、Google" })).toBeVisible();
});

test("email 已驗證的密碼帳號：Google 登入自動合併", async ({ page }, testInfo) => {
  const { email } = await signUp(page, testInfo, "g-merge");
  await logOut(page, testInfo);
  await useFakeGoogle(page, { sub: uniq("g-merge-sub", testInfo), email });
  await page.goto("/login");
  await googleButton(page).click();
  await expect(page).toHaveURL(/\/home$/);
});

test("只用 Google 登入的帳號：以 Google 再次驗證後刪除帳號", async ({ page }, testInfo) => {
  const id = uniq("g-del", testInfo);
  const user = { sub: id, email: `${id}@gmail.example`, name: "要刪除的人" };
  await useFakeGoogle(page, user);
  await page.goto("/login");
  await googleButton(page).click();
  await expect(page).toHaveURL(/\/settings$/);

  await page.getByRole("region", { name: "刪除帳號" }).getByRole("button", { name: "刪除帳號" }).click();
  const dialog = page.getByRole("dialog", { name: "永久刪除帳號？" });
  await expect(dialog.getByText("請用綁定的 Google 帳號再次驗證")).toBeVisible();
  await expect(dialog.getByLabel("輸入密碼以確認")).toHaveCount(0);
  await dialog.getByRole("button", { name: "使用 Google 帳號繼續（測試）" }).click();
  await expect(page).toHaveURL(/\/\?deleted=1$/);

  // 同一個 Google 帳號再登入：是新的帳號
  await page.goto("/login");
  await googleButton(page).click();
  await expect(page).toHaveURL(/\/settings$/);
});
