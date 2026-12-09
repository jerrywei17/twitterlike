// 由 twitterlike/design-tokens v0.2.0 產生，請勿手動修改。
// swiftlint:disable all
import SwiftUI
import UIKit

public enum DesignTokens {
    /// 語意色，自動依淺色／深色模式切換。
    public enum Color {
        /// 頁面底色
        public static let background = SwiftUI.Color(uiColor: .designToken(light: 0xFFFFFFFF, dark: 0x0E1014FF))
        /// 主要文字
        public static let foreground = SwiftUI.Color(uiColor: .designToken(light: 0x0E1014FF, dark: 0xF6F7F9FF))
        /// 次要底色：hover、骨架、輸入框底
        public static let muted = SwiftUI.Color(uiColor: .designToken(light: 0xECEEF2FF, dark: 0x181B21FF))
        /// 次要文字：時間、handle、計數
        public static let mutedForeground = SwiftUI.Color(uiColor: .designToken(light: 0x616B7AFF, dark: 0x9AA3B0FF))
        public static let card = SwiftUI.Color(uiColor: .designToken(light: 0xFFFFFFFF, dark: 0x0E1014FF))
        public static let cardForeground = SwiftUI.Color(uiColor: .designToken(light: 0x0E1014FF, dark: 0xF6F7F9FF))
        /// 選單、popover、對話框
        public static let popover = SwiftUI.Color(uiColor: .designToken(light: 0xFFFFFFFF, dark: 0x181B21FF))
        public static let popoverForeground = SwiftUI.Color(uiColor: .designToken(light: 0x0E1014FF, dark: 0xF6F7F9FF))
        /// 分隔線、貼文之間的線
        public static let border = SwiftUI.Color(uiColor: .designToken(light: 0xDDE1E7FF, dark: 0x272C34FF))
        /// 輸入框外框
        public static let input = SwiftUI.Color(uiColor: .designToken(light: 0xC3C9D2FF, dark: 0x3A414CFF))
        /// 鍵盤 focus 外框
        public static let ring = SwiftUI.Color(uiColor: .designToken(light: 0x6A55F2FF, dark: 0x8577FBFF))
        /// 主要按鈕（發文、追蹤）
        public static let primary = SwiftUI.Color(uiColor: .designToken(light: 0x5A3FE0FF, dark: 0x6A55F2FF))
        public static let primaryForeground = SwiftUI.Color(uiColor: .designToken(light: 0xFFFFFFFF, dark: 0xFFFFFFFF))
        /// 次要按鈕
        public static let secondary = SwiftUI.Color(uiColor: .designToken(light: 0xECEEF2FF, dark: 0x272C34FF))
        public static let secondaryForeground = SwiftUI.Color(uiColor: .designToken(light: 0x0E1014FF, dark: 0xF6F7F9FF))
        /// 選取、hover 的品牌色淡底
        public static let accent = SwiftUI.Color(uiColor: .designToken(light: 0xF1F0FFFF, dark: 0x1F1747FF))
        public static let accentForeground = SwiftUI.Color(uiColor: .designToken(light: 0x4A31BFFF, dark: 0xCBC7FFFF))
        /// 刪除、錯誤
        public static let destructive = SwiftUI.Color(uiColor: .designToken(light: 0xCF2C26FF, dark: 0xEC4640FF))
        public static let destructiveForeground = SwiftUI.Color(uiColor: .designToken(light: 0xFFFFFFFF, dark: 0x0E1014FF))
        public static let success = SwiftUI.Color(uiColor: .designToken(light: 0x0D8459FF, dark: 0x36C98CFF))
        public static let warning = SwiftUI.Color(uiColor: .designToken(light: 0x8A5A03FF, dark: 0xF5B83DFF))
        /// 連結、@提及
        public static let link = SwiftUI.Color(uiColor: .designToken(light: 0x5A3FE0FF, dark: 0x8577FBFF))
        /// 已按讚的圖示與計數
        public static let like = SwiftUI.Color(uiColor: .designToken(light: 0xC42A63FF, dark: 0xF6649AFF))
        /// 已轉推的圖示與計數
        public static let retweet = SwiftUI.Color(uiColor: .designToken(light: 0x0D8459FF, dark: 0x36C98CFF))
        /// 對話框背後的遮罩
        public static let overlay = SwiftUI.Color(uiColor: .designToken(light: 0x0E101466, dark: 0x5B667A66))
        /// 疊在圖片、影片上的標籤底色（例如 GIF）；兩種模式相同，因為底下是照片
        public static let mediaBadge = SwiftUI.Color(uiColor: .designToken(light: 0x0E1014B3, dark: 0x0E1014B3))
        /// 疊在圖片、影片上的文字與圖示
        public static let mediaBadgeForeground = SwiftUI.Color(uiColor: .designToken(light: 0xFFFFFFFF, dark: 0xFFFFFFFF))
    }

