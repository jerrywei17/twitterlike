import { execFileSync } from "node:child_process";
import path from "node:path";

import { expect, test, type Page } from "./test";

import { logOut, PASSWORD, signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });
const workspace = path.resolve(__dirname, "../..");

/** 通知頁出現（或不再出現）text：事件非同步，重新整理直到符合。 */
async function expectNotification(page: Page, text: string | RegExp, present = true) {
  await expect(async () => {
    await page.goto("/notifications");
    const main = visible(page.locator("main"));
    await expect(main).toBeVisible({ timeout: 2_000 });
    await expect(main.getByLabel("載入中")).toHaveCount(0, { timeout: 5_000 });
    await expect(main.getByText(text)).toHaveCount(present ? 1 : 0, { timeout: 2_000 });
  }).toPass({ timeout: 40_000 });
}

// B 保護貼文；A 請求追蹤 → B 收到「請求追蹤你」；B 核准 → A 收到「核准了你的追蹤請求」，B 的請求通知消失。
test("通知：追蹤請求與核准", async ({ browser }, testInfo) => {
  test.setTimeout(120_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "nra");
  const userB = await signUp(b, testInfo, "nrb");
  const nameA = userA.handle;
  const nameB = userB.handle;

  await b.goto("/settings");
  const toggle = b.getByRole("checkbox", { name: /保護你的貼文/ });
  await toggle.check();
  await expect(toggle).toBeChecked();

  await expect(async () => {
    await a.goto(`/${userB.handle}`);
    await a.getByRole("button", { name: "追蹤", exact: true }).click({ timeout: 2_000 });
    await expect(a.getByRole("button", { name: "已送出請求", exact: true })).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 20_000 });

  await expectNotification(b, /請求追蹤你/);
  await visible(b.locator("main"))
    .getByRole("link", { name: /請求追蹤你/ })
    .click();
  await expect(b).toHaveURL(/\/follow-requests$/);
  await b.getByRole("button", { name: `核准 @${nameA}` }).click();
  await expect(b.getByRole("status").filter({ hasText: "已核准" })).toBeVisible();

  await expectNotification(a, /核准了你的追蹤請求/);
  await expect(visible(a.locator("main")).getByRole("link", { name: /核准了你的追蹤請求/ })).toHaveAttribute("href", `/${nameB}`);
  await expectNotification(b, /請求追蹤你/, false);
  // B 自己核准的，不會再收到「開始跟隨你」
  await expect(visible(b.locator("main")).getByText(/開始跟隨你/)).toHaveCount(0);
});

// A 把 B 加入公開列表 → B 收到通知並可點進列表；A 把列表改成私人 → 通知消失。
test("通知：被加入列表", async ({ browser }, testInfo) => {
  test.setTimeout(120_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "nla");
  const userB = await signUp(b, testInfo, "nlb");
  const listName = `好友${Date.now() % 100000}`;

  await a.goto("/lists");
  await visible(a.getByRole("button", { name: "建立列表" })).click();
  const form = a.getByRole("dialog", { name: "建立列表" });
  await form.getByLabel("名稱").fill(listName);
  await form.getByRole("button", { name: "建立" }).click();
  await expect(a).toHaveURL(/\/lists\/\d+$/);
  const listPath = new URL(a.url()).pathname;

  await a.goto(`/${userB.handle}`);
  await visible(a.getByRole("button", { name: `@${userB.handle} 的更多選項` })).click();
  await a.getByRole("menuitem", { name: "加入或移除列表" }).click();
  const dialog = a.getByRole("dialog", { name: `將 @${userB.handle} 加入列表` });
  await dialog.getByRole("checkbox", { name: new RegExp(listName) }).check();
  await expect(dialog.getByText("1 人")).toBeVisible();
  await a.keyboard.press("Escape");

  await expectNotification(b, `「${listName}」`);
  const link = visible(b.locator("main")).getByRole("link", { name: new RegExp(`把你加入了列表「${listName}」`) });
  await expect(link).toHaveAttribute("href", listPath);

  await a.goto(listPath);
  await visible(a.getByRole("button", { name: "編輯列表" })).click();
  const edit = a.getByRole("dialog", { name: "編輯列表" });
  await edit.getByLabel("設為私人列表").check();
  await edit.getByRole("button", { name: "儲存" }).click();
  await expect(edit).toBeHidden();
  await expectNotification(b, `「${listName}」`, false);
});

