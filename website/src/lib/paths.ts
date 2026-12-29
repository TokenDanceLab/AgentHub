import type { Language } from "@/i18n/dictionaries";
import { localizedPath } from "@/i18n/routes";

export function agentHubInstallPath(language: Language): string {
  return localizedPath(language, "docs/installation");
}
