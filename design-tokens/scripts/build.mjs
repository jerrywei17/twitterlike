// 讀 tokens/**/*.json（DTCG），產生 dist/web/tokens.css、dist/ios/DesignTokens.swift、dist/android/DesignTokens.kt。
// 用法：node scripts/build.mjs          產生到 dist/
//       node scripts/build.mjs --check  產生到暫存目錄並與 dist/ 比對（CI 用），另外都會做對比度檢查。
import { mkdtemp, readFile, readdir, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import StyleDictionary from "style-dictionary";
import { resolveReferences } from "style-dictionary/utils";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const { version } = JSON.parse(await readFile(path.join(ROOT, "package.json"), "utf8"));
const MODES_EXT = "com.twitterlike.modes";
const HEADER = `由 twitterlike/design-tokens v${version} 產生，請勿手動修改。`;

// ---------- 共用工具 ----------

// Swift 與 Kotlin 的保留字不能當 token 名稱（產生的程式碼會編譯失敗），直接讓 build 失敗。
const RESERVED = new Set(
  ("associatedtype class deinit enum extension fileprivate func import init inout internal let open operator private " +
    "protocol public rethrows static struct subscript typealias var break case continue default defer do else " +
    "fallthrough for guard if in repeat return switch where while as any catch false is nil self super throw throws " +
    "true try fun interface null object package typealias typeof val when"
  ).split(" "),
);
const camel = (s) => {
  const out = s.replace(/-([a-z0-9])/g, (_, c) => c.toUpperCase());
  if (RESERVED.has(out)) throw new Error(`token 名稱「${s}」是 Swift / Kotlin 保留字，請改名`);
  return out;
};
const pascal = (s) => camel(s).replace(/^./, (c) => c.toUpperCase());
// Swift / Kotlin 識別字不能以數字開頭：space.4 → x4
const ident = (s) => (/^[0-9]/.test(s) ? `x${s}` : camel(s));
const px = (v) => {
  const m = /^(-?[0-9.]+)px$/.exec(v);
  if (!m) throw new Error(`預期 px 尺寸，得到 ${v}`);
  return Number(m[1]);
};
const ms = (v) => {
  const m = /^([0-9.]+)(ms|s)$/.exec(v);
  if (!m) throw new Error(`預期時間，得到 ${v}`);
  return m[2] === "s" ? Number(m[1]) * 1000 : Number(m[1]);
};
const num = (n) => (Number.isInteger(n) ? String(n) : String(Number(n.toFixed(4))));

// "#rrggbb" / "#rrggbbaa" → [r, g, b, a]（0–255）
function rgba(hex) {
  const m = /^#([0-9a-f]{6})([0-9a-f]{2})?$/i.exec(hex);
  if (!m) throw new Error(`顏色必須是 #rrggbb 或 #rrggbbaa，得到 ${hex}`);
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255, m[2] ? parseInt(m[2], 16) : 255];
}
const hex2 = (n) => n.toString(16).padStart(2, "0").toUpperCase();

function collect(dictionary) {
  const tokens = dictionary.allTokens;
  const resolveDark = (t) => {
    const dark = t.$extensions?.[MODES_EXT]?.dark;
    if (dark === undefined) return t.$value;
    return resolveReferences(dark, dictionary.unfilteredTokens ?? dictionary.tokens, { usesDtcg: true });
  };
  const by = (first) => tokens.filter((t) => t.path[0] === first);
  return {
    colors: by("color").map((t) => ({ name: t.path[1], light: t.$value, dark: resolveDark(t), description: t.$description })),
    space: by("space"),
    radius: by("radius"),
    size: by("size"),
    borderWidth: by("border-width"),
    text: by("text"),
    duration: by("duration"),
    easing: by("easing"),
    fontFamily: tokens.find((t) => t.path.join(".") === "font.family.sans"),
  };
}

// 依 path[1..-1] 分組，給巢狀的 Swift enum / Kotlin object 用
function nest(tokens) {
  const root = { leaves: [], groups: new Map() };
  for (const t of tokens) {
    let node = root;
    for (const seg of t.path.slice(1, -1)) {
      if (!node.groups.has(seg)) node.groups.set(seg, { leaves: [], groups: new Map() });
      node = node.groups.get(seg);
    }
    node.leaves.push(t);
  }
  return root;
}

// ---------- 對比度檢查（WCAG 2.x） ----------

