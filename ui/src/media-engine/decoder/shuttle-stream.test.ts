// SPDX-License-Identifier: GPL-3.0-or-later
import { readFileSync } from "node:fs";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createFfmpegBridgeFactory, detectAbiStyle } from "./ffmpeg-bridge";

const decoder = readFileSync(new URL("../wasm/avcodec_audio.wasm", import.meta.url));
const input = readFileSync(new URL("./testdata/tone-48k-stereo.ac3", import.meta.url));
const frame = 768;
const create = () => createFfmpegBridgeFactory().create("ac3", "https://example.invalid/audio");

describe("TV Shuttle audio stream", () => {
  beforeEach(() => {
    // A server with no WASM MIME mapping must work without a second request.
    vi.stubGlobal("fetch", vi.fn(async () => new Response(new Uint8Array(decoder))));
  });
  afterEach(() => vi.unstubAllGlobals());

  it("distinguishes the new API from caller-provided legacy decoders", () => {
    expect(detectAbiStyle({ shuttle_open() {} })).toBe("shuttle");
  });

  it("keeps the previous PTS across a packet boundary and discards parser state on seek", async () => {
    const bridge = create();
    await Promise.all([bridge.init(), bridge.init()]);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(bridge.decode(input.subarray(0, frame)).audio).toBeNull();
    const audio = bridge.decode(input.subarray(frame, 2 * frame)).audio!;
    expect(audio.samplesBeforeInput).toBe(1536);
    expect(audio.pcm).toHaveLength(3072);
    const snapshot = audio.pcm.slice();
    bridge.reset();
    expect(bridge.decode(input.subarray(0, frame)).audio).toBeNull();
    expect(bridge.decode(new Uint8Array()).audio?.samplesPerChannel).toBe(1536);
    bridge.destroy();
    bridge.destroy();
    expect(audio.pcm).toEqual(snapshot);
  });

  it("produces identical samples for whole streams and non-aligned chunks", async () => {
    async function feed(size: number) {
      const bridge = create();
      await bridge.init();
      const blocks: Float32Array[] = [];
      for (let pos = 0; pos < input.length; pos += size) {
        const chunk = input.subarray(pos, pos + size);
        const { audio, consumed } = bridge.decode(chunk);
        expect(consumed).toBe(chunk.length);
        if (audio) blocks.push(audio.pcm);
      }
      const tail = bridge.decode(new Uint8Array()).audio;
      if (tail) blocks.push(tail.pcm);
      bridge.destroy();
      return Buffer.concat(blocks.map(b => Buffer.from(b.buffer, b.byteOffset, b.byteLength)));
    }
    const full = await feed(input.length);
    expect(full.byteLength).toBe(32 * 1536 * 2 * 4);
    expect((await feed(107)).equals(full)).toBe(true);
  });

  it("releases a pending initialization and reports HTTP failure", async () => {
    const bridge = create();
    const pending = bridge.init();
    bridge.destroy();
    await pending;
    expect(() => bridge.decode(input)).toThrow();
    vi.stubGlobal("fetch", async () => new Response(null, { status: 404 }));
    await expect(create().init()).rejects.toThrow("404");
  });
});
