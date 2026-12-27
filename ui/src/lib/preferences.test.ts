import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { DEFAULT_APPEARANCE, readStoredAppearance, saveAppearance } from "./appearance";
import { getLastChannelId, getVolume, saveLastChannelId, saveVolume } from "./player-storage";

const values = new Map<string, string>();
const storage = {
  getItem: (key: string) => values.get(key) ?? null,
  setItem: (key: string, value: string) => values.set(key, value),
};

beforeEach(() => {
  values.clear();
  vi.stubGlobal("window", { localStorage: storage });
  vi.stubGlobal("localStorage", storage);
});
afterEach(() => vi.unstubAllGlobals());

it("keeps the previous instance's appearance, channel and volume isolated", () => {
  values.set("tvgate-player-appearance", "amber");
  values.set("tvgate-player-last-channel-id", "old-channel");
  values.set("tvgate-player-volume", "0.2");
  expect(readStoredAppearance()).toBe(DEFAULT_APPEARANCE);
  expect(getLastChannelId()).toBeNull();
  expect(getVolume()).toBe(1);

  saveAppearance("ocean");
  saveLastChannelId("new-channel");
  saveVolume(0.5);
  expect(readStoredAppearance()).toBe("ocean");
  expect(getLastChannelId()).toBe("new-channel");
  expect(getVolume()).toBe(0.5);
  expect(values.get("tvgate-player-appearance")).toBe("amber");
  expect(values.get("tvgate-player-last-channel-id")).toBe("old-channel");
  expect(values.get("tvgate-player-volume")).toBe("0.2");
});

it.each([
  ["index.html", "tv-shuttle.theme", "tvgate.theme"],
  ["player.html", "tv-shuttle-player-theme", "tvgate-player-theme"],
])("%s applies the shared appearance and its own theme before React loads", (file, themeKey, oldThemeKey) => {
  const html = readFileSync(new URL("../../" + file, import.meta.url), "utf8");
  const script = html.match(/<script>([\s\S]*?)<\/script>/)?.[1];
  if (!script) throw new Error("Missing appearance bootstrap");
  const bootstrap = () => {
    const classes = new Set<string>();
    const classList = { toggle: (name: string, on: boolean) => on ? classes.add(name) : classes.delete(name) };
    runInNewContext(script, {
      document: { documentElement: { classList, dataset: {}, style: {} } },
      window: {}, navigator: { userAgent: "" }, localStorage: storage,
    });
    return classes;
  };

  values.set(oldThemeKey, "dark");
  values.set("tvgate-player-appearance", "rose");
  expect(bootstrap()).toEqual(new Set(["player-theme-" + DEFAULT_APPEARANCE]));
  saveAppearance("slate");
  values.set(themeKey, "dark");
  expect(bootstrap()).toEqual(new Set(["player-theme-slate", "dark"]));
});