// A 發投票、B 投票；（直接把結束時間改成現在）投票結束後 A 與 B 都收到通知，顯示最終結果。
test("通知：投票結束", async ({ browser }, testInfo) => {
  test.setTimeout(120_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const { handle } = await signUp(a, testInfo, "npa");
  await signUp(b, testInfo, "npb");

  const question = `晚餐吃什麼？ ${Date.now()}`;
  const composer = a.locator("form").filter({ has: a.getByLabel("貼文內容") });
  await composer.getByLabel("貼文內容").fill(question);
  await composer.getByRole("button", { name: "加入投票" }).click();
  const editor = composer.getByRole("group", { name: "投票" });
  await editor.getByLabel("選項 1", { exact: true }).fill("麵");
  await editor.getByLabel("選項 2", { exact: true }).fill("飯");
  await composer.getByRole("button", { name: "發佈" }).click();
  await expect(editor).toBeHidden();

  await b.goto(`/${handle}`);
  const poll = visible(b.locator("article").filter({ hasText: question })).getByRole("group", { name: "投票" });
  await poll.getByRole("button", { name: "飯", exact: true }).click();
  await expect(poll.getByLabel("飯：100%")).toBeVisible();

  // 縮短投票：結束時間改成現在（tweet 服務每 15 秒檢查一次已結束的投票）
  execFileSync(
    "docker",
    ["compose", "exec", "-T", "postgres", "psql", "-U", "twitterlike", "-d", "tweet", "-v", "ON_ERROR_STOP=1", "-v", `q=${question}`],
    {
      cwd: workspace,
      input: "UPDATE polls SET ends_at = now() WHERE tweet_id = (SELECT id FROM tweets WHERE text = :'q');\n",
      stdio: ["pipe", "pipe", "pipe"],
    },
  );

  await expectNotification(a, "你的投票已結束");
  await expect(visible(a.locator("main")).locator("article").filter({ hasText: question }).getByLabel("飯：100%")).toBeVisible();
  await expectNotification(b, "你投過票的投票已結束");
  await expect(visible(b.locator("main")).locator("article").filter({ hasText: question })).toContainText("已結束");
});

// A 檢舉 B 的貼文，管理者移除 → A 收到處理結果，B 收到貼文被移除的通知（都附上貼文文字）。
test("通知：檢舉處理結果", async ({ browser }, testInfo) => {
  test.setTimeout(120_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const admin = await (await browser.newContext()).newPage();
  await signUp(a, testInfo, "nma");
  const userB = await signUp(b, testInfo, "nmb");
  const userAdmin = await signUp(admin, testInfo, "nmadmin");

  const bad = `會被移除的貼文 ${Date.now()}`;
  await b.getByLabel("貼文內容").fill(bad);
  await b.getByRole("button", { name: "發佈" }).click();
  await expect(visible(b.locator("article").filter({ hasText: bad }))).toHaveCount(1);

  await a.goto(`/${userB.handle}`);
  await visible(a.locator("article").filter({ hasText: bad }))
    .getByRole("button", { name: "更多" })
    .click();
  await a.getByRole("menuitem", { name: "檢舉貼文" }).click();
  const dialog = a.getByRole("dialog", { name: "檢舉貼文" });
  await dialog.getByRole("radio", { name: /垃圾訊息/ }).check();
  await dialog.getByRole("button", { name: "送出檢舉" }).click();
  await expect(a.getByRole("dialog", { name: "已收到你的檢舉" })).toBeVisible();

  execFileSync("make", ["-s", "authctl", `ARGS=admin grant ${userAdmin.email}`], { cwd: path.join(workspace, "backend"), stdio: "pipe" });
  await logOut(admin, testInfo);
  await admin.getByLabel("Email").fill(userAdmin.email);
  await admin.getByLabel("密碼", { exact: true }).fill(PASSWORD);
  await admin.getByRole("button", { name: "登入", exact: true }).click();
  await expect(admin).toHaveURL(/\/home$/);
  await admin.goto("/admin");
  const tweetCase = visible(admin.getByRole("listitem", { name: `貼文案件（@${userB.handle}）` }));
  await expect(tweetCase).toContainText(bad);
  await tweetCase.getByRole("button", { name: "移除貼文" }).click();
  await admin.getByRole("dialog", { name: "要移除這則貼文嗎？" }).getByRole("button", { name: "移除" }).click();
  await expect(tweetCase).toHaveCount(0);

  await expectNotification(a, "你檢舉的貼文已因違反規則被移除。謝謝你的檢舉。");
  await expect(visible(a.locator("main")).locator("blockquote").filter({ hasText: bad })).toHaveCount(1);
  await expectNotification(b, "你的一則貼文因違反規則已被移除。");
  await expect(visible(b.locator("main")).locator("blockquote").filter({ hasText: bad })).toHaveCount(1);
});
