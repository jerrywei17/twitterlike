import { expect, test } from "./test";

import { signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

// A 建立列表、從 B 的個人頁把 B 加入；列表頁顯示 B 的貼文；成員頁可移除；私人列表別人看不到；刪除列表。
test("列表", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const anon = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "lista");
  const userB = await signUp(b, testInfo, "listb");

  const text = `列表測試貼文 ${Date.now()}`;
  await b.getByLabel("貼文內容").fill(text);
  await b.getByRole("button", { name: "發佈" }).click();
  await expect(visible(b.locator("article").filter({ hasText: text }))).toHaveCount(1);

  // A 建立列表
  await a.goto("/lists");
  await expect(visible(a.getByText("還沒有列表。", { exact: false }))).toBeVisible();
  await visible(a.getByRole("button", { name: "建立列表" })).click();
  const form = a.getByRole("dialog", { name: "建立列表" });
  await form.getByLabel("名稱").fill("我的朋友");
  await form.getByLabel("說明").fill("一起看");
  await form.getByRole("button", { name: "建立" }).click();
  await expect(a).toHaveURL(/\/lists\/\d+$/);
  const listUrl = a.url();
  const main = visible(a.locator("main"));
  await expect(main.getByRole("heading", { name: "我的朋友" })).toBeVisible();
  await expect(main.getByText("列表成員的貼文會出現在這裡。")).toBeVisible();

  // 從 B 的個人頁加入
  await a.goto(`/${userB.handle}`);
  await visible(a.getByRole("button", { name: `@${userB.handle} 的更多選項` })).click();
  await a.getByRole("menuitem", { name: "加入或移除列表" }).click();
  const dialog = a.getByRole("dialog", { name: `將 @${userB.handle} 加入列表` });
  const box = dialog.getByRole("checkbox", { name: /我的朋友/ });
  await box.check();
  await expect(box).toBeChecked();
  await expect(dialog.getByText("1 人")).toBeVisible();
  await a.keyboard.press("Escape");

  // 列表頁：B 的貼文
  await a.goto(listUrl);
  await expect(visible(a.locator("article").filter({ hasText: text }))).toHaveCount(1);
  await expect(visible(a.locator("main")).getByRole("link", { name: /1 位成員/ })).toBeVisible();

  // 即時更新：A 開著列表頁時 B 發文 → 出現「顯示 1 則新貼文」，按下後顯示
  const live = `列表即時貼文 ${Date.now()}`;
  await b.getByLabel("貼文內容").fill(live);
  await b.getByRole("button", { name: "發佈" }).click();
  await expect(visible(b.locator("article").filter({ hasText: live }))).toHaveCount(1);
  const showNew = visible(a.getByRole("button", { name: /顯示 \d+\+? 則新貼文/ }));
  await expect(showNew).toHaveText(/顯示 1 則新貼文/, { timeout: 15_000 });
  await showNew.click();
  await expect(visible(a.locator("article").filter({ hasText: live }))).toHaveCount(1);
  await expect(showNew).toHaveCount(0);

  // 公開列表：未登入也看得到
  await anon.goto(listUrl);
  await expect(visible(anon.locator("article").filter({ hasText: text }))).toHaveCount(1);

  // B 從 A 的個人頁進入 A 的列表
  await b.goto(`/${userA.handle}`);
  await visible(b.locator("main").getByRole("link", { name: "列表", exact: true })).click();
  await expect(b).toHaveURL(new RegExp(`/${userA.handle}/lists$`));
  await expect(visible(b.getByRole("heading", { name: `@${userA.handle} 的列表` }))).toBeVisible();
  await visible(b.locator("main").getByRole("link", { name: /我的朋友/ })).click();
  await expect(b).toHaveURL(listUrl);

  // 改成私人：別人看不到
  await visible(a.getByRole("button", { name: "編輯列表" })).click();
  const edit = a.getByRole("dialog", { name: "編輯列表" });
  await edit.getByLabel("設為私人列表").check();
  await edit.getByRole("button", { name: "儲存" }).click();
  await expect(visible(a.locator("main")).getByLabel("私人列表")).toBeVisible();
  await anon.reload();
  await expect(visible(anon.getByText("找不到這個列表。"))).toBeVisible();
  // A 的列表頁：B 看不到私人列表，A 自己看得到
  await b.goto(`/${userA.handle}/lists`);
  await expect(visible(b.getByText(`@${userA.handle} 還沒有公開的列表。`))).toBeVisible();
  await a.goto(`/${userA.handle}/lists`);
  await expect(visible(a.getByRole("heading", { name: "你的列表" }))).toBeVisible();
  await expect(visible(a.locator("main").getByRole("link", { name: /我的朋友/ })).getByLabel("私人列表")).toBeVisible();
  await a.goto(listUrl);

  // 成員頁：移除 B
  await visible(a.locator("main"))
    .getByRole("link", { name: /1 位成員/ })
    .click();
  await expect(a).toHaveURL(/\/members$/);
  await visible(a.getByRole("button", { name: `從列表移除 @${userB.handle}` })).click();
  await expect(visible(a.getByText("還沒有成員。", { exact: false }))).toBeVisible();

  // 刪除列表
  await visible(a.getByRole("button", { name: "刪除列表" })).click();
  await a.getByRole("dialog", { name: "要刪除列表嗎？" }).getByRole("button", { name: "刪除" }).click();
  await expect(a).toHaveURL(/\/lists$/);
  await expect(visible(a.getByText("還沒有列表。", { exact: false }))).toBeVisible();
});
