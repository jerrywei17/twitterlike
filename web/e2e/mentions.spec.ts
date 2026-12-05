import { expect, test } from "./test";

import { signUp } from "./helpers";

// @提及在讀取時依 handle 目前的擁有者連結：B 改名後，舊 handle 不再是連結，新 handle 變成連結（後端快取最多約 30 秒）。
test("@提及：改名後依目前的 handle 連結", async ({ browser }, testInfo) => {
  test.setTimeout(120_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "menta");
  const { handle: oldHandle } = await signUp(b, testInfo, "mentb");
  const newHandle = `m_${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`.slice(0, 15);

  const text = `嗨 @${oldHandle} 和 @${newHandle}`;
  await a.getByLabel("貼文內容").fill(text);
  await a.getByRole("button", { name: "發佈" }).click();
  const card = a.locator("article").filter({ hasText: text, visible: true });
  await expect(card.getByRole("link", { name: `@${oldHandle}`, exact: true })).toHaveAttribute("href", `/${oldHandle}`);
  await expect(card.getByRole("link", { name: `@${newHandle}`, exact: true })).toHaveCount(0);

  // B 改成貼文中尚未有人使用的 handle
  await b.goto("/settings");
  await b.getByRole("textbox", { name: "使用者名稱" }).fill(newHandle);
  await expect(b.getByText("可以使用")).toBeVisible();
  await b.getByRole("button", { name: "變更" }).click();
  await expect(b.getByText("已更新。舊的個人檔案網址將無法使用。")).toBeVisible();

  await expect(async () => {
    await a.reload();
    const fresh = a.locator("article").filter({ hasText: text, visible: true });
    await expect(fresh.getByRole("link", { name: `@${newHandle}`, exact: true })).toHaveAttribute("href", `/${newHandle}`, {
      timeout: 2_000,
    });
    await expect(fresh.getByRole("link", { name: `@${oldHandle}`, exact: true })).toHaveCount(0);
  }).toPass({ timeout: 60_000, intervals: [3_000] });
});
