// SPDX-License-Identifier: MPL-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { PCMAudioPlayer } from "./pcm-audio-player";

class TestAudioContext {
  state = "suspended";
  currentTime = 0;
  sampleRate = 48000;
  onstatechange: (() => void) | null = null;
  createGain() {
    return {
      connect: vi.fn(),
      disconnect: vi.fn(),
      gain: { value: 1, cancelScheduledValues: vi.fn(), setValueAtTime: vi.fn(), linearRampToValueAtTime: vi.fn() },
    };
  }
  close = vi.fn();
  change(next: string) {
    this.state = next;
    this.onstatechange?.();
  }
}

async function scenario() {
  vi.useFakeTimers();
  const page = Object.assign(new EventTarget(), { visibilityState: "visible" });
  vi.stubGlobal("document", page);
  vi.stubGlobal("AudioContext", TestAudioContext);
  vi.stubGlobal("HTMLMediaElement", { HAVE_FUTURE_DATA: 3 });
  const video = Object.assign(new EventTarget(), {
    volume: 1, muted: false, currentTime: 36.25, paused: false, seeking: false, readyState: 4,
  });
  const player = new PCMAudioPlayer({ clock: () => video.currentTime, outputChannels: 2 });
  await player.init();
  player.attachVideo(video as unknown as HTMLVideoElement);
  // 通过真实 onstatechange 驱动播放器，替换末端音频输出，避免依赖设备与计时抖动。
  const engine = player as unknown as {
    audioCtx: TestAudioContext;
    clockState: string;
    feedCursorSec: number | null;
    autoplaySuspendedNotified: boolean;
    pending: unknown[];
    pump: () => void;
    resyncFromBuffer: (target: number) => boolean;
  };
  const pump = vi.spyOn(engine, "pump").mockImplementation(() => {});
  const anchor = vi.spyOn(engine, "resyncFromBuffer").mockReturnValue(true);
  engine.feedCursorSec = 38;
  engine.pending.push({});
  engine.autoplaySuspendedNotified = true;
  return { ctx: engine.audioCtx, engine, pump, anchor, video, page, player };
}

afterEach(() => {
  vi.clearAllTimers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("PCM 音频上下文恢复", () => {
  it("前台挂起弃用旧排程，正常激活按最新视频位置重建", async () => {
    const { ctx, engine, anchor, video } = await scenario();
    ctx.change("suspended");
    expect(engine.pending).toHaveLength(0);
    expect(engine.feedCursorSec).toBeNull();
    expect(engine.clockState).toBe("active");
    video.currentTime = 41;
    ctx.change("running");
    expect(engine.autoplaySuspendedNotified).toBe(false);
    expect(anchor).toHaveBeenCalledWith(41);
  });

  it("页面仍可见时的系统中断必须等待视频时钟恢复", async () => {
    const { ctx, engine, pump, anchor } = await scenario();
    ctx.change("interrupted");
    expect(engine.clockState).toBe("background");
    expect(engine.pending).toHaveLength(0);
    ctx.change("running");
    expect(engine.clockState).toBe("recovering");
    expect(pump).toHaveBeenCalledOnce();
    expect(anchor).not.toHaveBeenCalled();
  });

  it.each(["suspended", "interrupted"])("后台 %s 保留游标与队列，即使 visibilitychange 尚未派发", async (event) => {
    const { ctx, engine, page, pump, anchor } = await scenario();
    page.visibilityState = "hidden";
    ctx.change(event);
    ctx.change("running");
    expect(engine.clockState).toBe("background");
    expect(engine.feedCursorSec).toBe(38);
    expect(engine.pending).toHaveLength(1);
    expect(pump).toHaveBeenCalledOnce();
    expect(anchor).not.toHaveBeenCalled();
  });

  it("暂停时不开始排程，旧实例迟到的通知也不能触发排程", async () => {
    const { ctx, video, player, pump, anchor } = await scenario();
    const oldHandler = ctx.onstatechange;
    video.paused = true;
    ctx.change("running");
    video.paused = false;
    await player.destroy();
    oldHandler?.();
    expect(pump).not.toHaveBeenCalled();
    expect(anchor).not.toHaveBeenCalled();
  });
});
