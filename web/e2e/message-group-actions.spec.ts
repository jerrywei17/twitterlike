import { expect, test, type Page } from "./test";

import { signUp } from "./helpers";

async function follow(page: Page, handle: string) {
  await page.goto(`/${handle}`);
  await page.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(page.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
}

async function pick(page: Page, handle: string) {
  await page.getByLabel("搜尋使用者").filter({ visible: true }).fill(handle);
  await page
    .getByRole("list", { name: "搜尋結果" })
    .filter({ visible: true })
    .getByRole("button", { name: new RegExp(`@${handle}`) })
    .click();
}

async function send(page: Page, text: string) {
  await page.getByLabel("訊息內容").filter({ visible: true }).fill(text);
  await page.getByLabel("訊息內容").filter({ visible: true }).press("Enter");
}

async function openMenu(page: Page, thread: ReturnType<Page["getByRole"]>, text: string) {
  const item = thread.getByRole("listitem").filter({ hasText: text });
  await item.hover();
  await item.getByRole("button", { name: "訊息選項" }).click();
}

// 群組第 2 階段：正在輸入、收回（所有成員）、刪除單則（只對自己）、檢舉別人的訊息、
// 封鎖成員後他的訊息摺疊（點擊展開）、刪除對話（仍是成員，有新訊息時重新出現）。
test("私訊群組：收回、刪除、正在輸入、檢舉、封鎖", async ({ browser }, testInfo) => {
  test.setTimeout(180_000);
  const pages = await Promise.all([0, 1, 2].map(async () => (await browser.newContext()).newPage()));
  const [a, b, c] = pages as [Page, Page, Page];
  const userA = await signUp(a, testInfo, "gxa");
  const userB = await signUp(b, testInfo, "gxb");
  const userC = await signUp(c, testInfo, "gxc");
  await follow(b, userA.handle);
  await follow(c, userA.handle);

  await a.goto("/messages/new");
  await a.getByLabel("群組名稱（選填）").fill("讀書會");
  await pick(a, userB.handle);
  await pick(a, userC.handle);
  await a.getByRole("button", { name: "建立群組" }).click();
  await expect(a).toHaveURL(/\/messages\/g\/\d+$/);
  const groupUrl = a.url();
  const aThread = a.getByRole("list", { name: "讀書會 的訊息" }).filter({ visible: true });
  await expect(aThread.getByText("你建立了群組")).toBeVisible();

  await b.goto(groupUrl);
  const bThread = b.getByRole("list", { name: "讀書會 的訊息" }).filter({ visible: true });
  await c.goto(groupUrl);
  const cThread = c.getByRole("list", { name: "讀書會 的訊息" }).filter({ visible: true });
  await expect(cThread.getByText(/建立了群組$/)).toBeVisible();

  // 正在輸入：B 輸入時 A 看到名字，清空後消失
  const typing = a.getByRole("status").filter({ hasText: "正在輸入" });
  await b.getByLabel("訊息內容").fill("我想想");
  await expect(typing).toHaveText(/ 正在輸入…$/, { timeout: 15_000 });
  await b.getByLabel("訊息內容").fill("");
  await expect(typing).toHaveCount(0, { timeout: 15_000 });

  // B 傳兩則，收回其中一則：所有人看到「已收回」
  // 送出期間接著輸入下一則：前一則送出成功後輸入框保留下一則
  await send(b, "打錯字的訊息");
  const bInput = b.getByLabel("訊息內容").filter({ visible: true });
  await bInput.fill("第三章大家讀完了嗎");
  await expect(bThread.getByText("打錯字的訊息", { exact: true })).toBeVisible();
  await expect(bInput).toHaveValue("第三章大家讀完了嗎");
  await bInput.press("Enter");
  await expect(bThread.getByText("第三章大家讀完了嗎", { exact: true })).toBeVisible();
  await expect(bInput).toHaveValue("");
  await expect(cThread.getByText("打錯字的訊息", { exact: true })).toBeVisible({ timeout: 15_000 });
  await openMenu(b, bThread, "打錯字的訊息");
  await b.getByRole("menuitem", { name: "收回" }).click();
  const unsendDialog = b.getByRole("dialog", { name: "要收回這則訊息嗎？" });
  await expect(unsendDialog).toContainText("所有成員");
  await unsendDialog.getByRole("button", { name: "收回" }).click();
  await expect(bThread.getByText("你收回了一則訊息")).toBeVisible();
  await expect(aThread.getByText("這則訊息已收回")).toBeVisible({ timeout: 15_000 });
  await expect(cThread.getByText("這則訊息已收回")).toBeVisible({ timeout: 15_000 });
  await expect(cThread.getByText("打錯字的訊息", { exact: true })).toHaveCount(0);

  // 別人的訊息不能收回；C 檢舉 B 的訊息
  await openMenu(c, cThread, "第三章大家讀完了嗎");
  await expect(c.getByRole("menuitem", { name: "收回" })).toHaveCount(0);
  await c.getByRole("menuitem", { name: "檢舉訊息" }).click();
  const report = c.getByRole("dialog", { name: "檢舉訊息" });
  await report.getByRole("radio", { name: /垃圾訊息/ }).check();
  await report.getByRole("button", { name: "送出檢舉" }).click();
  const thanks = c.getByRole("dialog", { name: "已收到你的檢舉" });
  await expect(thanks).toContainText("退出群組");
  await thanks.getByRole("button", { name: "關閉" }).click();

  // C 刪除一則（只對自己）：A 仍看得到
  await openMenu(c, cThread, "第三章大家讀完了嗎");
  await c.getByRole("menuitem", { name: "刪除（只對你）" }).click();
  await c.getByRole("dialog", { name: "要刪除這則訊息嗎？" }).getByRole("button", { name: "刪除" }).click();
  await expect(cThread.getByText("第三章大家讀完了嗎", { exact: true })).toHaveCount(0);
  await expect(aThread.getByText("第三章大家讀完了嗎", { exact: true })).toBeVisible();

  // A 封鎖 B：B 仍在群組，B 的訊息摺疊，點擊後展開；列表的摘要也不顯示內容
  await a.goto(`/${userB.handle}`);
  await a.getByRole("button", { name: `@${userB.handle} 的更多選項` }).click();
  await a.getByRole("menuitem", { name: `封鎖 @${userB.handle}` }).click();
  const blockDialog = a.getByRole("dialog", { name: `要封鎖 @${userB.handle} 嗎？` });
  await blockDialog.getByRole("button", { name: "封鎖", exact: true }).click();
  await expect(blockDialog).toBeHidden();
  await a.goto("/messages");
  const aRow = a.getByRole("link", { name: /^群組「讀書會」的對話/ }).filter({ visible: true });
  await expect(aRow).toContainText("已封鎖的使用者的訊息");
  await aRow.click();
  const folded = aThread.getByRole("button", { name: /已封鎖的使用者的訊息/ });
  await expect(folded).toBeVisible();
  await expect(aThread.getByText("第三章大家讀完了嗎", { exact: true })).toHaveCount(0);
  await folded.click();
  await expect(aThread.getByText("第三章大家讀完了嗎", { exact: true })).toBeVisible();

  // A 刪除對話：回到列表，群組不見；C 傳新訊息後重新出現，只看得到新的
  await a.getByRole("button", { name: "對話選項" }).filter({ visible: true }).click();
  await a.getByRole("menuitem", { name: "刪除對話" }).click();
  await a.getByRole("dialog", { name: "要刪除對話嗎？" }).getByRole("button", { name: "刪除" }).click();
  await expect(a).toHaveURL(/\/messages$/);
  await expect(aRow).toHaveCount(0);
  await send(c, "我讀完了");
  await expect(aRow).toContainText("我讀完了", { timeout: 15_000 });
  await aRow.click();
  await expect(aThread.getByText("我讀完了", { exact: true })).toBeVisible();
  await expect(aThread.getByRole("button", { name: /已封鎖的使用者的訊息/ })).toHaveCount(0);
  await expect(aThread.getByText("你建立了群組")).toHaveCount(0);
});