function luminance(hex) {
  const [r, g, b] = rgba(hex).slice(0, 3).map((c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
function contrast(a, b) {
  const [l1, l2] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (l1 + 0.05) / (l2 + 0.05);
}
// [前景, 背景, 最低對比]；文字 4.5，非文字元素（focus 外框）3
const CONTRAST_PAIRS = [
  ["foreground", "background", 4.5],
  ["muted-foreground", "background", 4.5],
  ["muted-foreground", "muted", 4.5],
  ["card-foreground", "card", 4.5],
  ["popover-foreground", "popover", 4.5],
  ["primary-foreground", "primary", 4.5],
  ["secondary-foreground", "secondary", 4.5],
  ["accent-foreground", "accent", 4.5],
  ["destructive-foreground", "destructive", 4.5],
  ["destructive", "background", 4.5],
  ["success", "background", 4.5],
  ["warning", "background", 4.5],
  ["link", "background", 4.5],
  ["like", "background", 4.5],
  ["retweet", "background", 4.5],
  ["ring", "background", 3],
];
function checkContrast(colors) {
  const map = new Map(colors.map((c) => [c.name, c]));
  const failures = [];
  for (const [fg, bg, min] of CONTRAST_PAIRS) {
    for (const mode of ["light", "dark"]) {
      const ratio = contrast(map.get(fg)[mode], map.get(bg)[mode]);
      if (ratio < min) failures.push(`${mode}: ${fg} on ${bg} = ${ratio.toFixed(2)}（需 ≥ ${min}）`);
    }
  }
  if (failures.length) throw new Error(`對比度不足：\n  ${failures.join("\n  ")}`);
}

// ---------- web：CSS 變數 + Tailwind v4 @theme ----------

StyleDictionary.registerFormat({
  name: "twitterlike/css-tailwind",
  format: ({ dictionary }) => {
    const d = collect(dictionary);
    checkContrast(d.colors);
    const cssColor = (hex) => hex.toLowerCase();
    const L = [];
    L.push(`/* ${HEADER} */`, `/* 在 globals.css 中 @import "tailwindcss"; 之後 @import 本檔。深色模式：<html class="dark">。 */`, "");
    L.push(":root {");
    for (const c of d.colors) L.push(`  --${c.name}: ${cssColor(c.light)};`);
    for (const t of d.borderWidth) L.push(`  --border-width-${t.path[1]}: ${t.$value};`);
    for (const t of d.duration) L.push(`  --duration-${t.path[1]}: ${t.$value};`);
    L.push("}", "", ".dark {", "  color-scheme: dark;");
    for (const c of d.colors) L.push(`  --${c.name}: ${cssColor(c.dark)};`);
    L.push("}", "");
    L.push("@custom-variant dark (&:where(.dark, .dark *));", "");
    L.push("/* 移除 Tailwind 內建色板與字級，只能使用語意 token。 */");
    L.push("@theme inline {", "  --color-*: initial;", "  --color-transparent: transparent;", "  --color-current: currentColor;");
    for (const c of d.colors) L.push(`  --color-${c.name}: var(--${c.name});`);
    L.push("}", "", "@theme {");
    L.push(`  --font-sans: ${d.fontFamily.$value.map((f) => (/[\s]/.test(f) ? `"${f}"` : f)).join(", ")};`);
    L.push(`  --spacing: ${dictionary.allTokens.find((t) => t.path.join(".") === "space.1").$value};`);
    L.push("", "  --radius-*: initial;");
    for (const t of d.radius) L.push(`  --radius-${t.path[1]}: ${t.$value};`);
    L.push("", "  /* size-avatar-md、size-icon-lg… */");
    for (const t of d.size) L.push(`  --spacing-${t.path.slice(1).join("-")}: ${t.$value};`);
    L.push("", "  --text-*: initial;");
    for (const t of d.text) {
      const v = t.$value;
      L.push(`  --text-${t.path[1]}: ${v.fontSize};`);
      L.push(`  --text-${t.path[1]}--line-height: ${v.lineHeight};`);
      L.push(`  --text-${t.path[1]}--font-weight: ${v.fontWeight};`);
    }
    L.push("");
    for (const t of d.easing) L.push(`  --ease-${t.path[1]}: cubic-bezier(${t.$value.join(", ")});`);
    L.push("}", "");
    return L.join("\n");
  },
});

// ---------- iOS：Swift（SwiftUI + UIKit） ----------

StyleDictionary.registerFormat({
  name: "twitterlike/swift",
  format: ({ dictionary }) => {
    const d = collect(dictionary);
    const rgbaHex = (h) => `0x${rgba(h).map(hex2).join("")}`;
    const L = [];
    const doc = (t, ind) => t.$description && L.push(`${ind}/// ${t.$description}`);
    const dims = (title, tokens, ind = "    ") => {
      const walk = (node, name, ind) => {
        L.push(`${ind}public enum ${name} {`);
        for (const t of node.leaves) {
          doc(t, ind + "    ");
          L.push(`${ind}    public static let ${ident(t.path.at(-1))}: CGFloat = ${num(px(t.$value))}`);
        }
        for (const [g, child] of node.groups) walk(child, pascal(g), ind + "    ");
        L.push(`${ind}}`);
      };
      walk(nest(tokens), title, ind);
    };

    L.push(`// ${HEADER}`, "// swiftlint:disable all", "import SwiftUI", "import UIKit", "");
    L.push("public enum DesignTokens {");
    L.push("    /// 語意色，自動依淺色／深色模式切換。", "    public enum Color {");
    for (const c of d.colors) {
      if (c.description) L.push(`        /// ${c.description}`);
      L.push(`        public static let ${camel(c.name)} = SwiftUI.Color(uiColor: .designToken(light: ${rgbaHex(c.light)}, dark: ${rgbaHex(c.dark)}))`);
    }
    L.push("    }", "");
    dims("Space", d.space);
    L.push("");
    dims("Radius", d.radius);
    L.push("");
    dims("Size", d.size);
    L.push("");
    dims("BorderWidth", d.borderWidth);
    L.push("", "    /// 基準字級（pt）；使用時以 UIFontMetrics 依 Dynamic Type 縮放。", "    public enum Text {");
    for (const t of d.text) {
      const v = t.$value;
      doc(t, "        ");
      L.push(`        public static let ${camel(t.path[1])} = DesignTokenTextStyle(size: ${num(px(v.fontSize))}, lineHeight: ${num(px(v.lineHeight))}, weight: ${v.fontWeight})`);
    }
    L.push("    }", "", "    /// 秒。", "    public enum Duration {");
    for (const t of d.duration) {
      doc(t, "        ");
      L.push(`        public static let ${camel(t.path[1])}: TimeInterval = ${num(ms(t.$value) / 1000)}`);
    }
    L.push("    }", "", "    public enum Easing {");
    for (const t of d.easing) {
      doc(t, "        ");
      const [x1, y1, x2, y2] = t.$value.map(num);
      L.push(`        public static let ${camel(t.path[1])} = DesignTokenCubicBezier(x1: ${x1}, y1: ${y1}, x2: ${x2}, y2: ${y2})`);
    }
    L.push("    }", "}", "");
    L.push(
      "public struct DesignTokenTextStyle: Sendable, Hashable {",
      "    public let size: CGFloat",
      "    public let lineHeight: CGFloat",
      "    /// CSS 數值（400、700…）",
      "    public let weight: Int",
      "",
      "    public var fontWeight: Font.Weight {",
      "        switch weight {",
      "        case ..<350: return .light",
      "        case ..<450: return .regular",
      "        case ..<550: return .medium",
      "        case ..<650: return .semibold",
      "        case ..<750: return .bold",
      "        case ..<850: return .heavy",
      "        default: return .black",
      "        }",
      "    }",
      "}",
      "",
      "public struct DesignTokenCubicBezier: Sendable, Hashable {",
      "    public let x1: Double, y1: Double, x2: Double, y2: Double",
      "",
      "    public func animation(duration: TimeInterval) -> Animation {",
      "        .timingCurve(x1, y1, x2, y2, duration: duration)",
      "    }",
      "}",
      "",
      "private extension UIColor {",
      "    static func designToken(light: UInt32, dark: UInt32) -> UIColor {",
      "        UIColor { $0.userInterfaceStyle == .dark ? UIColor(rgba: dark) : UIColor(rgba: light) }",
      "    }",
      "",
      "    convenience init(rgba: UInt32) {",
      "        self.init(",
      "            red: CGFloat((rgba >> 24) & 0xFF) / 255,",
      "            green: CGFloat((rgba >> 16) & 0xFF) / 255,",
      "            blue: CGFloat((rgba >> 8) & 0xFF) / 255,",
      "            alpha: CGFloat(rgba & 0xFF) / 255",
      "        )",
      "    }",
      "}",
      "",
    );
    return L.join("\n");
  },
});

// ---------- Android：Kotlin（Jetpack Compose） ----------

StyleDictionary.registerFormat({
  name: "twitterlike/kotlin-compose",
  format: ({ dictionary, options }) => {
    const d = collect(dictionary);
    const argb = (h) => {
      const [r, g, b, a] = rgba(h);
      return `Color(0x${[a, r, g, b].map(hex2).join("")})`;
    };
    const L = [];
    const doc = (t, ind) => t.$description && L.push(`${ind}/** ${t.$description} */`);
    const dims = (title, tokens, ind = "    ") => {
      const walk = (node, name, ind) => {
        L.push(`${ind}object ${name} {`);
        for (const t of node.leaves) {
          doc(t, ind + "    ");
          L.push(`${ind}    val ${ident(t.path.at(-1))} = ${num(px(t.$value))}.dp`);
        }
        for (const [g, child] of node.groups) walk(child, pascal(g), ind + "    ");
        L.push(`${ind}}`);
      };
      walk(nest(tokens), title, ind);
    };

    L.push(`// ${HEADER}`, `@file:Suppress("unused", "MagicNumber")`, "", `package ${options.packageName}`, "");
    L.push(
      "import androidx.compose.animation.core.CubicBezierEasing",
      "import androidx.compose.runtime.Immutable",
      "import androidx.compose.ui.graphics.Color",
      "import androidx.compose.ui.text.TextStyle",
      "import androidx.compose.ui.text.font.FontWeight",
      "import androidx.compose.ui.unit.dp",
      "import androidx.compose.ui.unit.sp",
      "",
      "/** 語意色。淺色／深色各一組：DesignTokens.LightColors、DesignTokens.DarkColors。 */",
      "@Immutable",
      "data class DesignTokenColors(",
    );
    for (const c of d.colors) {
      if (c.description) L.push(`    /** ${c.description} */`);
      L.push(`    val ${camel(c.name)}: Color,`);
    }
    L.push(")", "", "object DesignTokens {");
    for (const mode of ["light", "dark"]) {
      L.push(`    val ${pascal(mode)}Colors = DesignTokenColors(`);
      for (const c of d.colors) L.push(`        ${camel(c.name)} = ${argb(c[mode])},`);
      L.push("    )", "");
    }
    dims("Space", d.space);
    L.push("");
    dims("Radius", d.radius);
    L.push("");
    dims("Size", d.size);
    L.push("");
    dims("BorderWidth", d.borderWidth);
    L.push("", "    /** 字級使用 sp，會依系統字級設定縮放。 */", "    object Text {");
    for (const t of d.text) {
      const v = t.$value;
      doc(t, "        ");
      L.push(`        val ${camel(t.path[1])} = TextStyle(fontSize = ${num(px(v.fontSize))}.sp, lineHeight = ${num(px(v.lineHeight))}.sp, fontWeight = FontWeight(${v.fontWeight}))`);
    }
    L.push("    }", "", "    /** 毫秒。 */", "    object Duration {");
    for (const t of d.duration) {
      doc(t, "        ");
      L.push(`        const val ${t.path[1].toUpperCase().replace(/-/g, "_")}: Int = ${num(ms(t.$value))}`);
    }
    L.push("    }", "", "    object Easing {");
    for (const t of d.easing) {
      doc(t, "        ");
      L.push(`        val ${camel(t.path[1])} = CubicBezierEasing(${t.$value.map((n) => `${num(n)}f`).join(", ")})`);
    }
    L.push("    }", "}", "");
    return L.join("\n");
  },
});

// ---------- 執行 ----------

async function build(outDir) {
  const sd = new StyleDictionary({
    source: [path.join(ROOT, "tokens/**/*.json")],
    log: { verbosity: "default", warnings: "error" },
    platforms: {
      web: { transforms: ["name/kebab"], buildPath: `${outDir}/web/`, files: [{ destination: "tokens.css", format: "twitterlike/css-tailwind" }] },
      ios: { transforms: ["name/kebab"], buildPath: `${outDir}/ios/`, files: [{ destination: "DesignTokens.swift", format: "twitterlike/swift" }] },
      android: {
        transforms: ["name/kebab"],
        buildPath: `${outDir}/android/`,
        files: [
          {
            destination: "DesignTokens.kt",
            format: "twitterlike/kotlin-compose",
            options: { packageName: "com.twitterlike.core.designsystem.tokens" },
          },
        ],
      },
    },
  });
  await sd.buildAllPlatforms();
}

async function listFiles(dir, base = dir) {
  const out = [];
  for (const e of await readdir(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) out.push(...(await listFiles(p, base)));
    else out.push(path.relative(base, p));
  }
  return out.sort();
}

const dist = path.join(ROOT, "dist");
if (process.argv.includes("--check")) {
  const tmp = await mkdtemp(path.join(tmpdir(), "design-tokens-"));
  try {
    await build(tmp);
    const [want, have] = [await listFiles(tmp), await listFiles(dist).catch(() => [])];
    const diffs = [...new Set([...want, ...have])];
    const changed = [];
    for (const f of diffs) {
      const [a, b] = await Promise.all([readFile(path.join(tmp, f), "utf8").catch(() => null), readFile(path.join(dist, f), "utf8").catch(() => null)]);
      if (a !== b) changed.push(f);
    }
    if (changed.length) {
      console.error(`dist/ 與 tokens/ 不一致，請執行 pnpm build 並 commit：\n  ${changed.join("\n  ")}`);
      process.exit(1);
    }
    console.log("dist/ 與 tokens/ 一致");
  } finally {
    await rm(tmp, { recursive: true, force: true });
  }
} else {
  await rm(dist, { recursive: true, force: true });
  await build(dist);
}
