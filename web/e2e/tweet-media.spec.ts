import { expect, test } from "./test";

import { png, signUp } from "./helpers";

const file = (name: string, w: number, h: number) => ({ name, mimeType: "image/png", buffer: png(w, h) });

test("貼文附加圖片：上傳、替代文字、只有圖片也能發、檢視大圖、刪除後圖片移除", async ({ page, request }, testInfo) => {
  await signUp(page, testInfo, "img");
  const composer = page.locator("form").filter({ has: page.getByLabel("貼文內容") });
  const post = composer.getByRole("button", { name: "發佈" });
  await expect(post).toBeDisabled();

  // 不支援的檔案
  await composer.getByLabel("選擇圖片").setInputFiles({ name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("hi") });
  await expect(composer.getByText("不支援這個檔案")).toBeVisible();

  // 選 5 張：只加入 4 張並提示
  await composer
    .getByLabel("選擇圖片")
    .setInputFiles([
      file("a.png", 640, 360),
      file("b.png", 300, 400),
      file("c.png", 200, 200),
      file("d.png", 200, 200),
      file("e.png", 200, 200),
    ]);
  await expect(composer.getByText("每則貼文最多 4 張圖片。")).toBeVisible();
  const list = composer.getByRole("list", { name: "已加入的媒體" });
  await expect(list.getByRole("listitem")).toHaveCount(4);
  await expect(composer.getByRole("button", { name: "加入圖片" })).toBeDisabled();

  // 移除後兩張，上傳完成後才能發文
  await composer.getByRole("button", { name: "移除第 4 張圖片" }).click();
  await composer.getByRole("button", { name: "移除第 3 張圖片" }).click();
  await expect(list.getByRole("listitem")).toHaveCount(2);
  await expect(post).toBeEnabled({ timeout: 15_000 });

  // 替代文字
  await composer.getByRole("button", { name: "編輯第 1 張圖片的替代文字" }).click();
  const dialog = page.getByRole("dialog", { name: "圖片說明（替代文字）" });
  await dialog.getByLabel("替代文字").fill("一張漸層測試圖");
  await dialog.getByRole("button", { name: "儲存" }).click();
  await expect(dialog).toBeHidden();
  await expect(composer.getByRole("button", { name: "編輯第 1 張圖片的替代文字" })).toHaveText("已加入說明");

  // 只有圖片、沒有文字
  await post.click();
  await expect(list).toBeHidden();
  const card = page
    .locator("article")
    .filter({ has: page.getByRole("img", { name: "一張漸層測試圖" }), visible: true })
    .first();
  await expect(card).toBeVisible();
  const first = card.getByRole("img", { name: "一張漸層測試圖" });
  const second = card.getByRole("img", { name: "圖片 2" });
  await expect(second).toBeVisible();
  // 圖片確實從物件儲存載入，且是處理後的尺寸
  await expect.poll(() => first.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(640);
  expect(await second.evaluate((img: HTMLImageElement) => [img.naturalWidth, img.naturalHeight])).toEqual([300, 400]);
  const src = (await first.getAttribute("src"))!;
  expect(src).toContain("/images/");

  // 單則貼文頁：檢視大圖、切換
  await card
    .getByRole("link")
    .filter({ has: page.locator("time") })
    .click();
  await page.waitForURL(/\/status\//);
  const detail = page.getByRole("article", { name: /的貼文$/ });
  await detail
    .getByRole("button")
    .filter({ has: page.getByRole("img", { name: "圖片 2" }) })
    .click();
  const viewer = page.getByRole("dialog", { name: "圖片 2 / 2" });
  await expect(viewer).toBeVisible();
  await viewer.getByRole("button", { name: "下一張" }).click();
  const viewer1 = page.getByRole("dialog", { name: "圖片 1 / 2" });
  await expect(viewer1.getByText("一張漸層測試圖")).toBeVisible(); // 替代文字顯示在大圖下方
  await page.keyboard.press("Escape");
  await expect(viewer1).toBeHidden();

  // 刪除貼文：圖片也從物件儲存移除（media 服務處理 TweetDeleted，非同步）
  await detail.getByRole("button", { name: "更多" }).click();
  await page.getByRole("menuitem", { name: "刪除" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "刪除" }).click();
  await expect.poll(async () => (await request.get(src)).status(), { timeout: 20_000 }).not.toBe(200);
});
