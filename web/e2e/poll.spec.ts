import { expect, test } from "./test";

import { signUp } from "./helpers";

// A 發一則投票：A 看得到結果但不能投；B 投票後看到比例；重新整理後保留，不能再投。
test("投票", async ({ browser }, testInfo) => {
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const { handle } = await signUp(a, testInfo, "poll");
  await signUp(b, testInfo, "pollb");

  const question = `你喜歡貓還是狗？ ${Date.now()}`;
  const composer = a.locator("form").filter({ has: a.getByLabel("貼文內容") });
  await composer.getByLabel("貼文內容").fill(question);
  await composer.getByRole("button", { name: "加入投票" }).click();
  const editor = composer.getByRole("group", { name: "投票" });
  // 投票與媒體不能同時附加
  await expect(composer.getByRole("button", { name: "加入圖片或影片" })).toBeDisabled();
  // 選項還沒填完不能發佈
  await expect(composer.getByRole("button", { name: "發佈" })).toBeDisabled();
  await editor.getByLabel("選項 1", { exact: true }).fill("貓");
  await editor.getByLabel("選項 2", { exact: true }).fill("狗");
  await editor.getByRole("button", { name: "新增選項" }).click();
  await editor.getByLabel("選項 3", { exact: true }).fill("都喜歡");
  await editor.getByLabel("投票期間").selectOption({ label: "1 小時" });
  await composer.getByRole("button", { name: "發佈" }).click();
  await expect(editor).toBeHidden();

  const mine = a.locator("article").filter({ hasText: question, visible: true });
  const minePoll = mine.getByRole("group", { name: "投票" });
  await expect(minePoll).toContainText("0 票 · 剩下 1 小時");
  // 作者不能投票：沒有選項按鈕
  await expect(minePoll.getByRole("button")).toHaveCount(0);

  // B 投「狗」
  await b.goto(`/${handle}`);
  const card = b.locator("article").filter({ hasText: question, visible: true });
  const poll = card.getByRole("group", { name: "投票" });
  await expect(poll.getByRole("button")).toHaveCount(3);
  await poll.getByRole("button", { name: "狗", exact: true }).click();
  await expect(poll.getByLabel("狗：100%")).toBeVisible();
  await expect(poll.getByLabel("貓：0%")).toBeVisible();
  await expect(poll.getByLabel("你的選擇")).toBeVisible();
  await expect(poll).toContainText("1 票");

  // 重新整理：保留，不能再投
  await b.reload();
  const again = b.locator("article").filter({ hasText: question, visible: true }).getByRole("group", { name: "投票" });
  await expect(again.getByLabel("狗：100%")).toBeVisible();
  await expect(again.getByRole("button")).toHaveCount(0);

  // A 重新整理後看到 B 的票
  await a.reload();
  await expect(a.locator("article").filter({ hasText: question, visible: true }).getByLabel("狗：100%")).toBeVisible();

  // C 開著頁面直到結束時間：投票按鈕消失、顯示已結束（不用重新整理；時鐘快轉，伺服器端仍未結束）
  const c = await (await browser.newContext()).newPage();
  await signUp(c, testInfo, "pollc");
  await c.clock.install();
  await c.goto(`/${handle}`);
  const open = c.locator("article").filter({ hasText: question, visible: true }).getByRole("group", { name: "投票" });
  await expect(open.getByRole("button")).toHaveCount(3);
  await expect(open).toContainText("1 票 · 剩下");
  await c.clock.fastForward("01:01:00");
  await expect(open.getByRole("button")).toHaveCount(0);
  await expect(open).toContainText("1 票 · 已結束");
});

// 同一則投票出現在多張卡片：在其中一張投票後，其他卡片（引用的摘要）不重新整理也跟著更新。
test("投票結果同步到同一則貼文的其他卡片", async ({ browser }, testInfo) => {
  test.setTimeout(60_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "psa");
  await signUp(b, testInfo, "psb");

  // A 發投票
  const question = `同步投票 ${Date.now()}`;
  const composer = a.locator("form").filter({ has: a.getByLabel("貼文內容") });
  await composer.getByLabel("貼文內容").fill(question);
  await composer.getByRole("button", { name: "加入投票" }).click();
  const editor = composer.getByRole("group", { name: "投票" });
  await editor.getByLabel("選項 1", { exact: true }).fill("是");
  await editor.getByLabel("選項 2", { exact: true }).fill("否");
  await composer.getByRole("button", { name: "發佈" }).click();
  await expect(editor).toBeHidden();
  const mine = a.locator("article").filter({ hasText: question, visible: true });
  await mine.getByText(question).click();
  await expect(a).toHaveURL(/\/status\/\d+$/);
  const statusUrl = a.url();

  // B 追蹤 A，並引用這則投票
  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
  await b.goto(statusUrl);
  await b.getByRole("button", { name: "轉推或引用" }).click();
  await b.getByRole("menuitem", { name: "引用" }).click();
  const dialog = b.getByRole("dialog", { name: "引用貼文" });
  const comment = `我的引用 ${Date.now()}`;
  await dialog.getByLabel("引用內容").fill(comment);
  await dialog.getByRole("button", { name: "發佈" }).click();
  await expect(b.getByRole("dialog", { name: "已發佈" })).toBeVisible();

  // B 的首頁：投票卡片與引用卡片都在
  await b.goto("/home");
  const pollCard = b
    .locator("article")
    .filter({ hasText: question, hasNot: b.getByText(comment) })
    .filter({ visible: true });
  const quoteSummary = b
    .locator("article")
    .filter({ hasText: comment, visible: true })
    .getByRole("group", { name: /引用的貼文/ });
  await expect(quoteSummary).toContainText("投票 · 0 票");
  await pollCard.getByRole("group", { name: "投票" }).getByRole("button", { name: "是", exact: true }).click();
  await expect(pollCard.getByLabel("是：100%")).toBeVisible();
  // 不重新整理：引用卡片的摘要也更新
  await expect(quoteSummary).toContainText("投票 · 1 票");
});
