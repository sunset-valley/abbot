import { MessagesSquare } from "lucide-react";
import { EmptyState } from "@/components/ui/empty-state";

export function ChatHome() {
  return (
    <EmptyState
      icon={<MessagesSquare />}
      title="对话"
      description="房间列表和聊天正在开发中（阶段 3）。"
    />
  );
}
