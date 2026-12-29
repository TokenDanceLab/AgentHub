import type { Language } from "./dictionaries";
import { localizedPath } from "./routes";

export interface LocalizedAlternates {
  canonical: string;
  languages: Record<"x-default" | "en" | "zh-CN", string>;
}

export function localizedAlternates(lang: Language, path = ""): LocalizedAlternates {
  return {
    canonical: localizedPath(lang, path),
    languages: {
      "x-default": localizedPath("en", path),
      "en": localizedPath("en", path),
      "zh-CN": localizedPath("zh", path),
    },
  };
}
