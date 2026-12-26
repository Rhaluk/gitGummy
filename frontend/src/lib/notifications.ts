export type GitHubNotification = {
  id: string;
  unread: boolean;
  reason: string;
  kind: string;
  title: string;
  repo: string;
  webUrl: string;
  updatedAt: number;
};

export type ActivityLevel = "success" | "info" | "error";

export type ActivityNotification = {
  id: number;
  level: ActivityLevel;
  title: string;
  detail?: string;
  repo?: string;
  time: number;
  unread: boolean;
};

export type ToastItem = {
  id: number;
  level: ActivityLevel;
  title: string;
  detail?: string;
  actionLabel?: string;
  onAction?: () => void;
};

const REASON_LABELS: Record<string, string> = {
  assign: "Assigned",
  approval_requested: "Approval requested",
  author: "Author",
  ci_activity: "CI activity",
  comment: "Comment",
  invitation: "Invitation",
  manual: "Manual",
  member_feature_requested: "Feature requested",
  mention: "Mentioned",
  review_requested: "Review requested",
  security_advisory_credit: "Security advisory",
  security_alert: "Security alert",
  state_change: "State changed",
  subscribed: "Subscribed",
  team_mention: "Team mentioned",
};

export function formatNotificationReason(reason: string): string {
  if (!reason) return "";
  if (REASON_LABELS[reason]) return REASON_LABELS[reason];
  const spaced = reason.replaceAll("_", " ");
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}
