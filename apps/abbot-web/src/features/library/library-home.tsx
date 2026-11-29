import { BookOpen, LibraryBig } from "lucide-react";
import { EmptyState } from "@/components/ui/empty-state";
import { t } from "@/i18n";

export function LibraryHome() {
  return (
    <EmptyState
      icon={<LibraryBig />}
      title={t("nav.library")}
      description={t("placeholder.library")}
    />
  );
}

export function WikiHome() {
  return (
    <EmptyState
      icon={<BookOpen />}
      title="Wiki"
      description={t("placeholder.wiki")}
    />
  );
}
