import { expect, test } from "./test";

import { png, signUp } from "./helpers";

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

test("設定：上傳與移除頭像", async ({ page }, testInfo) => {
  const { handle } = await signUp(page, testInfo, "avatar");
  await page.goto("/settings");
  const region = page.getByRole("region", { name: "個人檔案" });
  const fileInput = page.getByLabel("選擇頭像圖片");

  // 副檔名像圖片但內容不是：由服務端拒絕
  await fileInput.setInputFiles({ name: "fake.png", mimeType: "image/png", buffer: Buffer.from("not really a png") });
  await expect(region.getByRole("alert")).toHaveText(/不支援這個檔案/);
  await expect(region.getByRole("button", { name: "上傳頭像" })).toBeEnabled();
  // 不支援的類型：瀏覽器端直接擋下
  await fileInput.setInputFiles({ name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("hi") });
  await expect(region.getByRole("alert")).toHaveText(/不支援這個檔案/);

  // 長方形 PNG → 服務端裁成 400×400 JPEG
  await fileInput.setInputFiles({ name: "photo.png", mimeType: "image/png", buffer: png(300, 200) });
  await expect(region.getByRole("status")).toHaveText("已更新頭像");
  const avatar = region.locator("img").first();
  await expect(avatar).toHaveAttribute("src", /\/avatars\/\d+\.jpg$/);
  await expect.poll(() => avatar.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth)).toBe(400);
  const src = await avatar.getAttribute("src");

  // 導覽列（GetMe）與個人頁都換成新頭像
  await expect(page.locator(`img[src="${src}"]`).filter({ visible: true })).not.toHaveCount(0);
  await page.goto(`/${handle}`);
  await expect(page.locator(`img[src="${src}"]`).filter({ visible: true }).first()).toBeVisible();

  // 換頭像：舊的頭像檔隨後刪除
  await page.goto("/settings");
  await fileInput.setInputFiles({ name: "photo2.png", mimeType: "image/png", buffer: png(200, 200) });
  await expect(region.getByRole("status")).toHaveText("已更新頭像");
  await expect(avatar).not.toHaveAttribute("src", src!);
  const src2 = await avatar.getAttribute("src");
  await expect.poll(() => page.request.get(src!).then((r) => r.status()), { timeout: 10_000 }).toBe(404);
  expect((await page.request.get(src2!)).status()).toBe(200);

  // 移除：頭像檔隨後刪除
  await region.getByRole("button", { name: "移除頭像" }).click();
  await expect(region.getByRole("status")).toHaveText("已移除頭像");
  await expect(region.locator("img")).toHaveCount(0);
  await expect(region.getByRole("button", { name: "上傳頭像" })).toBeVisible();
  await expect.poll(() => page.request.get(src2!).then((r) => r.status()), { timeout: 10_000 }).toBe(404);
});
