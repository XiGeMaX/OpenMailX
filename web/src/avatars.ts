import type { Component } from "vue";
import {
  BookOpen,
  Coffee,
  Compass,
  Heart,
  Rocket,
  ShieldCheck,
  Sparkles,
  Star,
} from "lucide-vue-next";

/** Preset avatars a member can pick without uploading an image. */
export const AVATAR_PRESETS: { id: string; icon: Component }[] = [
  { id: "star", icon: Star },
  { id: "shield", icon: ShieldCheck },
  { id: "rocket", icon: Rocket },
  { id: "book", icon: BookOpen },
  { id: "heart", icon: Heart },
  { id: "coffee", icon: Coffee },
  { id: "sparkles", icon: Sparkles },
  { id: "compass", icon: Compass },
];

const PRESET_PREFIX = "preset:";

export function avatarPresetValue(id: string): string {
  return `${PRESET_PREFIX}${id}`;
}

export function avatarPresetIcon(value?: string): Component | undefined {
  if (!value || !value.startsWith(PRESET_PREFIX)) return undefined;
  const id = value.slice(PRESET_PREFIX.length);
  return AVATAR_PRESETS.find((preset) => preset.id === id)?.icon;
}

export function avatarImageSource(value?: string): string {
  return value && value.startsWith("data:image/") ? value : "";
}
