import { MessagesSquare } from "lucide-react";
import { EmptyState } from "@/components/ui/empty-state";
import { t } from "@/i18n";

export function ChatHome() {
  return (
    <EmptyState
      icon={<MessagesSquare />}
      title={t("nav.rooms")}
      description={t("placeholder.rooms")}
    />
  );
}
