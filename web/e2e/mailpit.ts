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
