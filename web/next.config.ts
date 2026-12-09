import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // 容器映像只放執行所需的檔案（見 Dockerfile）
  output: "standalone",
  cacheComponents: true,
  partialPrefetching: true,
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
};

export default nextConfig;
