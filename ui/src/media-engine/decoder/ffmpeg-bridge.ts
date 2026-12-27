// SPDX-License-Identifier: GPL-3.0-or-later
import type { DecoderBridge, DecoderBridgeFactory, DecoderCodec, DecodedAudio } from "./types";

type ModuleApi = { memory: WebAssembly.Memory } & Record<string, CallableFunction>;
type Session = { pull(input: Uint8Array): DecodedAudio | null; release(): void };
const formats: DecoderCodec[] = ["ac3", "eac3", "mp2", "mp3", "aac"];
const blockBytes = 65536;

export function createWasmImports(): WebAssembly.Imports {
  const unsupported = () => 52;
  const wasi = new Proxy({ clock_time_get: () => 0 }, {
    get: (obj, key) => key === "clock_time_get" ? obj.clock_time_get : unsupported,
  });
  return { wasi_snapshot_preview1: wasi, env: { emscripten_notify_memory_growth() {} } };
}

export async function loadStandaloneModule(url: string): Promise<ModuleApi> {
  const response = await fetch(url);
  if (!response.ok) throw new Error(`Audio module HTTP ${response.status}`);
  const imports = createWasmImports();
  const compiled = typeof WebAssembly.instantiateStreaming === "function"
    && response.headers.get("content-type")?.split(";")[0].trim() === "application/wasm"
    ? await WebAssembly.instantiateStreaming(response, imports)
    : await WebAssembly.instantiate(await response.arrayBuffer(), imports);
  const api = compiled.instance.exports as unknown as ModuleApi;
  if (!(api.memory instanceof WebAssembly.Memory)) throw new Error("Missing decoder memory");
  api._initialize?.();
  return api;
}

export function detectAbiStyle(api: Record<string, unknown>): "shuttle" | "unified" | "ac3" {
  if (typeof api.shuttle_open === "function") return "shuttle";
  return typeof api.me_decoder_create === "function" ? "unified" : "ac3";
}

// All WASM views are short lived. A decoder call may replace memory.buffer.
function capture(api: ModuleApi, address: number, count: number, rate: number, width: number, lead: number): DecodedAudio | null {
  if (count === 0) return null;
  if (!address || width < 1 || width > 6 || !rate || lead > count || count * width > 8388608)
    throw new Error("Malformed PCM block");
  const pcm = new Float32Array(api.memory.buffer, address, count * width).slice();
  return { pcm, samplesPerChannel: count, channels: width, sampleRate: rate, samplesBeforeInput: lead };
}

function openStream(api: ModuleApi, codec: DecoderCodec, channels: number): Session {
  const style = detectAbiStyle(api);
  const format = formats.indexOf(codec);
  if (style !== "shuttle") return externalStream(api, style, format, channels);
  const key = api.shuttle_open(format, Number(channels === 2));
  if (!key) throw new Error(`Cannot start ${codec} decoder`);
  const inputAddress = api.shuttle_input(key);
  return {
    pull(bytes) {
      new Uint8Array(api.memory.buffer, inputAddress, bytes.length).set(bytes);
      const descriptor = api.shuttle_feed(key, bytes.length);
      if (!descriptor) throw new Error("Audio decoding failed");
      const [ptr, size, hz, tracks, prior] = new Uint32Array(api.memory.buffer, descriptor, 5);
      return capture(api, ptr, size, hz, tracks, prior);
    },
    release: () => api.shuttle_close(key),
  };
}

// Keep support for a caller's separately supplied decoder with the previous ABI.
// No legacy binary is bundled. One allocation holds the header, input and PCM.
function externalStream(api: ModuleApi, style: "unified" | "ac3", format: number, channels: number): Session {
  const symbol = style === "unified" ? "me_" : "ac3_";
  if (style === "ac3" && format > 1) throw new Error("An AC-3 module cannot decode this format");
  const create = api[symbol + "decoder_create"];
  const close = api[symbol + "decoder_destroy"];
  const read = api[symbol + "decode_payload"];
  if (![create, close, read, api.malloc, api.free].every(fn => typeof fn === "function"))
    throw new Error("Unknown audio module ABI");
  const key = create(format, channels);
  if (!key) throw new Error("External audio decoder unavailable");
  let arena = 0, capacity = 0;
  return {
    pull(bytes) {
      // Allow for a pending parser frame and very low bitrate input.
      const needed = Math.min(8388608, (2 + Math.ceil(bytes.length / 32)) * 2048 * (channels === 2 ? 2 : 6));
      if (needed > capacity) {
        const grown = api.malloc(64 + blockBytes + 4 * needed);
        if (!grown) throw new Error("Cannot allocate audio buffers");
        if (arena) api.free(arena);
        arena = grown;
        capacity = needed;
      }
      const address = arena + 64;
      const dst = address + blockBytes;
      new Uint8Array(api.memory.buffer, arena, 32).fill(0);
      new Uint8Array(api.memory.buffer, address, bytes.length).set(bytes);
      const result = read(key, address, bytes.length, dst, capacity, arena);
      if (result < 0) throw new Error("External decoder failed");
      const meta = new Uint32Array(api.memory.buffer, arena, 8);
      if (meta[0] * meta[2] > capacity) throw new Error("External PCM exceeds buffer");
      return capture(api, dst, meta[0], meta[1], meta[2], meta[6]);
    },
    release() {
      close(key);
      if (arena) api.free(arena);
    },
  };
}

function connect(codec: DecoderCodec, url: string, channels: number): DecoderBridge {
  let active: Session | undefined;
  let instance: ModuleApi | undefined;
  let starting: Promise<void> | undefined;
  let closed = false;
  return {
    async init() {
      if (closed) throw new Error("Audio decoder already closed");
      if (active) return;
      starting ??= loadStandaloneModule(url).then(api => {
        if (closed) return;
        active = openStream(api, codec, channels);
        instance = api;
      }).finally(() => { starting = undefined; });
      await starting;
    },
    decode(bytes) {
      if (!active) throw new Error("Audio decoder not initialized");
      const part = bytes.subarray(0, blockBytes);
      return { consumed: part.length, audio: active.pull(part) };
    },
    reset() {
      if (!instance || closed) return;
      active?.release();
      active = undefined;
      active = openStream(instance, codec, channels);
    },
    destroy() {
      closed = true;
      active?.release();
      active = undefined;
      instance = undefined;
    },
  };
}

export function createFfmpegBridgeFactory(outChannels = 0): DecoderBridgeFactory {
  return { create: (codec, url) => connect(codec, url, outChannels) };
}
