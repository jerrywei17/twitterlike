import { execFileSync } from "node:child_process";
import path from "node:path";

import { expect, test } from "./test";

import { logOut, PASSWORD, signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

/** 以 authctl 指定管理者（直接寫 auth 的資料庫）。 */
function grantAdmin(email: string) {
  execFileSync("make", ["-s", "authctl", `ARGS=admin grant ${email}`], {
    cwd: path.resolve(__dirname, "../../backend"),
    stdio: "pipe",
  });
}

// A 檢舉 B 的貼文與帳號；一般使用者進不了管理後台；
// 管理者移除貼文、停權 B（B 已登入的工作階段立即失效、無法登入、個人頁顯示停權、貼文隱藏，
// A 的跟隨者清單、通知、對話列表都不再出現 B），再解除停權（都恢復）。
test("檢舉與管理後台", async ({ browser }, testInfo) => {
  test.setTimeout(180_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const admin = await (await browser.newContext()).newPage();
  const anon = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "repa");
  const userB = await signUp(b, testInfo, "repb");
  const userAdmin = await signUp(admin, testInfo, "admin");

  // B 追蹤 A：A 收到追蹤通知、跟隨者清單有 B；A 傳訊息給 B（B 追蹤 A，所以 A 可以先傳）
  await b.goto(`/${userA.handle}`);
  await b.getByRole("button", { name: "追蹤", exact: true }).click();
  await expect(b.getByRole("button", { name: "追蹤中", exact: true })).toBeVisible();
  await a.goto(`/messages/${userB.handle}`);
  await a.getByLabel("訊息內容").fill("停權前的訊息");
  await a.getByRole("button", { name: "傳送" }).click();
  await expect(a.getByRole("list", { name: /的訊息$/ }).getByText("停權前的訊息", { exact: true })).toBeVisible();

  /** A 的跟隨者清單、通知、對話列表是否出現 B（事件非同步，重試到符合）。 */
  const expectBSeenByA = async (seen: boolean) => {
    const n = seen ? 1 : 0;
    const toB = visible(a.locator(`main a[href="/${userB.handle}"]`));
    for (const url of [`/${userA.handle}/followers`, "/notifications"]) {
      await expect(async () => {
        await a.goto(url);
        await expect(visible(a.locator("main"))).toBeVisible();
        await expect(toB.first()).toHaveCount(n, { timeout: 2_000 });
      }).toPass({ timeout: 20_000 });
    }
    await expect(async () => {
      await a.goto("/messages");
      // 載入完成：有對話時是列表，沒有時是空白說明
      await expect(visible(a.getByRole("list", { name: "對話" }).or(a.getByText("還沒有訊息", { exact: true })))).toBeVisible({
        timeout: 2_000,
      });
      await expect(visible(a.getByRole("link", { name: new RegExp(`@${userB.handle}）的對話`) }))).toHaveCount(n, { timeout: 2_000 });
    }).toPass({ timeout: 20_000 });
  };
  await expectBSeenByA(true);

  const bad = `檢舉測試：要被移除的貼文 ${Date.now()}`;
  const kept = `檢舉測試：停權時被隱藏的貼文 ${Date.now()}`;
  await b.goto("/home");
  for (const text of [bad, kept]) {
    await b.getByLabel("貼文內容").fill(text);
    await b.getByRole("button", { name: "發佈" }).click();
    await expect(visible(b.locator("article").filter({ hasText: text }))).toHaveCount(1);
  }

  // A 檢舉貼文
  await a.goto(`/${userB.handle}`);
  const card = visible(a.locator("article").filter({ hasText: bad }));
  await card.getByRole("button", { name: "更多" }).click();
  await a.getByRole("menuitem", { name: "檢舉貼文" }).click();
  let dialog = a.getByRole("dialog", { name: "檢舉貼文" });
  await expect(dialog.getByRole("button", { name: "送出檢舉" })).toBeDisabled();
  await dialog.getByRole("radio", { name: /垃圾訊息/ }).check();
  await dialog.getByLabel("補充說明（選填）").fill("一直洗版");
  await dialog.getByRole("button", { name: "送出檢舉" }).click();
  await a.getByRole("dialog", { name: "已收到你的檢舉" }).getByRole("button", { name: "關閉" }).click();

  // A 檢舉帳號
  await visible(a.getByRole("button", { name: `@${userB.handle} 的更多選項` })).click();
  await a.getByRole("menuitem", { name: `檢舉 @${userB.handle}` }).click();
  dialog = a.getByRole("dialog", { name: `檢舉 @${userB.handle}` });
  await dialog.getByRole("radio", { name: /冒充他人/ }).check();
  await dialog.getByRole("button", { name: "送出檢舉" }).click();
  await expect(a.getByRole("dialog", { name: "已收到你的檢舉" })).toBeVisible();

  // 一般使用者進不了管理後台
  await a.goto("/admin");
  await expect(visible(a.getByText("你沒有權限查看這個頁面。"))).toBeVisible();

  // 指定管理者，重新登入後才生效
  grantAdmin(userAdmin.email);
  await logOut(admin, testInfo);
  await admin.getByLabel("Email").fill(userAdmin.email);
  await admin.getByLabel("密碼", { exact: true }).fill(PASSWORD);
  await admin.getByRole("button", { name: "登入", exact: true }).click();
  await expect(admin).toHaveURL(/\/home$/);
  if (testInfo.project.name === "mobile") {
    await admin.getByRole("button", { name: "帳號選單" }).click();
    await admin.getByRole("menuitem", { name: "管理" }).click();
  } else {
    await visible(admin.getByRole("link", { name: "管理" })).click();
  }
  await expect(admin).toHaveURL(/\/admin$/);

  // 貼文案件：移除貼文
  const tweetCase = visible(admin.getByRole("listitem", { name: `貼文案件（@${userB.handle}）` }));
  await expect(tweetCase).toContainText(bad);
  await expect(tweetCase).toContainText("垃圾訊息：一直洗版");
  await tweetCase.getByRole("button", { name: "移除貼文" }).click();
  await admin.getByRole("dialog", { name: "要移除這則貼文嗎？" }).getByRole("button", { name: "移除" }).click();
  await expect(tweetCase).toHaveCount(0);

  // 帳號案件：停權
  const userCase = visible(admin.getByRole("listitem", { name: `帳號案件（@${userB.handle}）` }));
  await expect(userCase).toContainText("冒充他人");
  await userCase.getByRole("button", { name: "停權帳號" }).click();
  await admin
    .getByRole("dialog", { name: `要停權 @${userB.handle} 嗎？` })
    .getByRole("button", { name: "停權" })
    .click();
  await expect(userCase).toHaveCount(0);

  // 個人頁：停權說明，貼文不顯示（事件非同步；公開頁有數秒快取）
  await expect(async () => {
    await anon.goto(`/${userB.handle}`);
    await expect(visible(anon.getByText("這個帳號已被停權"))).toBeVisible({ timeout: 1_000 });
  }).toPass({ timeout: 30_000 });
  await expect(visible(anon.getByText(kept))).toHaveCount(0);

  // B 已登入的工作階段立即失效（不必等 access token 過期）：導向登入頁
  await expect(async () => {
    await b.goto("/home");
    await expect(b).toHaveURL(/\/login/, { timeout: 3_000 });
  }).toPass({ timeout: 20_000 });

  // A 那邊看不到 B；也不能再傳訊息給 B
  await expectBSeenByA(false);
  await a.goto(`/messages/${userB.handle}`);
  await expect(visible(a.getByText("這個帳號已被停權，無法傳送訊息。"))).toBeVisible();
  await expect(a.getByLabel("訊息內容")).toHaveCount(0);
  await a.goto(`/${userB.handle}`);
  await expect(visible(a.getByText("這個帳號已被停權"))).toBeVisible();
  await expect(a.getByRole("link", { name: "傳送訊息" })).toHaveCount(0);

  // B 不能再登入
  await b.goto("/login");
  await b.getByLabel("Email").fill(userB.email);
  await b.getByLabel("密碼", { exact: true }).fill(PASSWORD);
  await b.getByRole("button", { name: "登入", exact: true }).click();
  await expect(b.getByRole("main").getByRole("alert")).toHaveText("這個帳號已被停權。");

  // 已處理：兩個案件；解除停權
  await admin.goto("/admin/resolved");
  const resolved = visible(admin.getByRole("listitem", { name: `帳號案件（@${userB.handle}）` }));
  await expect(resolved).toContainText("處置：停權帳號");
  await expect(visible(admin.getByRole("listitem", { name: `貼文案件（@${userB.handle}）` }))).toContainText("處置：移除貼文");
  await resolved.getByRole("button", { name: "解除停權" }).click();
  await expect(resolved).toContainText("已解除停權");
  await expect(resolved.getByRole("button", { name: "解除停權" })).toHaveCount(0);

  // 解除後：被移除的貼文不會回來，另一則恢復顯示
  await expect(async () => {
    await anon.goto(`/${userB.handle}`);
    await expect(visible(anon.locator("article").filter({ hasText: kept }))).toHaveCount(1, { timeout: 1_000 });
  }).toPass({ timeout: 30_000 });
  await expect(visible(anon.getByText(bad))).toHaveCount(0);
  await expectBSeenByA(true);
});
