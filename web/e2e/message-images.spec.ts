import { expect, test } from "./test";

import { png, signUp } from "./helpers";

// 私訊圖片：A 只傳一張圖片（附替代文字）；圖片網址是簽章網址，沒有簽章讀不到；B 的對話列表顯示「傳送了圖片」，打開對話看得到圖片。
test("私訊圖片", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "mia");
  const userB = await signUp(b, testInfo, "mib");

  // B 追蹤 A：A 才能傳
  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();

  await a.goto(`/messages/${userB.handle}`);
  const send = a.getByRole("button", { name: "傳送" });
  await expect(send).toBeDisabled();
  // 只能選圖片
  await expect(a.getByLabel("選擇圖片", { exact: true })).toHaveAttribute("accept", /image\/png/);
  await expect(a.getByLabel("選擇圖片", { exact: true })).not.toHaveAttribute("accept", /video/);
  await a.getByLabel("選擇圖片", { exact: true }).setInputFiles({ name: "cat.png", mimeType: "image/png", buffer: png(640, 480) });
  await a.getByRole("button", { name: "編輯第 1 張圖片的替代文字" }).click();
  await a.getByRole("textbox", { name: "替代文字" }).fill("一隻橘貓");
  await a.getByRole("button", { name: "儲存" }).click();
  // 沒有文字也能傳
  await expect(send).toBeEnabled();
  await send.click();

  const aThread = a.getByRole("list", { name: /的訊息$/ });
  const img = aThread.getByRole("img", { name: "一隻橘貓" });
  await expect(img).toBeVisible();
  await expect(a.getByRole("list", { name: "已加入的媒體" })).toHaveCount(0); // 送出後清空
  const src = (await img.getAttribute("src"))!;
  expect(src).toMatch(/\/dm\/\d+\.jpg\?.*X-Amz-Signature=/);
  expect((await a.request.get(src)).status()).toBe(200);
  expect((await a.request.get(src.split("?")[0]!)).status()).toBe(403);

  // B：列表顯示「傳送了圖片」，對話中看得到圖片（已載入）
  await b.goto("/messages");
  const row = b.getByRole("link", { name: new RegExp(`@${userA.handle}）的對話`) });
  await expect(row).toContainText("傳送了圖片");
  await row.click();
  const bImg = b.getByRole("list", { name: /的訊息$/ }).getByRole("img", { name: "一隻橘貓" });
  await expect(bImg).toBeVisible();
  await expect.poll(() => bImg.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth)).toBe(640);
});
