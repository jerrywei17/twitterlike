import { cn } from "@/lib/cn";

const sizes = { sm: "size-avatar-sm", md: "size-avatar-md", lg: "size-avatar-lg", xl: "size-avatar-xl" } as const;

export function Avatar({
  src,
  name,
  size = "md",
  className,
}: {
  src?: string;
  name: string;
  size?: keyof typeof sizes;
  className?: string;
}) {
  const base = cn("shrink-0 rounded-full bg-muted object-cover", sizes[size], className);
  if (src) {
    // 頭像來源（Google、之後的媒體 CDN）尚未固定，先用 <img>；確定後改 next/image 並設定 remotePatterns。
    // eslint-disable-next-line @next/next/no-img-element
    return <img src={src} alt="" className={base} referrerPolicy="no-referrer" />;
  }
  return (
    <span aria-hidden className={cn(base, "inline-flex items-center justify-center text-body-strong text-muted-foreground")}>
      {name.slice(0, 1).toUpperCase()}
    </span>
  );
}
