import { i18n } from "./i18n";

function activeLocale(): string {
  return i18n.global.locale.value;
}

export function relativeTime(value: string): string {
  const date = new Date(value);
  const now = new Date();
  const seconds = Math.round((date.getTime() - now.getTime()) / 1000);
  const formatter = new Intl.RelativeTimeFormat(activeLocale(), { numeric: "auto", style: "narrow" });
  if (Math.abs(seconds) < 60) return formatter.format(seconds, "second");
  const minutes = Math.round(seconds / 60);
  if (Math.abs(minutes) < 60) return formatter.format(minutes, "minute");
  const hours = Math.round(minutes / 60);
  if (Math.abs(hours) < 24) return formatter.format(hours, "hour");
  const days = Math.round(hours / 24);
  if (Math.abs(days) < 7) return formatter.format(days, "day");
  return new Intl.DateTimeFormat(activeLocale(), {
    year: date.getFullYear() === now.getFullYear() ? undefined : "numeric",
    month: "short",
    day: "numeric",
  }).format(date);
}

export function fullDate(value: string): string {
  return new Intl.DateTimeFormat(activeLocale(), {
    year: "numeric",
    month: "long",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }).format(new Date(value));
}

export function shortTime(value: string): string {
  return new Intl.DateTimeFormat(activeLocale(), { hour: "2-digit", minute: "2-digit" }).format(new Date(value));
}

export function shortDate(value: Date | string, includeYear = false): string {
  return new Intl.DateTimeFormat(activeLocale(), {
    ...(includeYear ? { year: "numeric" as const } : {}),
    month: "short",
    day: "numeric",
  }).format(typeof value === "string" ? new Date(value) : value);
}

export function dateTime(value: Date | string): string {
  return new Intl.DateTimeFormat(activeLocale(), {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }).format(typeof value === "string" ? new Date(value) : value);
}

export function formatNumber(value: number): string {
  return new Intl.NumberFormat(activeLocale()).format(value);
}

export function formatList(values: string[]): string {
  return new Intl.ListFormat(activeLocale(), { style: "short", type: "conjunction" }).format(values);
}

export function formatRelativeTime(value: Date | string, amount: number, unit: Intl.RelativeTimeFormatUnit): string {
  return new Intl.RelativeTimeFormat(activeLocale(), { numeric: "auto", style: "long" }).format(amount, unit);
}

export function initials(name: string): string {
  const trimmed = name.trim();
  if (!trimmed) return "?";
  const words = trimmed.split(/\s+/);
  if (words.length > 1) return (words[0][0] + words[words.length - 1][0]).toUpperCase();
  return Array.from(trimmed).slice(0, 2).join("").toUpperCase();
}

export function avatarTone(seed: string): number {
  let total = 0;
  for (const character of seed) total = (total * 31 + character.charCodeAt(0)) % 7;
  return Math.abs(total);
}

export function fileSize(bytes: number): string {
  if (bytes < 1024) {
    return new Intl.NumberFormat(activeLocale(), {
      style: "unit",
      unit: "byte",
      unitDisplay: "narrow",
      maximumFractionDigits: 0,
    }).format(bytes);
  }
  if (bytes < 1024 * 1024) {
    return new Intl.NumberFormat(activeLocale(), {
      style: "unit",
      unit: "kilobyte",
      unitDisplay: "narrow",
      maximumFractionDigits: 0,
    }).format(bytes / 1024);
  }
  return new Intl.NumberFormat(activeLocale(), {
    style: "unit",
    unit: "megabyte",
    unitDisplay: "narrow",
    maximumFractionDigits: 1,
  }).format(bytes / (1024 * 1024));
}

export function isoDate(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}