    public enum Space {
        public static let x0: CGFloat = 0
        public static let x1: CGFloat = 4
        public static let x2: CGFloat = 8
        public static let x3: CGFloat = 12
        public static let x4: CGFloat = 16
        public static let x5: CGFloat = 20
        public static let x6: CGFloat = 24
        public static let x8: CGFloat = 32
        public static let x10: CGFloat = 40
        public static let x12: CGFloat = 48
        public static let x16: CGFloat = 64
    }

    public enum Radius {
        public static let none: CGFloat = 0
        public static let sm: CGFloat = 4
        public static let md: CGFloat = 8
        public static let lg: CGFloat = 12
        public static let xl: CGFloat = 16
        /// 膠囊形按鈕、頭像
        public static let full: CGFloat = 9999
    }

    public enum Size {
        public enum Avatar {
            /// 通知、清單中的小頭像
            public static let sm: CGFloat = 32
            /// 貼文列表
            public static let md: CGFloat = 40
            public static let lg: CGFloat = 48
            /// 個人頁
            public static let xl: CGFloat = 96
        }
        public enum Icon {
            public static let sm: CGFloat = 16
            /// 貼文操作列（回覆、轉推、讚）
            public static let md: CGFloat = 20
            /// 導覽列
            public static let lg: CGFloat = 24
        }
    }

    public enum BorderWidth {
        public static let thin: CGFloat = 1
        public static let thick: CGFloat = 2
    }

    /// 基準字級（pt）；使用時以 UIFontMetrics 依 Dynamic Type 縮放。
    public enum Text {
        /// 個人頁名稱等大標
        public static let display = DesignTokenTextStyle(size: 31, lineHeight: 36, weight: 800)
        public static let headline = DesignTokenTextStyle(size: 23, lineHeight: 28, weight: 800)
        /// 頁面標題列
        public static let title = DesignTokenTextStyle(size: 20, lineHeight: 24, weight: 700)
        /// 單則貼文頁的主貼文內文
        public static let bodyLg = DesignTokenTextStyle(size: 17, lineHeight: 24, weight: 400)
        /// 貼文內文、一般文字
        public static let body = DesignTokenTextStyle(size: 15, lineHeight: 20, weight: 400)
        /// 顯示名稱
        public static let bodyStrong = DesignTokenTextStyle(size: 15, lineHeight: 20, weight: 700)
        /// 按鈕、分頁籤
        public static let label = DesignTokenTextStyle(size: 14, lineHeight: 20, weight: 500)
        public static let bodySm = DesignTokenTextStyle(size: 14, lineHeight: 20, weight: 400)
        /// 時間、輔助說明
        public static let caption = DesignTokenTextStyle(size: 12, lineHeight: 16, weight: 400)
    }

    /// 秒。
    public enum Duration {
        /// 按讚、切換等即時回饋
        public static let fast: TimeInterval = 0.1
        /// 選單、popover 出現
        public static let normal: TimeInterval = 0.2
        /// 對話框、頁面層級轉場
        public static let slow: TimeInterval = 0.3
    }

    public enum Easing {
        public static let standard = DesignTokenCubicBezier(x1: 0.2, y1: 0, x2: 0, y2: 1)
        /// 進場
        public static let decelerate = DesignTokenCubicBezier(x1: 0, y1: 0, x2: 0, y2: 1)
        /// 退場
        public static let accelerate = DesignTokenCubicBezier(x1: 0.3, y1: 0, x2: 1, y2: 1)
    }
}

public struct DesignTokenTextStyle: Sendable, Hashable {
    public let size: CGFloat
    public let lineHeight: CGFloat
    /// CSS 數值（400、700…）
    public let weight: Int

    public var fontWeight: Font.Weight {
        switch weight {
        case ..<350: return .light
        case ..<450: return .regular
        case ..<550: return .medium
        case ..<650: return .semibold
        case ..<750: return .bold
        case ..<850: return .heavy
        default: return .black
        }
    }
}

public struct DesignTokenCubicBezier: Sendable, Hashable {
    public let x1: Double, y1: Double, x2: Double, y2: Double

    public func animation(duration: TimeInterval) -> Animation {
        .timingCurve(x1, y1, x2, y2, duration: duration)
    }
}

private extension UIColor {
    static func designToken(light: UInt32, dark: UInt32) -> UIColor {
        UIColor { $0.userInterfaceStyle == .dark ? UIColor(rgba: dark) : UIColor(rgba: light) }
    }

    convenience init(rgba: UInt32) {
        self.init(
            red: CGFloat((rgba >> 24) & 0xFF) / 255,
            green: CGFloat((rgba >> 16) & 0xFF) / 255,
            blue: CGFloat((rgba >> 8) & 0xFF) / 255,
            alpha: CGFloat(rgba & 0xFF) / 255
        )
    }
}
