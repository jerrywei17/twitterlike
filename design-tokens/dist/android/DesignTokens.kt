// 由 twitterlike/design-tokens v0.1.1 產生，請勿手動修改。
@file:Suppress("unused", "MagicNumber")

package com.twitterlike.core.designsystem.tokens

import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** 語意色。淺色／深色各一組：DesignTokens.LightColors、DesignTokens.DarkColors。 */
@Immutable
data class DesignTokenColors(
    /** 頁面底色 */
    val background: Color,
    /** 主要文字 */
    val foreground: Color,
    /** 次要底色：hover、骨架、輸入框底 */
    val muted: Color,
    /** 次要文字：時間、handle、計數 */
    val mutedForeground: Color,
    val card: Color,
    val cardForeground: Color,
    /** 選單、popover、對話框 */
    val popover: Color,
    val popoverForeground: Color,
    /** 分隔線、貼文之間的線 */
    val border: Color,
    /** 輸入框外框 */
    val input: Color,
    /** 鍵盤 focus 外框 */
    val ring: Color,
    /** 主要按鈕（發文、追蹤） */
    val primary: Color,
    val primaryForeground: Color,
    /** 次要按鈕 */
    val secondary: Color,
    val secondaryForeground: Color,
    /** 選取、hover 的品牌色淡底 */
    val accent: Color,
    val accentForeground: Color,
    /** 刪除、錯誤 */
    val destructive: Color,
    val destructiveForeground: Color,
    val success: Color,
    val warning: Color,
    /** 連結、@提及 */
    val link: Color,
    /** 已按讚的圖示與計數 */
    val like: Color,
    /** 已轉推的圖示與計數 */
    val retweet: Color,
    /** 對話框背後的遮罩 */
    val overlay: Color,
    /** 疊在圖片、影片上的標籤底色（例如 GIF）；兩種模式相同，因為底下是照片 */
    val mediaBadge: Color,
    /** 疊在圖片、影片上的文字與圖示 */
    val mediaBadgeForeground: Color,
)

object DesignTokens {
    val LightColors = DesignTokenColors(
        background = Color(0xFFFFFFFF),
        foreground = Color(0xFF0E1014),
        muted = Color(0xFFECEEF2),
        mutedForeground = Color(0xFF616B7A),
        card = Color(0xFFFFFFFF),
        cardForeground = Color(0xFF0E1014),
        popover = Color(0xFFFFFFFF),
        popoverForeground = Color(0xFF0E1014),
        border = Color(0xFFDDE1E7),
        input = Color(0xFFC3C9D2),
        ring = Color(0xFF6A55F2),
        primary = Color(0xFF5A3FE0),
        primaryForeground = Color(0xFFFFFFFF),
        secondary = Color(0xFFECEEF2),
        secondaryForeground = Color(0xFF0E1014),
        accent = Color(0xFFF1F0FF),
        accentForeground = Color(0xFF4A31BF),
        destructive = Color(0xFFCF2C26),
        destructiveForeground = Color(0xFFFFFFFF),
        success = Color(0xFF0D8459),
        warning = Color(0xFF8A5A03),
        link = Color(0xFF5A3FE0),
        like = Color(0xFFC42A63),
        retweet = Color(0xFF0D8459),
        overlay = Color(0x660E1014),
        mediaBadge = Color(0xB30E1014),
        mediaBadgeForeground = Color(0xFFFFFFFF),
    )

    val DarkColors = DesignTokenColors(
        background = Color(0xFF0E1014),
        foreground = Color(0xFFF6F7F9),
        muted = Color(0xFF181B21),
        mutedForeground = Color(0xFF9AA3B0),
        card = Color(0xFF0E1014),
        cardForeground = Color(0xFFF6F7F9),
        popover = Color(0xFF181B21),
        popoverForeground = Color(0xFFF6F7F9),
        border = Color(0xFF272C34),
        input = Color(0xFF3A414C),
        ring = Color(0xFF8577FB),
        primary = Color(0xFF6A55F2),
        primaryForeground = Color(0xFFFFFFFF),
        secondary = Color(0xFF272C34),
        secondaryForeground = Color(0xFFF6F7F9),
        accent = Color(0xFF1F1747),
        accentForeground = Color(0xFFCBC7FF),
        destructive = Color(0xFFEC4640),
        destructiveForeground = Color(0xFF0E1014),
        success = Color(0xFF36C98C),
        warning = Color(0xFFF5B83D),
        link = Color(0xFF8577FB),
        like = Color(0xFFF6649A),
        retweet = Color(0xFF36C98C),
        overlay = Color(0x665B667A),
        mediaBadge = Color(0xB30E1014),
        mediaBadgeForeground = Color(0xFFFFFFFF),
    )

    object Space {
        val x0 = 0.dp
        val x1 = 4.dp
        val x2 = 8.dp
        val x3 = 12.dp
        val x4 = 16.dp
        val x5 = 20.dp
        val x6 = 24.dp
        val x8 = 32.dp
        val x10 = 40.dp
        val x12 = 48.dp
        val x16 = 64.dp
    }

    object Radius {
        val none = 0.dp
        val sm = 4.dp
        val md = 8.dp
        val lg = 12.dp
        val xl = 16.dp
        /** 膠囊形按鈕、頭像 */
        val full = 9999.dp
    }

    object Size {
        object Avatar {
            /** 通知、清單中的小頭像 */
            val sm = 32.dp
            /** 貼文列表 */
            val md = 40.dp
            val lg = 48.dp
            /** 個人頁 */
            val xl = 96.dp
        }
        object Icon {
            val sm = 16.dp
            /** 貼文操作列（回覆、轉推、讚） */
            val md = 20.dp
            /** 導覽列 */
            val lg = 24.dp
        }
    }

    object BorderWidth {
        val thin = 1.dp
        val thick = 2.dp
    }

    /** 字級使用 sp，會依系統字級設定縮放。 */
    object Text {
        /** 個人頁名稱等大標 */
        val display = TextStyle(fontSize = 31.sp, lineHeight = 36.sp, fontWeight = FontWeight(800))
        val headline = TextStyle(fontSize = 23.sp, lineHeight = 28.sp, fontWeight = FontWeight(800))
        /** 頁面標題列 */
        val title = TextStyle(fontSize = 20.sp, lineHeight = 24.sp, fontWeight = FontWeight(700))
        /** 單則貼文頁的主貼文內文 */
        val bodyLg = TextStyle(fontSize = 17.sp, lineHeight = 24.sp, fontWeight = FontWeight(400))
        /** 貼文內文、一般文字 */
        val body = TextStyle(fontSize = 15.sp, lineHeight = 20.sp, fontWeight = FontWeight(400))
        /** 顯示名稱 */
        val bodyStrong = TextStyle(fontSize = 15.sp, lineHeight = 20.sp, fontWeight = FontWeight(700))
        /** 按鈕、分頁籤 */
        val label = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight(500))
        val bodySm = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight(400))
        /** 時間、輔助說明 */
        val caption = TextStyle(fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight(400))
    }

    /** 毫秒。 */
    object Duration {
        /** 按讚、切換等即時回饋 */
        const val FAST: Int = 100
        /** 選單、popover 出現 */
        const val NORMAL: Int = 200
        /** 對話框、頁面層級轉場 */
        const val SLOW: Int = 300
    }

    object Easing {
        val standard = CubicBezierEasing(0.2f, 0f, 0f, 1f)
        /** 進場 */
        val decelerate = CubicBezierEasing(0f, 0f, 0f, 1f)
        /** 退場 */
        val accelerate = CubicBezierEasing(0.3f, 0f, 1f, 1f)
    }
}
