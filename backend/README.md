# twitterlike/backend

後端微服務 monorepo。整體架構與跨 repo 協作原則見 workspace repo（`twitterlike/workspace`）的 README。

技術棧與架構：[docs/tech-stack.md](docs/tech-stack.md)

## 結構（規劃）
- `contracts/`：API 唯一定義來源（Protobuf / OpenAPI），合併後打 tag `contracts/vX.Y.Z`
- `services/`：gateway、mobile-bff、auth、user、tweet、timeline、graph、notification、media、search…（各自獨立部署、各自的資料庫）
- `libs/`：基礎設施共用（log、tracing、auth middleware、config），不放業務邏輯
- `infra/`：Terraform、Helm charts
