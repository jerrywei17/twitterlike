# docker build -t twitterlike/web:dev .
# 執行期設定以環境變數提供（同一個映像部署到各環境）：GATEWAY_INTERNAL_URL、GOOGLE_CLIENT_ID（選填）。

FROM node:24-bookworm-slim AS deps
WORKDIR /src
RUN corepack enable
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store pnpm install --frozen-lockfile

FROM deps AS build
COPY . .
ENV NEXT_TELEMETRY_DISABLED=1
# src/gen 與 tokens.css 已 commit，build 不需要 buf 或 design-tokens repo
RUN pnpm build

# distroless：只有 node 執行環境，沒有 shell 與套件管理工具
FROM gcr.io/distroless/nodejs24-debian12:nonroot
WORKDIR /app
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 PORT=3000 HOSTNAME=0.0.0.0
COPY --from=build --chown=nonroot:nonroot /src/.next/standalone ./
COPY --from=build --chown=nonroot:nonroot /src/.next/static ./.next/static
USER nonroot:nonroot
EXPOSE 3000
CMD ["server.js"]
