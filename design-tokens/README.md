# twitterlike/design-tokens

web、iOS、Android 共用的 design tokens。**唯一來源是 `tokens/` 的 JSON**（[W3C DTCG](https://www.designtokens.org/) 格式），
由 [Style Dictionary](https://styledictionary.com) 產生各平台程式碼到 `dist/`。整體協作原則見 workspace README。

不使用設計工具同步：設計值直接在 `tokens/` 以 PR 修改與審查，JSON 本身就是設計規格。

## 產物

| 平台 | 檔案 | 放到客戶端的位置（建議） |
|---|---|---|
| web | `dist/web/tokens.css`：CSS 變數 + Tailwind v4 `@theme` | `web/src/styles/tokens.css` |
| iOS | `dist/ios/DesignTokens.swift`：SwiftUI（`Color` 自動切換深淺色） | `ios/Packages/DesignSystem/Sources/DesignSystem/Generated/` |
| Android | `dist/android/DesignTokens.kt`：Jetpack Compose（package `com.twitterlike.core.designsystem.tokens`） | `android/core/designsystem/src/main/kotlin/com/twitterlike/core/designsystem/tokens/` |

## Token 分層

| 層 | 檔案 | 誰可以用 |
|---|---|---|
| 原始值（primitive） | `tokens/primitive/*.json`：`palette.*`、`font.size.*`… | **只給 semantic 層引用**；`palette` 與 `font.*` 不輸出到任何平台 |
| 語意（semantic） | `tokens/semantic/*.json`：`color.*`、`text.*` | 元件與畫面 |
| 尺度 | `space`、`radius`、`size`、`border-width`、`duration`、`easing` | 元件與畫面 |

| 類別 | 內容 |
|---|---|
| `color` | `background`／`foreground`、`muted`、`card`、`popover`、`border`、`input`、`ring`、`primary`、`secondary`、`accent`、`destructive`、`success`、`warning`、`link`、`like`、`retweet`、`overlay`（命名與 shadcn/ui 相容） |
| `text` | `display`、`headline`、`title`、`body-lg`、`body`、`body-strong`、`label`、`body-sm`、`caption` |
| `space` | 4px 網格，key 為倍數：`0 1 2 3 4 5 6 8 10 12 16`（Swift／Kotlin 為 `x4` = 16） |
| `radius` | `none sm md lg xl full` |
| `size` | `avatar.sm/md/lg/xl`、`icon.sm/md/lg` |
| `duration`／`easing` | `fast normal slow`；`standard decelerate accelerate` |

深色模式：語意色在 `$extensions["com.twitterlike.modes"].dark` 放深色值，同一個 token 的兩種模式寫在一起，不會漏改。

### 共用程度

| 類別 | 共用程度 |
|---|---|
| `color`、`space`、`radius`、`size`、`border-width` | **嚴格共用**：各平台直接使用產生的值，不自行覆寫 |
| `text` | **對照基準**：定義各文字樣式的角色與基準字級（web 直接使用）。原生平台依自己的慣例對應，見下方 |
| `duration`、`easing` | 建議值：可依平台的轉場慣例調整（例如使用系統的導覽轉場） |

文字樣式在原生平台的對應（在各自的 design system 模組內做，不改 token）：
- **iOS**：以 `UIFontMetrics(forTextStyle:)` 縮放基準字級，讓它跟著 Dynamic Type 變化；對應關係如 `body`→`.body`、`caption`→`.caption1`、`title`→`.title3`、`headline`→`.title2`、`display`→`.title`。行高同比例縮放。
- **Android**：字級已是 `sp`，會依系統字級縮放；在 `core/designsystem` 把 `DesignTokens.Text` 接到 Material 3 `Typography`（例如 `body`→`bodyLarge`、`body-sm`→`bodyMedium`、`caption`→`labelSmall`、`title`→`titleLarge`），讓 Material 元件也套用。
- 同理，Android 要把 `DesignTokenColors` 對應到 Material 3 `ColorScheme`；iOS 若使用系統元件，以 `.tint(DesignTokens.Color.primary)` 等方式套用。產物只提供數值，不會自動套到元件上。
- 原生平台可以視需要偏離基準字級（例如導覽列標題用系統預設樣式），但不新增 token 以外的字級數值；需要新字級時回到本 repo 新增。

不放進共用 token 的：斷點（只有 web 有）、陰影／elevation（三個平台的模型不同，各自在 design system 內定義）、
最小觸控區（iOS 44pt、Android 48dp，依平台規範）、字型（iOS／Android 用系統字，`font.family.sans` 只輸出給 web）。

## 規則

- **改 token 只改 `tokens/`**，執行 `pnpm build`，把 `dist/` 一起 commit。CI 的 `pnpm check` 會重新產生並比對。
- 語意色有**對比度檢查**（WCAG AA：文字 4.5、focus 外框 3，淺色與深色都檢查），不過就 build 失敗。配對清單在 `scripts/build.mjs` 的 `CONTRAST_PAIRS`，新增語意色時一併加上。
- token 名稱不能是 Swift／Kotlin 保留字（`default`、`in`…），build 會擋。
- **可以直接改名或刪除**：token 在客戶端 build 時就複製進去，已發布的 App 不受新版影響（與 contract 不同，contract 要相容執行中的舊版 App）。
  改名或刪除只會讓下一次升級版本的客戶端需要跟著改程式碼，因此在 release notes 列出變更即可，不需要保留舊名稱過渡。
- 版本號：1.0 之前，改名或刪除升 minor，其他（新增、調整值、修正）升 patch。1.0 之後依一般 semver：改名或刪除升 major，新增或調整值升 minor。
- 客戶端不必每次都升級，可以累積幾個版本再一起升。

## 發版與客戶端使用

1. 改 `package.json` 的 `version`，合併後打 tag `vX.Y.Z`（與 `version` 一致）。
2. CI 把 `dist/` 打包成 `design-tokens-vX.Y.Z.tar.gz` 附在 GitHub Release。
3. 各客戶端在自己 repo 的 `design-tokens.version` 鎖定版本，用腳本下載並複製產物（commit 進 repo、不手改）。
   升級 = 改版本號 + 重新複製的一個 PR。

## 開發

```bash
pnpm install
pnpm build   # 產生 dist/
pnpm check   # CI 用：比對 dist/ 是否最新
```

注意：目前只在 web 端以 Tailwind v4 實際編譯驗證過；Swift／Kotlin 產物尚未在 Xcode／Gradle 中編譯，
iOS 與 Android 接入時請一併確認（之後在 CI 加入 `swiftc -typecheck` 與 `kotlinc` 檢查）。
