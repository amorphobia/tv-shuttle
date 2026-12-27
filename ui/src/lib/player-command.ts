// SPDX-License-Identifier: MPL-2.0
const directions = new Map<string, "prev" | "next" | "back" | "forward">([
  ["ArrowUp", "prev"], ["PageDown", "prev"], ["ChannelDown", "prev"],
  ["ArrowDown", "next"], ["PageUp", "next"], ["ChannelUp", "next"],
  ["ArrowLeft", "back"], ["ArrowRight", "forward"],
] as const);

/** Preserve native activation of a focused button. Escape unwinds one layer per press. */
export function playerCommand(key: string, bodyFocus: boolean, hasNumber: boolean) {
  if (key === "Escape") return !bodyFocus ? "blur" : hasNumber ? "discard" : "controls";
  if (key === "Enter") return hasNumber ? "tune" : bodyFocus ? "sidebar" : undefined;
  if (key === " ") return bodyFocus ? "play" : undefined;
  if (key.toLowerCase() === "m") return "mute";
  if (key.toLowerCase() === "f") return "fullscreen";
  return directions.get(key);
}
