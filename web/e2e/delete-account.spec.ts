import { expect, test } from "@playwright/test";

import { PASSWORD, signUp } from "./helpers";

test("刪除帳號：確認密碼後刪除，之後無法登入、個人頁消失", async ({ page }, testInfo) => {
  const { email, handle } = await signUp(page, testInfo, "del");
  await page.goto("/settings");
  const section = page.getByRole("region", { name: "刪除帳號" });
  await section.getByRole("button", { name: "刪除帳號" }).click();

  const dialog = page.getByRole("dialog", { name: "永久刪除帳號？" });
  await expect(dialog).toBeVisible();
  // 取消不會刪除
  await dialog.getByRole("button", { name: "取消" }).click();
  await expect(dialog).toBeHidden();

  await section.getByRole("button", { name: "刪除帳號" }).click();
  await expect(dialog.getByRole("button", { name: "永久刪除" })).toBeDisabled();
  await dialog.getByLabel("輸入密碼以確認").fill("wrong password 123");
  await dialog.getByRole("button", { name: "永久刪除" }).click();
  await expect(dialog.getByRole("alert")).toHaveText("密碼錯誤。");

  await dialog.getByLabel("輸入密碼以確認").fill(PASSWORD);
  await dialog.getByRole("button", { name: "永久刪除" }).click();
  await expect(page).toHaveURL(/\/\?deleted=1$/);
  await expect(page.getByRole("status")).toHaveText("你的帳號已刪除。");

  // 已登出：進不了需要登入的頁面
  await page.goto("/home");
  await expect(page).toHaveURL(/\/login\?next=%2Fhome$/);
  // 不能再用原本的帳密登入
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼", { exact: true }).fill(PASSWORD);
  await page.getByRole("button", { name: "登入", exact: true }).click();
  await expect(page.getByRole("main").getByRole("alert")).toHaveText("email 或密碼錯誤。");

  // 個人檔案由事件非同步刪除；公開頁有數秒快取
  await expect(async () => {
    await page.goto(`/${handle}`);
    await expect(page.getByText("這個帳號不存在").filter({ visible: true })).toBeVisible({ timeout: 1_000 });
  }).toPass({ timeout: 20_000 });
});
