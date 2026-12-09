// E2E 用的假 Google：簽發 ID token、提供 JWKS，以及取代 Google Identity Services 的假 GIS script。
// 只用於本機與 CI 測試。auth 服務以 GOOGLE_JWKS_URL 指向這裡的 /certs、GOOGLE_CLIENT_IDS 含 E2E 用的 client ID。
//
//   node e2e/fake-google/server.mjs     （預設 port 9876，可用 FAKE_GOOGLE_PORT 改）
import { createServer } from "node:http";
import { generateKeyPairSync, randomUUID, sign } from "node:crypto";

const PORT = Number(process.env.FAKE_GOOGLE_PORT ?? 9876);
const ORIGIN = `http://localhost:${PORT}`;
const ISSUER = "https://accounts.google.com";

const { privateKey, publicKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
const kid = randomUUID();
const jwk = { ...publicKey.export({ format: "jwk" }), kid, alg: "RS256", use: "sig" };

const b64url = (v) => Buffer.from(typeof v === "string" ? v : JSON.stringify(v)).toString("base64url");

function idToken({ sub, email, email_verified = true, name = "", picture = "", nonce, aud }) {
  const now = Math.floor(Date.now() / 1000);
  const header = b64url({ alg: "RS256", kid, typ: "JWT" });
  const payload = b64url({ iss: ISSUER, aud, sub, email, email_verified, name, picture, nonce, iat: now, exp: now + 3600 });
  const sig = sign("RSA-SHA256", Buffer.from(`${header}.${payload}`), privateKey).toString("base64url");
  return `${header}.${payload}.${sig}`;
}

// 假的 google.accounts.id：renderButton 畫一個按鈕，點了就用 window.__fakeGoogleUser 向本服務要 ID token，再呼叫 callback。
const gisScript = `(() => {
  let opts;
  window.google = { accounts: { id: {
    initialize(o) { opts = o; },
    renderButton(el) {
      const b = document.createElement("button");
      b.type = "button";
      b.textContent = "使用 Google 帳號繼續（測試）";
      b.onclick = async () => {
        const u = window.__fakeGoogleUser;
        const res = await fetch(${JSON.stringify(ORIGIN)} + "/token", {
          method: "POST",
          body: JSON.stringify({ ...u, nonce: u.nonce ?? opts.nonce, aud: u.aud ?? opts.client_id }),
        });
        opts.callback({ credential: (await res.json()).credential });
      };
      el.appendChild(b);
    },
  } } };
})();`;

createServer(async (req, res) => {
  res.setHeader("Access-Control-Allow-Origin", "*");
  res.setHeader("Access-Control-Allow-Headers", "*");
  if (req.method === "OPTIONS") return res.writeHead(204).end();
  if (req.url === "/certs") return res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify({ keys: [jwk] }));
  if (req.url === "/gsi/client") return res.writeHead(200, { "Content-Type": "text/javascript" }).end(gisScript);
  if (req.url === "/token" && req.method === "POST") {
    let body = "";
    for await (const chunk of req) body += chunk;
    return res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify({ credential: idToken(JSON.parse(body)) }));
  }
  res.writeHead(404).end();
}).listen(PORT, () => console.log(`fake google on ${ORIGIN}`));
