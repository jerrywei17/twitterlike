# twitterlike

類 Twitter 服務的 monorepo：後端微服務、web、iOS、Android、部署設定與 design tokens 都在這個 repo 的子目錄中。

## 目錄一覽

GitHub：[`jerrywei17/twitterlike`](https://github.com/jerrywei17/twitterlike)

| 目錄 | 職責 |
|---|---|
| `backend/` | 微服務 monorepo：`services/`（gateway、mobile-bff、auth、user、tweet、timeline、graph、notification、media、search…）、`libs/`（基礎設施共用）、`contracts/`（API 唯一定義來源）、`infra/` |
| `web/` | Next.js，SSR + CSR 混合，PC／mobile web 同一個 app（RWD） |
| `ios/` | 原生 Swift，SPM 功能模組（僅能在 macOS 開發） |
| `android/` | 原生 Kotlin，Gradle 功能模組 |
| `deploy/` | GitOps（ArgoCD/Flux）各環境 manifests 與 image tag |
| `infra/` | GCP 基礎設施（Terraform）：網路、GKE、Cloud SQL、Memorystore、GCS、IAM |
| `design-tokens/` | 三平台共用的 design tokens（DTCG JSON → CSS／Swift／Kotlin） |

## 快速開始

```bash
git clone git@github.com:jerrywei17/twitterlike.git
cd twitterlike
cp .env.example .env
docker compose up -d   # Postgres / Redis / Kafka / MinIO
```

VS Code：開啟 `twitterlike.code-workspace`。

## 跨子系統協作原則

**Contract 流程**
1. API 定義只在 `backend/contracts/`（Protobuf / OpenAPI）。
2. 合併進 main 後打 tag `contracts/vX.Y.Z`。
3. web / ios / android 各自以 `contracts.version` 鎖定版本，從該 tag codegen，產物 commit 進各自目錄。升級 API = 改版本號 + 重新 codegen；可以和後端改動放在同一個 PR。
4. backend CI 跑 `buf breaking` / OpenAPI diff，擋下破壞性變更。

**Design token 流程**（與 contract 相同模式）
1. 顏色、字級、間距等設計值只在 `design-tokens/tokens/` 定義，產生 web／iOS／Android 的程式碼。
2. 打 tag `design-tokens/vX.Y.Z`（`package.json` 的 version 要一致），CI 把產物打包發布到 GitHub Release。
3. 各客戶端以 `design-tokens.version`（例如 `v0.2.0`）鎖定版本、從該 tag 複製產物進各自目錄（不手改）；元件只用語意 token，不寫死色碼與尺寸。

**新功能發版順序（expand → contract）**
1. 後端先上「只新增、不破壞」的 API（必要時加 feature flag）。
2. web、ios、android 各自接上、各自發版。
3. 舊版 App 使用率夠低後，才移除舊欄位。

**邊界**
- Next.js server 端即 web BFF，只經由 gateway 的**叢集內部位址**存取後端，不直連內部微服務。
- Mobile BFF（`backend/services/mobile-bff`）歸後端維護，負責長期相容舊版 App。
- App 只透過 codegen 產生的 API client 模組與後端溝通。

**CI**

`.github/workflows/` 依子目錄分開（`backend.yml`、`design-tokens.yml`…），用 `paths:` 只在對應目錄有改動時執行。

## 環境注意事項

- iOS 只能在 macOS 上 build（Xcode）。
- WSL 使用者請把程式碼放在 Linux 檔案系統（`~/...`），不要放 `/mnt/c/...`，否則 Node / Go / git 會非常慢。
