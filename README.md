# twitterlike workspace

類 Twitter 服務的工作區。本 repo 只放跨 repo 的說明、腳本與本機環境；各子系統是**獨立的 git repo**，clone 在子目錄中（已被 `.gitignore` 排除）。

## Repo 一覽

GitHub org：[`twitterlike`](https://github.com/twitterlike)。所有 repo 都在 org 底下（`twitterlike/backend`、`twitterlike/web`…），workspace 本身是 `twitterlike/workspace`。

| 目錄 | Repo | 職責 |
|---|---|---|
| `backend/` | `twitterlike/backend` | 微服務 monorepo：`services/`（gateway、mobile-bff、auth、user、tweet、timeline、graph、notification、media、search…）、`libs/`（基礎設施共用）、`contracts/`（API 唯一定義來源）、`infra/` |
| `web/` | `twitterlike/web` | Next.js，SSR + CSR 混合，PC／mobile web 同一個 app（RWD） |
| `ios/` | `twitterlike/ios` | 原生 Swift，SPM 功能模組（僅能在 macOS 開發） |
| `android/` | `twitterlike/android` | 原生 Kotlin，Gradle 功能模組 |
| `deploy/` | `twitterlike/deploy` | GitOps（ArgoCD/Flux）各環境 manifests 與 image tag |
| `design-tokens/` | `twitterlike/design-tokens` | 三平台共用的 design tokens（DTCG JSON → CSS／Swift／Kotlin） |

## 快速開始

```bash
GIT_BASE=git@github.com:twitterlike ./scripts/bootstrap.sh # clone 所有子 repo（非 macOS 會跳過 ios）
cp .env.example .env
docker compose up -d                                       # Postgres / Redis / Kafka / MinIO

./scripts/each.sh status -sb      # 查看所有子 repo 狀態
./scripts/each.sh pull --ff-only  # 更新所有子 repo
```

VS Code：開啟 `twitterlike.code-workspace`。

## 跨 repo 協作原則

**Contract 流程**
1. API 定義只在 `backend/contracts/`（Protobuf / OpenAPI）。
2. 合併進 main 後打 tag `contracts/vX.Y.Z`，spec 打包發布到 GitHub Release。
3. web / ios / android 各自鎖定 contract 版本，在自己 repo 內 codegen，產物 commit 進 repo。升級 API = 改版本號 + 重新 codegen 的一個 PR。
4. backend CI 跑 `buf breaking` / OpenAPI diff，擋下破壞性變更。

**Design token 流程**（與 contract 相同模式）
1. 顏色、字級、間距等設計值只在 `design-tokens/tokens/` 定義，產生 web／iOS／Android 的程式碼。
2. 打 tag `vX.Y.Z`，產物打包發布到 GitHub Release。
3. 各客戶端以 `design-tokens.version` 鎖定版本、複製產物進 repo（不手改）；元件只用語意 token，不寫死色碼與尺寸。

**新功能發版順序（expand → contract）**
1. 後端先上「只新增、不破壞」的 API（必要時加 feature flag）。
2. web、ios、android 各自接上、各自發版。
3. 舊版 App 使用率夠低後，才移除舊欄位。

**邊界**
- Next.js server 端即 web BFF，只經由 gateway 的**叢集內部位址**存取後端，不直連內部微服務。
- Mobile BFF（`backend/services/mobile-bff`）歸後端維護，負責長期相容舊版 App。
- App 只透過 codegen 產生的 API client 模組與後端溝通。

## 環境注意事項

- iOS 只能在 macOS 上 build（Xcode）；WSL / Linux 上 `bootstrap.sh` 會自動跳過 `ios/`。
- WSL 使用者請把程式碼放在 Linux 檔案系統（`~/...`），不要放 `/mnt/c/...`，否則 Node / Go / git 會非常慢。
