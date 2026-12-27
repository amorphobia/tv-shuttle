// SPDX-License-Identifier: MPL-2.0
import { describe, expect, it, vi } from "vitest";
import { SeekTrack } from "./seek-track";

function controls() {
  const track = new SeekTrack();
  const capture = new Set<number>();
  const rect = { left: 40, width: 200 };
  const element = {
    getBoundingClientRect: () => rect,
    setPointerCapture: (id: number) => capture.add(id),
    hasPointerCapture: (id: number) => capture.has(id),
    releasePointerCapture: (id: number) => capture.delete(id),
  } as unknown as HTMLDivElement;
  const preventDefault = vi.fn();
  const send = (type: string, options: Partial<Parameters<SeekTrack["handle"]>[0]> = {}) =>
    track.handle({ type, currentTarget: element, pointerId: 0, clientX: 90, isPrimary: true,
      pointerType: "mouse", button: 0, preventDefault, ...options });
  return { send, track, rect, capture, preventDefault };
}

describe("进度轨道", () => {
  it("悬停不捕获指针，触屏不悬停", () => {
    const { send, capture, preventDefault } = controls();
    expect(send("pointermove")).toEqual({ kind: "hover", ratio: 0.25 });
    expect(send("pointerleave")).toEqual({ kind: "clear" });
    expect(send("pointermove", { pointerType: "touch" })).toBeNull();
    expect(capture.size).toBe(0);
    expect(preventDefault).not.toHaveBeenCalled();
  });

  it("右键、副指针、不可测量的轨道皆不启动拖动", () => {
    const { send, rect, track } = controls();
    expect(send("pointerdown", { button: 2 })).toBeNull();
    expect(send("pointerdown", { isPrimary: false })).toBeNull();
    rect.width = 0;
    expect(send("pointerdown")).toBeNull();
    expect(track.dragging).toBe(false);
  });

  it("捕获期间只响应原指针，松手以最新几何位置提交一次", () => {
    const { send, rect, capture } = controls();
    expect(send("pointerdown", { clientX: 5 })).toEqual({ kind: "drag", ratio: 0 });
    expect(capture.has(0)).toBe(true);
    expect(send("pointerdown", { pointerId: 2 })).toBeNull();
    expect(send("pointerup", { pointerId: 2 })).toBeNull();
    expect(send("pointerleave")).toBeNull();
    expect(send("pointermove", { clientX: 300 })).toEqual({ kind: "drag", ratio: 1 });
    rect.width = 100;
    expect(send("pointerup")).toEqual({ kind: "seek", ratio: 0.5 });
    expect(send("lostpointercapture")).toBeNull();
    expect(send("pointerup")).toBeNull();
    expect(capture.size).toBe(0);
  });

  it.each(["lostpointercapture", "pointercancel", "pointerup"])("%s 时轨道消失只复位，不提交无效位置", (type) => {
    const { send, rect, capture, track } = controls();
    send("pointerdown", { pointerType: "touch" });
    rect.width = 0;
    expect(send(type)).toEqual({ kind: "clear" });
    expect(capture.size).toBe(0);
    expect(track.dragging).toBe(false);
  });

  it("能力改变时允许主动取消", () => {
    const { send, track, capture } = controls();
    send("pointerdown");
    track.cancel();
    expect(send("pointerup")).toBeNull();
    expect(capture.size).toBe(0);
  });
});
