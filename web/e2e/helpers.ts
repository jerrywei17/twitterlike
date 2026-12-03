import { deflateSync } from "node:zlib";

import { expect, type Page, type TestInfo } from "@playwright/test";

import { latestVerificationCode } from "./mailpit";

export const PASSWORD = "correct horse battery";

/** 註冊並完成 email 驗證，停在 /home。回傳 email 與系統配發的 handle。 */
export async function signUp(page: Page, testInfo: TestInfo, tag: string): Promise<{ email: string; handle: string }> {
  const email = `e2e-${tag}-${testInfo.project.name}-${Date.now()}-${Math.random().toString(36).slice(2, 6)}@example.com`;
  await page.goto("/signup");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("密碼").fill(PASSWORD);
  await page.getByRole("button", { name: "建立帳號" }).click();
  await expect(page).toHaveURL(/\/verify-email$/);
  await expect(page.getByText(email)).toBeVisible();

  await page.getByLabel("驗證碼").fill(await latestVerificationCode(email));
  await page.getByRole("button", { name: "驗證", exact: true }).click();
  await expect(page).toHaveURL(/\/home$/);
  return { email, handle: await myHandle(page) };
}

/** 經 BFF 取得目前登入者的 handle。 */
export async function myHandle(page: Page): Promise<string> {
  return page.evaluate(async () => {
    const res = await fetch("/api/connect/twitterlike.user.v1.UserService/GetMe", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    });
    return (await res.json()).profile.handle as string;
  });
}

/** 登出：寬螢幕用側欄按鈕，窄螢幕用帳號選單。 */
export async function logOut(page: Page, testInfo: TestInfo) {
  if (testInfo.project.name === "mobile") {
    await page.getByRole("button", { name: "帳號選單" }).click();
    await page.getByRole("menuitem", { name: "登出" }).click();
  } else {
    await page.getByRole("button", { name: "登出" }).click();
  }
  await expect(page).toHaveURL(/\/login$/);
}

/** 產生 w×h 的 RGB PNG（漸層，避免被壓成單色）。 */
export function png(w: number, h: number): Buffer {
  const raw = Buffer.alloc((w * 3 + 1) * h);
  for (let y = 0; y < h; y++) {
    const row = y * (w * 3 + 1);
    for (let x = 0; x < w; x++) raw.set([x % 256, y % 256, 180], row + 1 + x * 3);
  }
  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const body = Buffer.concat([Buffer.from(type), data]);
    const crc = Buffer.alloc(4);
    crc.writeUInt32BE(crc32(body));
    return Buffer.concat([len, body, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 2; // RGB
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(raw)),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

function crc32(buf: Buffer): number {
  let c = ~0;
  for (const b of buf) {
    c ^= b;
    for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
  }
  return ~c >>> 0;
}
