// SPDX-License-Identifier: MPL-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { controlVisibility } from "./player-controls-visibility";
import { timelineForControls } from "./seek-track";
import { startTouch, touchIntent } from "../hooks/use-player-touch-gestures";

afterEach(() => { vi.useRealTimers(); });

describe("播放控制", () => {
  it("拖动期间保持显示，松手后重新计时，触摸移动不重置", () => {
    vi.useFakeTimers();
    const change = vi.fn();
    const ui = controlVisibility(300, change);
    ui.revealControls();
    ui.applyScrubbingState(true);
    ui.onPointerExitSurface({ pointerType: "mouse" });
    vi.advanceTimersByTime(400);
    expect(change).not.toHaveBeenCalledWith(false);
    ui.applyScrubbingState(false);
    vi.advanceTimersByTime(200);
    ui.onPointerOverSurface({ pointerType: "touch" });
    vi.advanceTimersByTime(100);
    expect(change).toHaveBeenLastCalledWith(false);
    ui.revealControls();
    ui.clear();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("节目与无节目窗口分别处理越界播放头，无效节目归零", () => {
    const end = new Date(10800000);
    const start = new Date(0);
    const epg = { id: "a", beginsAt: start, endsAt: end };
    expect(timelineForControls(epg, start, 10801, end)).toMatchObject({ elapsedSeconds: 10800, progressPercent: 100 });
    expect(timelineForControls(null, start, 10801, end)).toMatchObject({ elapsedSeconds: 10801, progressPercent: 100 });
    expect(timelineForControls({ ...epg, endsAt: start }, start, 12, end).windowDurationSeconds).toBe(0);
  });

  it("按相对位置分区，阈值、平局、禁用和锁定语义不变", () => {
    const bounds = { width: 80, height: 80, left: 300 };
    expect(startTouch(301, 4, 0, 0, { ...bounds, width: 0 })).toBeNull();
    const left = startTouch(339, 4, 1, 0, bounds)!;
    const right = startTouch(340, 4, 1, 0, bounds)!;
    expect(touchIntent(left, 11, -11, true, true)).toBe("undecided");
    expect(touchIntent(left, 12, -12, true, true)).toBe("scrub");
    expect(touchIntent(left, -12, 1, false, true)).toBe("void");
    expect(touchIntent(left, 0, -12, true, true)).toBe("zap");
    expect(touchIntent(right, 0, -12, true, true)).toBe("level");
    expect(touchIntent(right, 0, -12, true, false)).toBe("zap");
    right.intent = "level";
    expect(touchIntent(right, -70, 1, true, true)).toBe("level");
  });
});
