import { test as base, expect, type BrowserContext } from "@playwright/test";

export * from "@playwright/test";

/**
 * 所有 E2E 測試共用的 test：頁面上未捕捉的錯誤（例如 hydration mismatch）會讓測試失敗。
 * 涵蓋預設的 page，以及測試中以 browser.newContext() 建立的其他使用者。
 */
export const test = base.extend<{ failOnPageErrors: void }>({
  failOnPageErrors: [
    async ({ browser, context }, provide) => {
      const errors: string[] = [];
      const watch = (ctx: BrowserContext) => ctx.on("page", (p) => p.on("pageerror", (e) => errors.push(`${p.url()}: ${e.message}`)));
      watch(context);
      const newContext = browser.newContext.bind(browser);
      browser.newContext = async (...args) => {
        const ctx = await newContext(...args);
        watch(ctx);
        return ctx;
      };
      try {
        await provide();
      } finally {
        browser.newContext = newContext;
      }
      expect(errors, "頁面上不應有未捕捉的錯誤").toEqual([]);
    },
    { auto: true },
  ],
});
