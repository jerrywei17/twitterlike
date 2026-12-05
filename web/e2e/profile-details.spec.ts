import { expect, test } from "./test";

import { png, signUp } from "./helpers";

test("個人頁：封面、所在地、網站與媒體分頁", async ({ page }, testInfo) => {
  test.setTimeout(60_000);
  const { handle } = await signUp(page, testInfo, "detail");
  await page.goto("/settings");
  const region = page.getByRole("region", { name: "個人檔案" });

  // 封面：長方形 PNG → 服務端裁成 1500×500
  await page.getByLabel("選擇封面圖片").setInputFiles({ name: "banner.png", mimeType: "image/png", buffer: png(300, 300) });
  await expect(region.getByRole("status").filter({ hasText: "已更新封面" })).toBeVisible();
  const banner = region.locator('img[src*="/banners/"]');
  await expect(banner).toHaveAttribute("src", /\/banners\/\d+\.jpg$/);
  await expect
    .poll(() => banner.evaluate((el: HTMLImageElement) => el.complete && `${el.naturalWidth}x${el.naturalHeight}`))
    .toBe("1500x500");
  const bannerSrc = await banner.getAttribute("src");

  // 所在地與網站（沒寫 scheme 時補上 https://；不合規定的網址顯示錯誤）
  await region.getByLabel("網站").fill("not a url");
  await region.getByRole("button", { name: "儲存" }).click();
  await expect(region.getByRole("alert")).toBeVisible();
  await region.getByLabel("所在地").fill("台北市");
  await region.getByLabel("網站").fill("example.com/me");
  await region.getByRole("button", { name: "儲存" }).click();
  await expect(region.getByRole("status").filter({ hasText: "已儲存" })).toBeVisible();
  await expect(region.getByLabel("網站")).toHaveValue("https://example.com/me");

  // 發一則有圖片、一則純文字
  await page.goto("/home");
  const composer = page.locator("form").filter({ has: page.getByLabel("貼文內容") });
  await composer.getByLabel("貼文內容").fill("有圖的貼文");
  await composer.getByLabel("選擇圖片或影片").setInputFiles({ name: "a.png", mimeType: "image/png", buffer: png(64, 64) });
  await expect(composer.getByRole("list", { name: "已加入的媒體" })).toBeVisible();
  await expect(composer.getByRole("button", { name: "發佈" })).toBeEnabled({ timeout: 15_000 });
  await composer.getByRole("button", { name: "發佈" }).click();
  await expect(page.locator("article").filter({ hasText: "有圖的貼文", visible: true })).toBeVisible();
  await composer.getByLabel("貼文內容").fill("純文字貼文");
  await composer.getByRole("button", { name: "發佈" }).click();
  await expect(page.locator("article").filter({ hasText: "純文字貼文", visible: true })).toBeVisible();

  // 個人頁：封面、所在地、網站連結
  await page.goto(`/${handle}`);
  const main = page.locator("main").filter({ visible: true });
  await expect(main.locator(`img[src="${bannerSrc}"]`)).toBeVisible();
  await expect(main.getByText("台北市", { exact: true })).toBeVisible();
  const site = main.getByRole("link", { name: "example.com/me", exact: true });
  await expect(site).toHaveAttribute("href", "https://example.com/me");
  await expect(site).toHaveAttribute("target", "_blank");
  await expect(main.locator("article").filter({ hasText: "純文字貼文" })).toBeVisible();

  // 媒體分頁：只有附圖的貼文
  await main.getByRole("link", { name: "媒體", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/${handle}/media$`));
  const media = page.locator("main").filter({ visible: true });
  await expect(media.getByRole("link", { name: "媒體", exact: true })).toHaveAttribute("aria-current", "page");
  // 縮圖格狀：每張圖一格，點了開啟所屬的貼文
  const grid = media.getByRole("list", { name: "媒體" });
  await expect(grid.getByRole("listitem")).toHaveCount(1);
  await expect.poll(() => grid.locator("img").evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0)).toBe(true);
  await grid.getByRole("link", { name: "圖片 1，開啟貼文" }).click();
  await expect(page).toHaveURL(/\/status\/\d+$/);
  await expect(page.locator("article").filter({ hasText: "有圖的貼文", visible: true })).toBeVisible();

  // 移除封面
  await page.goto("/settings");
  await region.getByRole("button", { name: "移除封面" }).click();
  await expect(region.getByRole("status").filter({ hasText: "已移除封面" })).toBeVisible();
  await expect(region.locator('img[src*="/banners/"]')).toHaveCount(0);
  // 封面檔隨後刪除
  await expect.poll(() => page.request.get(bannerSrc!).then((r) => r.status()), { timeout: 10_000 }).toBe(404);
});
