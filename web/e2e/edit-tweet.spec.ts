import { expect, test } from "./test";

import { signUp } from "./helpers";

// A 發文後編輯：卡片立即換成新文字並標示「已編輯」，編輯紀錄列出兩個版本；B 看到的是新版本，選單沒有「編輯」。
test("編輯貼文", async ({ browser }, testInfo) => {
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const { handle } = await signUp(a, testInfo, "edit");
  await signUp(b, testInfo, "editb");

  const original = `原本的文字 ${Date.now()}`;
  const updated = `${original} 修改後 #edited`;
  await a.getByLabel("貼文內容").fill(original);
  await a.getByRole("button", { name: "發佈" }).click();
  const card = a.locator("article").filter({ hasText: original, visible: true });
  await expect(card).toBeVisible();

  await card.getByRole("button", { name: "更多" }).click();
  await a.getByRole("menuitem", { name: "編輯" }).click();
  const dialog = a.getByRole("dialog", { name: "編輯貼文" });
  await expect(dialog.getByText("還可以編輯 5 次")).toBeVisible();
  const box = dialog.getByLabel("編輯貼文內容");
  await expect(box).toHaveValue(original);
  // 沒有改變時不能儲存
  await expect(dialog.getByRole("button", { name: "儲存" })).toBeDisabled();
  await box.fill(updated);
  await dialog.getByRole("button", { name: "儲存" }).click();
  await expect(dialog).toBeHidden();

  const edited = a.locator("article").filter({ hasText: updated, visible: true });
  await expect(edited).toBeVisible();
  await expect(edited.getByRole("link", { name: "#edited" })).toBeVisible();
  await edited.getByRole("button", { name: "已編輯" }).click();
  const history = a.getByRole("dialog", { name: "編輯紀錄" });
  const versions = history.getByRole("list", { name: "貼文版本" }).getByRole("listitem");
  await expect(versions).toHaveCount(2);
  await expect(versions.nth(0)).toContainText("目前的版本");
  await expect(versions.nth(0)).toContainText(updated);
  await expect(versions.nth(1)).toContainText("原始版本");
  await expect(versions.nth(1)).toContainText(original);
  await a.keyboard.press("Escape");

  // 重新整理後仍是新版本；第二次編輯只剩 4 次
  await a.reload();
  const again = a.locator("article").filter({ hasText: updated, visible: true });
  await expect(again.getByRole("button", { name: "已編輯" })).toBeVisible();
  await again.getByRole("button", { name: "更多" }).click();
  await a.getByRole("menuitem", { name: "編輯" }).click();
  await expect(a.getByRole("dialog", { name: "編輯貼文" }).getByText("還可以編輯 4 次")).toBeVisible();
  await a.keyboard.press("Escape");

  // B 看到新版本；別人的貼文沒有「編輯」
  await b.goto(`/${handle}`);
  const other = b.locator("article").filter({ hasText: updated, visible: true });
  await expect(other.getByRole("button", { name: "已編輯" })).toBeVisible();
  await other.getByRole("button", { name: "更多" }).click();
  await expect(b.getByRole("menuitem", { name: "編輯" })).toHaveCount(0);
});
