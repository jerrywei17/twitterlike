import { ModerationAction, ReportReason } from "@/gen/twitterlike/moderation/v1/moderation_pb";

// 與後端一致
export const MAX_REPORT_COMMENT = 300;

export const REPORT_REASONS: { value: ReportReason; label: string; description: string }[] = [
  { value: ReportReason.SPAM, label: "垃圾訊息", description: "廣告、詐騙、大量重複的內容。" },
  { value: ReportReason.ABUSE, label: "騷擾或仇恨言論", description: "針對個人的攻擊、霸凌、歧視。" },
  { value: ReportReason.HARMFUL, label: "暴力或有害內容", description: "威脅、鼓勵自我傷害、血腥內容。" },
  { value: ReportReason.IMPERSONATION, label: "冒充他人", description: "假裝成其他人或組織。" },
  { value: ReportReason.OTHER, label: "其他", description: "請在補充說明中描述。" },
];

export function reasonLabel(r: ReportReason): string {
  return REPORT_REASONS.find((x) => x.value === r)?.label ?? "未知";
}

export function actionLabel(a: ModerationAction): string {
  switch (a) {
    case ModerationAction.DISMISS:
      return "不處置";
    case ModerationAction.REMOVE_TWEET:
      return "移除貼文";
    case ModerationAction.SUSPEND_USER:
      return "停權帳號";
    case ModerationAction.UNSUSPEND_USER:
      return "解除停權";
    default:
      return "未知";
  }
}
