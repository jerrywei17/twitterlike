/** 測試用、未簽章的 JWT：只有 exp 有意義（web 端不驗章，只讀 exp 判斷何時續期）。 */
export function fakeJwt(expiresInMs: number, now = Date.now()): string {
  const enc = (o: object) => Buffer.from(JSON.stringify(o)).toString("base64url");
  return `${enc({ alg: "EdDSA" })}.${enc({ sub: "1", exp: Math.floor((now + expiresInMs) / 1000) })}.sig`;
}
