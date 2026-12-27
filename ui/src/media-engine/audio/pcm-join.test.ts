// SPDX-License-Identifier: MPL-2.0
import { describe, expect, it, vi } from "vitest";
import { OutputChain } from "./output-chain";
import { afterCursor, PCM_GAP_SNAP_SEC, type BufferedPcm } from "./pcm-stream-buffer";

describe("排程中的交错 PCM", () => {
  const chunk: BufferedPcm = {
    startSec: 4, endSec: 4.04, channels: 2, sampleRate: 100,
    samples: new Float32Array([0, 1, 2, 3, 4, 5, 6, 7]),
  };
  it("只能在完整声道帧处分割，整个块过期时丢弃", () => {
    const result = afterCursor(chunk, 4.021);
    expect(result?.startSec).toBeCloseTo(4.02);
    expect(result?.samples).toEqual(chunk.samples.slice(4));
    expect(afterCursor(chunk, 4.04)).toBeNull();
    expect(afterCursor(chunk, 3.998, PCM_GAP_SNAP_SEC)).toBe(chunk);
    expect(afterCursor(chunk, 3)?.endSec).toBeCloseTo(3.04);
  });

  it("重启只给首块淡入，所有声道共用增益，不修改解码缓存", () => {
    const audio: Float32Array[][] = [];
    const ctx = {
      currentTime: 1,
      createBuffer(channels: number, frames: number, rate: number) {
        const planes = Array.from({ length: channels }, () => new Float32Array(frames));
        audio.push(planes);
        return { duration: frames / rate, getChannelData: (index: number) => planes[index] };
      },
      createBufferSource: () => ({ connect: vi.fn(), start: vi.fn() }),
    };
    const output = new OutputChain(ctx as unknown as AudioContext, {} as AudioNode);
    const samples = new Float32Array([2, -2, 3, -3, 4, -4]);
    for (let i = 0; i < 2; i++)
      output.append({ samples, sampleRate: 400, channels: 2, streamStartSec: i, streamEndSec: i + 0.0075 }, null);
    expect(audio[0][0]).toEqual(new Float32Array([1, 3, 4]));
    expect(audio[0][1]).toEqual(new Float32Array([-1, -3, -4]));
    expect(audio[1][0]).toEqual(new Float32Array([2, 3, 4]));
    expect(samples[0]).toBe(2);
  });
});
