import { expect, test } from "@playwright/test";

import { signUp } from "./helpers";

test("設定：修改個人檔案與使用者名稱", async ({ page }, testInfo) => {
  await signUp(page, testInfo, "set");
  await page.goto("/settings");

  // 顯示名稱與自我介紹
  const name = `測試 ${Date.now() % 100000}`;
  await page.getByLabel("顯示名稱").fill(name);
  await page.getByLabel("自我介紹").fill("第一行\n第二行 ✨");
  await page.getByRole("region", { name: "個人檔案" }).getByRole("button", { name: "儲存" }).click();
  await expect(page.getByRole("status")).toHaveText("已儲存");

  // 使用者名稱：格式錯誤、保留字、可用
  const handleInput = page.getByRole("textbox", { name: "使用者名稱" });
  await handleInput.fill("ab");
  await expect(page.getByText("只能使用 4–15 個英文字母、數字或底線。")).toBeVisible();
  await handleInput.fill("settings");
  await expect(page.getByText("這個名稱無法使用。")).toBeVisible();
  const newHandle = `e2e_${Date.now().toString(36)}`.slice(0, 15);
  await handleInput.fill(newHandle);
  await expect(page.getByText("可以使用")).toBeVisible();
  await page.getByRole("button", { name: "變更" }).click();
  await expect(page.getByText("已更新。舊的個人檔案網址將無法使用。")).toBeVisible();

  // 導覽列的個人檔案連結跟著更新；新網址的個人頁顯示新資料
  await expect(page.getByRole("link", { name: "個人檔案" }).first()).toHaveAttribute("href", `/${newHandle}`);
  await page.goto(`/${newHandle}`);
  await expect(page.getByRole("heading", { name }).filter({ visible: true })).toBeVisible();
  await expect(page.getByText("第二行 ✨").filter({ visible: true })).toBeVisible();
});
