# twitterlike/web

Next.js（SSR + CSR 混合），PC 與 mobile web 共用同一個 app（RWD）。整體架構見 workspace repo（`twitterlike/workspace`）的 README；技術選擇與架構見 [docs/tech-stack.md](docs/tech-stack.md)。

- Next.js server 端即 web BFF，只經由 gateway 的叢集內部位址存取後端
- API client 由鎖定版本的 `contracts` codegen 產生，產物 commit 進 repo，不手改
