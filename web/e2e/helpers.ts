import { expect, type Page, type TestInfo } from "@playwright/test";

import { latestVerificationCode } from "./mailpit";

export const PASSWORD = "correct horse battery";

/** 註冊並完成 email 驗證，停在 /home。回傳 email 與系統配發的 handle。 */
export async function signUp(page: Page, testInfo: TestInfo, tag: string): Promise<{ email: string; handle: string }> {
  const email = `e2e-${tag}-${testInfo.project.name}-${Date.now()}-${Math.random().toString(36).slice(2, 6)}@example.com`;
  await page.goto("/signup");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼").fill(PASSWORD);
  await page.getByRole("button", { name: "建立帳號" }).click();
  await expect(page).toHaveURL(/\/verify-email$/);
  await expect(page.getByText(email)).toBeVisible();

  await page.getByLabel("驗證碼").fill(await latestVerificationCode(email));
  await page.getByRole("button", { name: "驗證", exact: true }).click();
  await expect(page).toHaveURL(/\/home$/);
  return { email, handle: await myHandle(page) };
}

/** 經 BFF 取得目前登入者的 handle。 */
export async function myHandle(page: Page): Promise<string> {
  return page.evaluate(async () => {
    const res = await fetch("/api/connect/twitterlike.user.v1.UserService/GetMe", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    });
    return (await res.json()).profile.handle as string;
  });
}

/** 登出：寬螢幕用側欄按鈕，窄螢幕用帳號選單。 */
export async function logOut(page: Page, testInfo: TestInfo) {
  if (testInfo.project.name === "mobile") {
    await page.getByRole("button", { name: "帳號選單" }).click();
    await page.getByRole("menuitem", { name: "登出" }).click();
  } else {
    await page.getByRole("button", { name: "登出" }).click();
  }
  await expect(page).toHaveURL(/\/login$/);
}
