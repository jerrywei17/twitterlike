import { expect } from "@playwright/test";

const MAILPIT = process.env.MAILPIT_URL ?? "http://localhost:8025";

/** 從 Mailpit 取出寄給 email 的最新 6 位數驗證碼。 */
export async function latestVerificationCode(email: string): Promise<string> {
  let code: string | undefined;
  await expect
    .poll(
      async () => {
        const search = await fetch(`${MAILPIT}/api/v1/search?query=${encodeURIComponent(`to:"${email}"`)}`).then((r) => r.json());
        const id = search.messages?.[0]?.ID;
        if (!id) return undefined;
        const msg = await fetch(`${MAILPIT}/api/v1/message/${id}`).then((r) => r.json());
        code = /\b(\d{6})\b/.exec(msg.Text ?? "")?.[1];
        return code;
      },
      { message: `等待寄給 ${email} 的驗證信`, timeout: 15_000 },
    )
    .toMatch(/^\d{6}$/);
  return code!;
}

/** 從 Mailpit 取出寄給 email 的最新重設密碼連結（只取路徑與查詢字串，以便對著測試中的 baseURL 開啟）。 */
export async function latestPasswordResetLink(email: string): Promise<string> {
  let link: string | undefined;
  await expect
    .poll(
      async () => {
        const search = await fetch(`${MAILPIT}/api/v1/search?query=${encodeURIComponent(`to:"${email}"`)}`).then((r) => r.json());
        for (const m of search.messages ?? []) {
          const msg = await fetch(`${MAILPIT}/api/v1/message/${m.ID}`).then((r) => r.json());
          const url = /https?:\/\/\S+\/reset-password\?token=[^\s"<>]+/.exec(msg.Text ?? "")?.[0];
          if (url) {
            const u = new URL(url);
            link = u.pathname + u.search;
            return link;
          }
        }
        return undefined;
      },
      { message: `等待寄給 ${email} 的重設密碼信`, timeout: 15_000 },
    )
    .toMatch(/^\/reset-password\?token=/);
  return link!;
}
