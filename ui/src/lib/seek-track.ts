// SPDX-License-Identifier: MPL-2.0
import type { PointerEvent } from "react";
import type { EPGProgram } from "../types/player";
import { createProgramTimeline } from "./program-timeline";

/** 无节目单时也按节目时间轴处理，虚拟节目固定在进入本频道时的最近三小时。 */
export function timelineForControls(program: EPGProgram | null, anchor: Date, seconds: number, fallbackEnd: Date) {
  const range = program ?? {
    beginsAt: new Date(+fallbackEnd - 3 * 3600_000),
    endsAt: fallbackEnd,
  };
  const timeline = createProgramTimeline(range, anchor, seconds);
  const windowStart = range.beginsAt ?? anchor;
  const windowEnd = range.endsAt ?? anchor;
  // 有节目单时读数限制在节目内。无节目单保留超出轨道的播放秒数，进度条仍在轨道内。
  const elapsedSeconds = !timeline ? 0 : program
    ? timeline.positionSeconds
    : (+timeline.playheadTime - +windowStart) / 1000;
  return {
    timeline, windowStart, windowEnd, elapsedSeconds,
    progressPercent: (timeline?.progress ?? 0) * 100,
    windowDurationSeconds: timeline?.durationSeconds ?? 0,
  };
}

type TrackEvent = Pick<PointerEvent<HTMLDivElement>,
  "type" | "pointerId" | "isPrimary" | "pointerType" | "button" | "clientX" | "currentTarget" | "preventDefault"
>;

export type SeekPreview = { kind: "hover" | "drag"; ratio: number };
type TrackUpdate = SeekPreview | { kind: "clear" } | { kind: "seek"; ratio: number };

function position(event: TrackEvent): number | null {
  const { width, left } = event.currentTarget.getBoundingClientRect();
  const x = event.clientX - left;
  if (!(width > 0) || !Number.isFinite(x)) return null;
  return x <= 0 ? 0 : x >= width ? 1 : x / width;
}

/** 捕获归属要在同一轮事件中立即可见，不能等 UI 批量渲染。 */
export class SeekTrack {
  private owner: { id: number; track: HTMLDivElement } | null = null;

  get dragging() {
    return this.owner !== null;
  }

  cancel() {
    const held = this.owner;
    this.owner = null;
    if (held?.track.hasPointerCapture(held.id)) held.track.releasePointerCapture(held.id);
  }

  /** null 保持原样，clear 撤掉预览，只有 seek 允许改播放头。 */
  handle(event: TrackEvent): TrackUpdate | null {
    if (!this.owner) {
      if (event.type === "pointerleave") return { kind: "clear" };
      const press = event.type === "pointerdown";
      if (press) {
        if (!event.isPrimary || (event.pointerType === "mouse" && event.button !== 0)) return null;
      } else if (event.type !== "pointermove" || event.pointerType === "touch") {
        return null;
      }
      const ratio = position(event);
      if (ratio === null) return null;
      if (!press) return { kind: "hover", ratio };
      const { currentTarget: track, pointerId: id } = event;
      track.setPointerCapture(id);
      this.owner = { id, track };
      event.preventDefault();
      return { kind: "drag", ratio };
    }

    if (event.pointerId !== this.owner.id) return null;
    switch (event.type) {
      case "pointercancel":
      case "lostpointercapture":
        this.cancel();
        return { kind: "clear" };
      case "pointermove":
      case "pointerup": {
        event.preventDefault();
        const ratio = position(event);
        if (event.type === "pointermove") return ratio === null ? null : { kind: "drag", ratio };
        this.cancel();
        return ratio === null ? { kind: "clear" } : { kind: "seek", ratio };
      }
      default:
        return null;
    }
  }
}
