import { expect, test } from "@playwright/test";

import { logOut, PASSWORD, signUp } from "./helpers";
import { latestPasswordResetLink } from "./mailpit";

test("忘記密碼 → 信中連結設定新密碼 → 用新密碼登入", async ({ page }, testInfo) => {
  const { email } = await signUp(page, testInfo, "reset");
  await logOut(page, testInfo);

  await page.goto("/login");
  await page.getByRole("link", { name: "忘記密碼？" }).click();
  await expect(page).toHaveURL(/\/forgot-password$/);
  await page.getByLabel("Email").fill(email);
  await page.getByRole("button", { name: "寄送重設連結" }).click();
  await expect(page.getByRole("status")).toContainText(email);

  // 未註冊的 email 也顯示同樣的結果（不透露帳號是否存在）
  await page.goto("/forgot-password");
  await page.getByLabel("Email").fill(`nobody-${Date.now()}@example.com`);
  await page.getByRole("button", { name: "寄送重設連結" }).click();
  await expect(page.getByRole("status")).toContainText("如果");

  const link = await latestPasswordResetLink(email);
  await page.goto(link);
  const newPassword = "brand new secret 42";
  await page.getByLabel("新密碼", { exact: true }).fill(newPassword);
  await page.getByLabel("確認新密碼").fill("something else");
  await page.getByRole("button", { name: "設定新密碼" }).click();
  await expect(page.getByRole("main").getByRole("alert")).toHaveText("兩次輸入的密碼不一致。");

  await page.getByLabel("確認新密碼").fill(newPassword);
  await page.getByRole("button", { name: "設定新密碼" }).click();
  await expect(page).toHaveURL(/\/login\?reset=1$/);
  await expect(page.getByRole("status")).toHaveText("密碼已更新，請用新密碼登入。");

  // 舊密碼不能用，新密碼可以
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼", { exact: true }).fill(PASSWORD);
  await page.getByRole("button", { name: "登入", exact: true }).click();
  await expect(page.getByRole("main").getByRole("alert")).toHaveText("email 或密碼錯誤。");
  await page.getByLabel("密碼", { exact: true }).fill(newPassword);
  await page.getByRole("button", { name: "登入", exact: true }).click();
  await expect(page).toHaveURL(/\/home$/);

  // 連結只能用一次
  await page.goto(link);
  await page.getByLabel("新密碼", { exact: true }).fill("another secret 99");
  await page.getByLabel("確認新密碼").fill("another secret 99");
  await page.getByRole("button", { name: "設定新密碼" }).click();
  await expect(page.getByRole("main").getByRole("alert")).toContainText("這個重設連結無效或已過期");
});

test("重設頁沒有 token 時顯示連結無效", async ({ page }) => {
  await page.goto("/reset-password");
  await expect(page.getByRole("main").getByRole("alert")).toContainText("這個重設連結無效或已過期");
  await page.getByRole("link", { name: "重新申請重設密碼" }).click();
  await expect(page).toHaveURL(/\/forgot-password$/);
});
