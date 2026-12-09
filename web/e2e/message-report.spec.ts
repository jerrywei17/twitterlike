import { execFileSync } from "node:child_process";
import path from "node:path";

import { expect, test } from "./test";

import { logOut, PASSWORD, signUp } from "./helpers";

const visible = <T extends { filter: (o: { visible: boolean }) => T }>(l: T) => l.filter({ visible: true });

function grantAdmin(email: string) {
  execFileSync("make", ["-s", "authctl", `ARGS=admin grant ${email}`], {
    cwd: path.resolve(__dirname, "../../backend"),
    stdio: "pipe",
  });
}

// 私訊檢舉：A 傳兩則訊息（請求）給 B；B 檢舉其中一則（自己的訊息不能檢舉）；
// 管理後台的私訊案件只看得到被檢舉的那一則；不處置後 B 收到「你檢舉的訊息」的結果通知。
test("私訊檢舉", async ({ browser }, testInfo) => {
  test.setTimeout(150_000);
  const a = await (await browser.newContext()).newPage();
  const b = await (await browser.newContext()).newPage();
  const admin = await (await browser.newContext()).newPage();
  const userA = await signUp(a, testInfo, "dra");
  const userB = await signUp(b, testInfo, "drb");
  const userAdmin = await signUp(admin, testInfo, "dradm");

  const context = `只是打招呼 ${Date.now()}`;
  const bad = `買假貨找我 ${Date.now()}`;
  await a.goto(`/messages/${userB.handle}`);
  const aThread = a.getByRole("list", { name: /的訊息$/ });
  for (const text of [context, bad]) {
    await a.getByLabel("訊息內容").fill(text);
    await a.getByLabel("訊息內容").press("Enter");
    await expect(aThread.getByText(text, { exact: true })).toBeVisible();
  }
  // 自己的訊息不能檢舉
  const own = aThread.getByRole("listitem").filter({ hasText: bad });
  await own.hover();
  await own.getByRole("button", { name: "訊息選項" }).click();
  await expect(a.getByRole("menuitem", { name: "收回" })).toBeVisible();
  await expect(a.getByRole("menuitem", { name: "檢舉訊息" })).toHaveCount(0);
  await a.keyboard.press("Escape");

  // B 檢舉
  await b.goto(`/messages/${userA.handle}`);
  const bThread = b.getByRole("list", { name: /的訊息$/ });
  const item = bThread.getByRole("listitem").filter({ hasText: bad });
  await item.hover();
  await item.getByRole("button", { name: "訊息選項" }).click();
  await b.getByRole("menuitem", { name: "檢舉訊息" }).click();
  const dialog = b.getByRole("dialog", { name: "檢舉訊息" });
  await expect(dialog.getByText("這則訊息有什麼問題？")).toBeVisible();
  await dialog.getByRole("radio", { name: /垃圾訊息/ }).check();
  await dialog.getByLabel("補充說明（選填）").fill("詐騙");
  await dialog.getByRole("button", { name: "送出檢舉" }).click();
  const thanks = b.getByRole("dialog", { name: "已收到你的檢舉" });
  await expect(thanks).toContainText("只會看到你檢舉的這則訊息");
  await thanks.getByRole("button", { name: "關閉" }).click();

  // 管理者：私訊案件只有被檢舉的那一則
  grantAdmin(userAdmin.email);
  await logOut(admin, testInfo);
  await admin.getByLabel("Email").fill(userAdmin.email);
  await admin.getByLabel("密碼", { exact: true }).fill(PASSWORD);
  await admin.getByRole("button", { name: "登入", exact: true }).click();
  await expect(admin).toHaveURL(/\/home$/);
  await admin.goto("/admin");
  const dmCase = visible(admin.getByRole("listitem", { name: `私訊案件（@${userA.handle}）` }));
  await expect(dmCase.getByRole("blockquote", { name: "被檢舉的私訊" })).toContainText(bad);
  await expect(dmCase).not.toContainText(context);
  await expect(dmCase).toContainText("垃圾訊息：詐騙");
  await expect(dmCase.getByRole("button", { name: "移除貼文" })).toHaveCount(0);
  await dmCase.getByRole("button", { name: "不處置" }).click();
  await expect(dmCase).toHaveCount(0);

  // B 收到結果通知（事件非同步）
  await expect(async () => {
    await b.goto("/notifications");
    await expect(visible(b.getByText("我們已檢查你檢舉的訊息，沒有發現違反規則的情況。"))).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 30_000 });
});
