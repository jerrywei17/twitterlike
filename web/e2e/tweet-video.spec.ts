import { readFileSync } from "node:fs";
import path from "node:path";

import { expect, test } from "./test";

import { png, signUp } from "./helpers";

const fixture = (name: string, mimeType: string) => ({ name, mimeType, buffer: readFileSync(path.join(__dirname, "fixtures", name)) });
const SOLO = "影片或 GIF 一則貼文只能附加一個，且不能和圖片一起。";

// Playwright 內建的 Chromium 沒有 H.264 解碼器：只驗證元素、屬性與檔案確實可取得，不驗證播放。
test("貼文附加影片與 GIF：轉檔、只能單獨一個、顯示、刪除後檔案移除", async ({ page, request }, testInfo) => {
  test.setTimeout(120_000);
  const { handle } = await signUp(page, testInfo, "vid");
  const composer = page.locator("form").filter({ has: page.getByLabel("貼文內容") });
  const picker = composer.getByLabel("選擇圖片或影片");
  const list = composer.getByRole("list", { name: "已加入的媒體" });

  // 影片不能和圖片一起
  await picker.setInputFiles([fixture("clip.mp4", "video/mp4"), { name: "a.png", mimeType: "image/png", buffer: png(64, 64) }]);
  await expect(composer.getByText(SOLO)).toBeVisible();
  await expect(list).toBeHidden();

  // 影片：上傳、服務端轉檔，完成後可編輯說明
  await picker.setInputFiles(fixture("clip.mp4", "video/mp4"));
  await expect(composer.getByText(SOLO)).toBeHidden();
  await expect(composer.getByRole("button", { name: "編輯影片的替代文字" })).toBeVisible({ timeout: 60_000 });
  await expect(composer.getByRole("button", { name: "加入圖片或影片" })).toBeDisabled();
  await composer.getByLabel("貼文內容").fill("測試影片");
  await composer.getByRole("button", { name: "發佈" }).click();
  await expect(list).toBeHidden();

  const card = page.locator("article").filter({ hasText: "測試影片", visible: true }).first();
  const video = card.locator("video");
  await expect(video).toHaveAttribute("src", /\/videos\/\d+\.mp4$/);
  await expect(video).toHaveAttribute("poster", /\/videos\/\d+\.jpg$/);
  await expect(video).toHaveAttribute("controls", "");
  await expect(video).toHaveAttribute("aria-label", "影片");
  const src = (await video.getAttribute("src"))!;
  const res = await request.get(src);
  expect(res.status()).toBe(200);
  expect(res.headers()["content-type"]).toBe("video/mp4");
  expect((await request.get((await video.getAttribute("poster"))!)).headers()["content-type"]).toBe("image/jpeg");

  // 點影片不會跳到單則貼文頁
  const url = page.url();
  await video.click();
  await expect(page).toHaveURL(url);

  // GIF：附加說明，顯示為無聲循環、沒有播放控制，附暫停／播放按鈕
  await picker.setInputFiles(fixture("anim.gif", "image/gif"));
  await composer.getByRole("button", { name: "編輯GIF的替代文字" }).click({ timeout: 60_000 });
  const dialog = page.getByRole("dialog", { name: "GIF說明（替代文字）" });
  await dialog.getByLabel("替代文字").fill("跳動的測試圖案");
  await dialog.getByRole("button", { name: "儲存" }).click();
  // 有 GIF 時不能再加
  await picker.setInputFiles({ name: "b.png", mimeType: "image/png", buffer: png(64, 64) });
  await expect(composer.getByText(SOLO)).toBeVisible();
  await composer.getByRole("button", { name: "發佈" }).click();
  await expect(list).toBeHidden();

  const gif = page.locator("video[aria-label='跳動的測試圖案']").filter({ visible: true }).first();
  await expect(gif).toHaveAttribute("loop", "");
  await expect(gif).not.toHaveAttribute("controls", /.*/);
  expect(await gif.evaluate((v: HTMLVideoElement) => v.muted)).toBe(true);
  await expect(
    page
      .locator("article")
      .filter({ has: gif })
      .getByRole("button", { name: /^(暫停|播放) GIF$/ }),
  ).toBeVisible();

  // 個人頁「媒體」分頁：影片與 GIF 各一格，顯示封面與標籤（影片附長度）
  await page.goto(`/${handle}/media`);
  const grid = page.locator("main").filter({ visible: true }).getByRole("list", { name: "媒體" });
  await expect(grid.getByRole("listitem")).toHaveCount(2);
  await expect(grid.getByRole("link", { name: "GIF：跳動的測試圖案" })).toContainText("GIF");
  await expect(grid.getByRole("link", { name: "影片 1，開啟貼文" })).toContainText(/^\d+:\d{2}$/);
  for (const img of await grid.locator("img").all()) {
    await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0)).toBe(true);
  }
  await page.goto("/home");

  // 刪除影片貼文：MP4 也從物件儲存移除（media 服務處理 TweetDeleted，非同步）
  await card.getByRole("button", { name: "更多" }).click();
  await page.getByRole("menuitem", { name: "刪除" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "刪除" }).click();
  await expect.poll(async () => (await request.get(src)).status(), { timeout: 20_000 }).not.toBe(200);
});
