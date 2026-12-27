// SPDX-License-Identifier: MPL-2.0
import { expect, it } from "vitest";
import { playerCommand } from "./player-command";

it("preserves button activation and unwinds focus before channel entry", () => {
  expect(playerCommand(" ", false, false)).toBeUndefined();
  expect(playerCommand("Enter", false, false)).toBeUndefined();
  expect(playerCommand("Enter", false, true)).toBe("tune");
  expect(playerCommand("Enter", true, false)).toBe("sidebar");
  expect(playerCommand("Escape", false, true)).toBe("blur");
  expect(playerCommand("Escape", true, true)).toBe("discard");
  expect(playerCommand("Escape", true, false)).toBe("controls");
});

it("keeps remote channel navigation separate from timeline navigation", () => {
  for (const key of ["ChannelUp", "ArrowDown", "PageUp"]) expect(playerCommand(key, true, false)).toBe("next");
  for (const key of ["ChannelDown", "ArrowUp", "PageDown"]) expect(playerCommand(key, true, false)).toBe("prev");
  expect(playerCommand("ArrowLeft", true, false)).toBe("back");
  expect(playerCommand("ArrowRight", true, false)).toBe("forward");
  expect(playerCommand("F", false, true)).toBe("fullscreen");
  expect(playerCommand("m", true, false)).toBe("mute");
  expect(playerCommand("Shift", true, false)).toBeUndefined();
});
