# twitterlike/android

原生 Android（Kotlin），依功能切 Gradle 模組。整體架構見 workspace repo（`twitterlike/workspace`）的 README。

## 結構（規劃）
- `app/`
- `core/api-client/`：由鎖定版本的 `contracts` codegen 產生，不手改
- `core/designsystem/`
- `feature/timeline/`、`feature/compose/`、`feature/profile/`…
- 只透過 `services/mobile-bff` 與後端溝通
