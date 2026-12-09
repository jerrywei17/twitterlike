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
  await page.getByLabel("訊息內容").fill(text);
  await page.getByLabel("訊息內容").press("Enter");
}

// 群組：A 建立（B、C），訊息與已讀即時更新；B（非管理員）加入 D，D 只看得到加入後的訊息；
// 不能加入不接受 A 訊息的人；A 改名、移除 D；C 退出。
test("私訊群組", async ({ browser }, testInfo) => {
  test.setTimeout(180_000);
  const pages = await Promise.all([0, 1, 2, 3, 4].map(async () => (await browser.newContext()).newPage()));
  const [a, b, c, d, e] = pages as [Page, Page, Page, Page, Page];
  const userA = await signUp(a, testInfo, "ga");
  const userB = await signUp(b, testInfo, "gb");
  const userC = await signUp(c, testInfo, "gc");
  const userD = await signUp(d, testInfo, "gd");
  const userE = await signUp(e, testInfo, "ge");
  await follow(b, userA.handle);
  await follow(c, userA.handle);
  await follow(d, userB.handle);

  // 建立：E 沒有追蹤 A，不能加入
  await a.goto("/messages");
  await a.getByRole("link", { name: "建立群組" }).filter({ visible: true }).click();
  await expect(a).toHaveURL(/\/messages\/new$/);
  await a.getByLabel("群組名稱（選填）").fill("週末爬山");
  await pick(a, userB.handle);
  await pick(a, userE.handle);
  await a.getByRole("button", { name: "建立群組" }).click();
  await expect(a.getByRole("alert").filter({ hasText: "只能加入你可以直接傳訊息的人" })).toBeVisible();
  await a.getByRole("list", { name: "已選取" }).getByRole("button", { name: /^移除/ }).nth(1).click();
  await pick(a, userC.handle);
  await a.getByRole("button", { name: "建立群組" }).click();
  await expect(a).toHaveURL(/\/messages\/g\/\d+$/);
  const groupUrl = a.url();
  const aThread = a.getByRole("list", { name: "週末爬山 的訊息" });
  await expect(aThread.getByText("你建立了群組")).toBeVisible();
  await send(a, "大家好");
  await expect(aThread.getByText("大家好", { exact: true })).toBeVisible();

  // B：列表中有群組、1 則未讀；進入後 A 即時看到 B 的已讀
  await b.goto("/messages");
  const bRow = b.getByRole("link", { name: "群組「週末爬山」的對話，1 則未讀" }).filter({ visible: true });
  await expect(bRow).toContainText("大家好");
  await bRow.click();
  const bThread = b.getByRole("list", { name: "週末爬山 的訊息" }).filter({ visible: true });
  await expect(bThread.getByText("大家好", { exact: true })).toBeVisible();
  await expect(aThread.getByRole("img", { name: /^已讀：/ })).toBeVisible({ timeout: 15_000 });

  // B 回覆：A、C 即時看到
  await send(b, "我可以");
  await expect(aThread.getByText("我可以", { exact: true })).toBeVisible({ timeout: 15_000 });
  await c.goto(groupUrl);
  const cThread = c.getByRole("list", { name: "週末爬山 的訊息" }).filter({ visible: true });
  await expect(cThread.getByText("我可以", { exact: true })).toBeVisible();

  // B 不是管理員：可以加人（D 追蹤 B），但沒有成員選單、不能改名
  await b.getByRole("link", { name: "群組資訊" }).filter({ visible: true }).click();
  await expect(b.getByText("只有管理員可以改名、移除成員。")).toBeVisible();
  await expect(b.getByRole("button", { name: /的選項$/ })).toHaveCount(0);
  await b.getByRole("button", { name: "新增成員" }).click();
  await pick(b, userD.handle);
  await b.getByRole("dialog", { name: "新增成員" }).getByRole("button", { name: "新增", exact: true }).click();
  await expect(b.getByRole("list", { name: "成員", exact: true }).getByRole("listitem")).toHaveCount(4);

  // D 只看得到加入之後的訊息
  await d.goto("/messages");
  await d
    .getByRole("link", { name: /^群組「週末爬山」的對話/ })
    .filter({ visible: true })
    .click();
  const dThread = d.getByRole("list", { name: "週末爬山 的訊息" }).filter({ visible: true });
  await expect(dThread.getByText(/新增了 你$/)).toBeVisible();
  await expect(dThread.getByText("大家好", { exact: true })).toHaveCount(0);

  // A 改名、移除 D
  await a.getByRole("link", { name: "群組資訊" }).filter({ visible: true }).click();
  await a.getByLabel("群組名稱", { exact: true }).fill("爬山小隊");
  await a.getByRole("button", { name: "儲存" }).click();
  await expect(a.getByLabel("群組名稱", { exact: true })).toHaveValue("爬山小隊");
  const dMember = a
    .getByRole("list", { name: "成員", exact: true })
    .getByRole("listitem")
    .filter({ hasText: `@${userD.handle}` });
  await dMember.getByRole("button", { name: /的選項$/ }).click();
  await a.getByRole("menuitem", { name: "從群組移除" }).click();
  await a
    .getByRole("dialog", { name: /移出群組嗎？$/ })
    .getByRole("button", { name: "移除" })
    .click();
  await expect(a.getByRole("list", { name: "成員", exact: true }).getByRole("listitem")).toHaveCount(3);
  await expect(
    c
      .getByRole("list", { name: "爬山小隊 的訊息" })
      .filter({ visible: true })
      .getByText(/將群組名稱改為「爬山小隊」/),
  ).toBeVisible({
    timeout: 15_000,
  });
  await d.goto("/messages");
  await expect(d.getByRole("link", { name: /^群組「/ }).filter({ visible: true })).toHaveCount(0);

  // C 退出：回到列表，群組不見；A 看到退出的系統訊息
  await c.getByRole("link", { name: "群組資訊" }).filter({ visible: true }).click();
  await c.getByRole("button", { name: "退出群組" }).click();
  await c.getByRole("dialog", { name: "要退出群組嗎？" }).getByRole("button", { name: "退出" }).click();
  await expect(c).toHaveURL(/\/messages$/);
  await expect(c.getByRole("link", { name: /^群組「/ }).filter({ visible: true })).toHaveCount(0);
  await a.goto(groupUrl);
  await expect(a.getByRole("list", { name: "爬山小隊 的訊息" }).getByText(/退出了群組$/)).toBeVisible();
});
