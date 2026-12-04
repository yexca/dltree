import i18n from "i18next";
import { initReactI18next } from "react-i18next";

import en from "@/i18n/en.json";

export const resources = { en: { translation: en } } as const;

void i18n.use(initReactI18next).init({
  resources,
  lng: "en",
  fallbackLng: "en",
  interpolation: { escapeValue: false },
  returnNull: false,
});

/** The active UI language, for Intl formatters. */
export function locale(): string {
  return i18n.language || "en";
}

export default i18n;
