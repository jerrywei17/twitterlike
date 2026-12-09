import { clsx, type ClassValue } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// tokens.css 自訂了字級名稱（text-body、text-caption…），要告訴 tailwind-merge 它們是字級而不是顏色，
// 否則 cn("text-body", "text-muted-foreground") 會把其中一個當成衝突移除。
const twMerge = extendTailwindMerge({
  extend: {
    classGroups: {
      "font-size": [{ text: ["display", "headline", "title", "body-lg", "body", "body-strong", "label", "body-sm", "caption"] }],
    },
  },
});

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}
