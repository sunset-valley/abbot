import { BookOpen, LibraryBig } from "lucide-react";
import { EmptyState } from "@/components/ui/empty-state";

export function LibraryHome() {
  return (
    <EmptyState
      icon={<LibraryBig />}
      title="文档库"
      description="文档库正在开发中（阶段 4）。"
    />
  );
}

export function WikiHome() {
  return (
    <EmptyState
      icon={<BookOpen />}
      title="Wiki"
      description="Wiki 正在开发中（阶段 4）。"
    />
  );
}
