# twitterlike/deploy

GitOps repo（ArgoCD / Flux 讀取）。存放各環境的 k8s manifests 與 image tag，部署歷史即本 repo 的 git 歷史。

## 結構（規劃）
- `apps/<service>/`：各服務的 base 設定
- `envs/dev|staging|prod/`：各環境 overlay 與 image tag
- 機密不進版控（使用 Sealed Secrets / External Secrets）
