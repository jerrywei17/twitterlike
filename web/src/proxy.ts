import { NextResponse, type NextRequest } from "next/server";

const GUEST_ONLY = ["/", "/login", "/signup"];

// 需要登入的頁面：沒有 refresh token cookie 就導向登入頁；已登入時進入登入／註冊頁則導向首頁。
// 只做便宜的檢查，不呼叫後端；token 是否真的有效由之後的 API 請求決定。
export function proxy(req: NextRequest) {
  const signedIn = req.cookies.has("rt");
  if (GUEST_ONLY.includes(req.nextUrl.pathname)) {
    return signedIn ? NextResponse.redirect(new URL("/home", req.url)) : NextResponse.next();
  }
  if (signedIn) return NextResponse.next();
  const url = new URL("/login", req.url);
  url.searchParams.set("next", req.nextUrl.pathname + req.nextUrl.search);
  return NextResponse.redirect(url);
}

export const config = {
  matcher: ["/", "/login", "/signup", "/home/:path*", "/notifications/:path*", "/settings/:path*", "/verify-email/:path*"],
};
