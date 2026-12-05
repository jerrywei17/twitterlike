import { expect, test } from "./test";

import { png, signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });
const file = (name: string, w: number, h: number) => ({ name, mimeType: "image/png", buffer: png(w, h) });

// A 發一則兩張圖片、提及 B 的貼文。編輯：移除第 2 張、加入新圖片並加上說明、拿掉提及；
// 卡片立即更新，編輯紀錄的原始版本仍是原本的圖片；B 的提及通知被撤回。只改說明不算一次編輯。
test("編輯貼文的媒體與提及", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "ema");
  const userB = await signUp(b, testInfo, "emb");

  const text = `編輯媒體 ${Date.now()}`;
  const composer = a.locator("form").filter({ has: a.getByLabel("貼文內容") });
  await composer.getByLabel("貼文內容").fill(`${text} @${userB.handle}`);
  await composer.getByLabel("選擇圖片").setInputFiles([file("a.png", 320, 200), file("b.png", 200, 320)]);
  await composer.getByRole("button", { name: "編輯第 1 張圖片的替代文字" }).click();
  let alt = a.getByRole("dialog", { name: "圖片說明（替代文字）" });
  await alt.getByLabel("替代文字").fill("橫的");
  await alt.getByRole("button", { name: "儲存" }).click();
  await composer.getByRole("button", { name: "發佈" }).click({ timeout: 15_000 });
  const card = visible(a.locator("article").filter({ hasText: text }));
  await expect(card.getByRole("img", { name: "橫的" })).toBeVisible();
  await expect(card.getByRole("img", { name: "圖片 2" })).toBeVisible();

  // B 收到提及通知
  await expect(async () => {
    await b.goto("/notifications");
    await expect(visible(b.locator("main")).getByText(text)).toHaveCount(1, { timeout: 2_000 });
  }).toPass({ timeout: 20_000 });

  // 編輯：移除第 2 張、加入新的一張並加上說明、拿掉提及
  await card.getByRole("button", { name: "更多" }).click();
  await a.getByRole("menuitem", { name: "編輯" }).click();
  const dialog = a.getByRole("dialog", { name: "編輯貼文" });
  const list = dialog.getByRole("list", { name: "已加入的媒體" });
  await expect(list.getByRole("listitem")).toHaveCount(2);
  await dialog.getByRole("button", { name: "移除第 2 張圖片" }).click();
  await expect(dialog.getByRole("button", { name: "儲存" })).toBeEnabled();
  await dialog.getByLabel("選擇圖片").setInputFiles(file("c.png", 240, 240));
  await expect(list.getByRole("listitem")).toHaveCount(2);
  await dialog.getByRole("button", { name: "編輯第 2 張圖片的替代文字" }).click({ timeout: 15_000 });
  alt = a.getByRole("dialog", { name: "圖片說明（替代文字）" });
  await alt.getByLabel("替代文字").fill("新的正方形");
  await alt.getByRole("button", { name: "儲存" }).click();
  await dialog.getByLabel("編輯貼文內容").fill(text);
  await dialog.getByRole("button", { name: "儲存" }).click();
  await expect(dialog).toBeHidden();

  const edited = visible(a.locator("article").filter({ hasText: text }));
  await expect(edited.getByRole("img", { name: "新的正方形" })).toBeVisible();
  await expect(edited.getByRole("img", { name: "橫的" })).toBeVisible();
  await expect(edited.getByRole("img", { name: "圖片 2" })).toHaveCount(0);

  // 編輯紀錄：原始版本仍是原本的兩張
  await edited.getByRole("button", { name: "已編輯" }).click();
  const history = a.getByRole("dialog", { name: "編輯紀錄" });
  const versions = history.getByRole("list", { name: "貼文版本" }).getByRole("listitem");
  await expect(versions).toHaveCount(2);
  await expect(versions.nth(0).getByRole("img", { name: "新的正方形" })).toBeVisible();
  await expect(versions.nth(1).getByRole("img", { name: "圖片 2" })).toBeVisible();
  await expect(versions.nth(1)).toContainText(`@${userB.handle}`);
  await a.keyboard.press("Escape");

  // 只改說明：不算一次編輯
  await edited.getByRole("button", { name: "更多" }).click();
  await a.getByRole("menuitem", { name: "編輯" }).click();
  await expect(dialog.getByText("還可以編輯 4 次")).toBeVisible();
  await dialog.getByRole("button", { name: "編輯第 1 張圖片的替代文字" }).click();
  alt = a.getByRole("dialog", { name: "圖片說明（替代文字）" });
  await alt.getByLabel("替代文字").fill("橫的長方形");
  await alt.getByRole("button", { name: "儲存" }).click();
  await dialog.getByRole("button", { name: "儲存" }).click();
  await expect(dialog).toBeHidden();
  await expect(edited.getByRole("img", { name: "橫的長方形" })).toBeVisible();
  await a.reload();
  const reloaded = visible(a.locator("article").filter({ hasText: text }));
  await expect(reloaded.getByRole("img", { name: "橫的長方形" })).toBeVisible();
  await reloaded.getByRole("button", { name: "更多" }).click();
  await a.getByRole("menuitem", { name: "編輯" }).click();
  await expect(dialog.getByText("還可以編輯 4 次")).toBeVisible();
  await a.keyboard.press("Escape");

  // B 的提及通知已撤回
  await expect(async () => {
    await b.goto("/notifications");
    await expect(visible(b.locator("main")).getByLabel("載入中")).toHaveCount(0, { timeout: 5_000 });
    await expect(visible(b.locator("main")).getByText(text)).toHaveCount(0, { timeout: 2_000 });
  }).toPass({ timeout: 20_000 });
});
