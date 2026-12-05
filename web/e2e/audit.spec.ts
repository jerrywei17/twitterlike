import { execFileSync } from "node:child_process";
import path from "node:path";

import { expect, test } from "./test";

import { logOut, PASSWORD, signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

// 管理者移除 B 的貼文、停權 B、解除停權；稽核紀錄（只看 B）依序列出，附上貼文文字；一般使用者看不到。
test("稽核紀錄", async ({ browser }, testInfo) => {
  test.setTimeout(120_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const admin = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "aua");
  const userB = await signUp(b, testInfo, "aub");
  const userAdmin = await signUp(admin, testInfo, "auadmin");

  const bad = `稽核測試貼文 ${Date.now()}`;
  await b.getByLabel("貼文內容").fill(bad);
  await b.getByRole("button", { name: "發佈" }).click();
  await expect(visible(b.locator("article").filter({ hasText: bad }))).toHaveCount(1);

  // A 檢舉貼文與帳號
  await a.goto(`/${userB.handle}`);
  await visible(a.locator("article").filter({ hasText: bad }))
    .getByRole("button", { name: "更多" })
    .click();
  await a.getByRole("menuitem", { name: "檢舉貼文" }).click();
  let dialog = a.getByRole("dialog", { name: "檢舉貼文" });
  await dialog.getByRole("radio", { name: /垃圾訊息/ }).check();
  await dialog.getByRole("button", { name: "送出檢舉" }).click();
  await a.getByRole("dialog", { name: "已收到你的檢舉" }).getByRole("button", { name: "關閉" }).click();
  await visible(a.getByRole("button", { name: `@${userB.handle} 的更多選項` })).click();
  await a.getByRole("menuitem", { name: `檢舉 @${userB.handle}` }).click();
  dialog = a.getByRole("dialog", { name: `檢舉 @${userB.handle}` });
  await dialog.getByRole("radio", { name: /冒充他人/ }).check();
  await dialog.getByRole("button", { name: "送出檢舉" }).click();
  await expect(a.getByRole("dialog", { name: "已收到你的檢舉" })).toBeVisible();

  // 一般使用者看不到稽核紀錄
  await a.goto("/admin/audit");
  await expect(visible(a.getByText("你沒有權限查看這個頁面。"))).toBeVisible();

  execFileSync("make", ["-s", "authctl", `ARGS=admin grant ${userAdmin.email}`], {
    cwd: path.resolve(__dirname, "../../backend"),
    stdio: "pipe",
  });
  await logOut(admin, testInfo);
  await admin.getByLabel("Email").fill(userAdmin.email);
  await admin.getByLabel("密碼", { exact: true }).fill(PASSWORD);
  await admin.getByRole("button", { name: "登入", exact: true }).click();
  await expect(admin).toHaveURL(/\/home$/);

  await admin.goto("/admin");
  const tweetCase = visible(admin.getByRole("listitem", { name: `貼文案件（@${userB.handle}）` }));
  await tweetCase.getByRole("button", { name: "移除貼文" }).click();
  await admin.getByRole("dialog", { name: "要移除這則貼文嗎？" }).getByRole("button", { name: "移除" }).click();
  await expect(tweetCase).toHaveCount(0);
  const userCase = visible(admin.getByRole("listitem", { name: `帳號案件（@${userB.handle}）` }));
  await userCase.getByRole("button", { name: "停權帳號" }).click();
  await admin
    .getByRole("dialog", { name: `要停權 @${userB.handle} 嗎？` })
    .getByRole("button", { name: "停權" })
    .click();
  await expect(userCase).toHaveCount(0);

  // 從分頁進入稽核紀錄，再只看 B
  await visible(admin.getByRole("navigation", { name: "管理分頁" }))
    .getByRole("link", { name: "稽核紀錄" })
    .click();
  await expect(admin).toHaveURL(/\/admin\/audit$/);
  await admin.goto(`/admin/audit?user=${userB.handle}`);
  const main = visible(admin.locator("main"));
  await expect(main.getByText(`只顯示針對 @${userB.handle} 的紀錄`)).toBeVisible();
  const log = main.getByRole("list", { name: "稽核紀錄" });
  await expect(log.getByRole("listitem")).toHaveCount(2);
  await expect(log.getByRole("listitem").first()).toHaveAccessibleName(`停權帳號（@${userB.handle}）`);
  const removed = log.getByRole("listitem", { name: `移除貼文（@${userB.handle}）` });
  await expect(removed).toContainText(`@${userAdmin.handle}移除了@${userB.handle}的貼文`);
  await expect(removed.locator("blockquote")).toHaveText(bad);

  // 解除停權（個人頁的按鈕）→ 紀錄多一筆，在最前面
  await admin.goto(`/${userB.handle}`);
  await visible(admin.getByRole("button", { name: "解除停權" })).click();
  await expect(visible(admin.getByText("已解除停權。", { exact: false }))).toBeVisible();
  await admin.goto(`/admin/audit?user=${userB.handle}`);
  await expect(log.getByRole("listitem")).toHaveCount(3);
  await expect(log.getByRole("listitem").first()).toContainText(`解除了@${userB.handle}的停權`);

  // 顯示全部
  await main.getByRole("link", { name: "顯示全部" }).click();
  await expect(admin).toHaveURL(/\/admin\/audit$/);
  await expect(main.getByRole("list", { name: "稽核紀錄" })).toBeVisible();
});
