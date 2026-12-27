// SPDX-License-Identifier: MPL-2.0
import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";
import type { Channel } from "../types/player";

/* —— 手感阈值（行为契约，与播放器交互规格一致，勿随手调整）—— */
const MOVE_LOCK_PX = 12; // 位移未过此值一律视为点按
const ZAP_COMMIT_RATIO = 0.15; // 切台提交行程 = 面板高 × 该比例
const ZAP_COMMIT_MIN_PX = 48;
const ZAP_COMMIT_MAX_PX = 120;
const LEVEL_FULL_SPAN_RATIO = 0.6; // 音量 0..1 全程 = 面板高 × 该比例
const SCRUB_FULL_SPAN_SECONDS = 120; // 横向拖满整个面板宽 = 前后 120s
const SCRUB_MIN_SECONDS = 1; // 小于 1s 的拖动不提交，避免误蹭
const TAP_AGAIN_MS = 300;
const TAP_AGAIN_SLOP_PX = 40;
const HINT_HOLD_MS = 700; // 松手后提示条再停留的时长

export type PlayerGestureIndicator =
  | { kind: "volume"; volume: number }
  | { kind: "channel"; direction: "prev" | "next"; target: Channel | null }
  | { kind: "seek"; deltaSeconds: number };

interface UsePlayerTouchGesturesOptions {
  /** 总开关（未选频道、错误浮层显示等场景关掉）。 */
  enabled: boolean;
  /** 拖拽起点的音量基准；isMuted 视作 0。 */
  volume: number;
  isMuted: boolean;
  /** 相邻频道缓存，切台提示条据此展示目标台。 */
  prevChannel: Channel | null;
  nextChannel: Channel | null;
  /** 手势开关：无时移源的频道关 seek；平台音量只读（iOS）关音量手势。 */
  enableSeekGesture: boolean;
  enableVolumeGesture: boolean;
  /** 音量拖拽中实时回调；切台与 seek 只在松手时提交一次。 */
  onVolumeChange: (volume: number) => void;
  onChannelNavigate: ((target: "prev" | "next") => void) | undefined;
  onRelativeSeek: (deltaSeconds: number) => void;
  onTogglePlayPause: () => void;
  onShowControls: () => void;
}

type DragIntent = "undecided" | "void" | "zap" | "level" | "scrub";

/** 一次拖拽的快照；intent 在位移锁定后固定，中途不换手势。 */
interface DragSnapshot {
  pointerId: number;
  /** 视口坐标，仅用于和后续 move 求差。 */
  originX: number;
  originY: number;
  intent: DragIntent;
  /** pointerdown 时就地把左右半屏判定掉，避免和视口 x 混算。 */
  onLeftHalf: boolean;
  surfaceW: number;
  surfaceH: number;
  baseVolume: number;
  /** 切台手势已武装的方向；未过提交阈值时为 null。 */
  zapDir: "prev" | "next" | null;
  scrubSeconds: number;
}

/** 在按下时记录面板尺寸，避免拖动过程中布局变化影响判定。 */
export function startTouch(x: number, y: number, pointerId: number, baseVolume: number,
  bounds: Pick<DOMRect, "left" | "width" | "height">): DragSnapshot | null {
  const { width, height, left } = bounds;
  if (!(width > 0 && height > 0)) return null;
  return {
    originX: x, originY: y, pointerId, baseVolume,
    surfaceW: width, surfaceH: height, onLeftHalf: x < left + width / 2,
    intent: "undecided", zapDir: null, scrubSeconds: 0,
  };
}

export function touchIntent(drag: DragSnapshot, dx: number, dy: number, seek: boolean, level: boolean): DragIntent {
  if (drag.intent !== "undecided") return drag.intent;
  const horizontal = Math.abs(dx);
  const vertical = Math.abs(dy);
  if (vertical < MOVE_LOCK_PX && horizontal < MOVE_LOCK_PX) return "undecided";
  if (horizontal >= vertical) return seek ? "scrub" : "void";
  return level && !drag.onLeftHalf ? "level" : "zap";
}

interface TapMemo {
  at: number;
  x: number;
  y: number;
}

type TouchResult =
  | { kind: "tap" | "cancel-tap" | "consume" }
  | { kind: "navigate"; direction: "prev" | "next" }
  | { kind: "seek"; seconds: number };

/** 每个指针至多结算一次。无论是否已越过提交阈值，拖动都会消耗随后的合成点击。 */
export function finishTouch(
  session: { current: Pick<DragSnapshot, "pointerId" | "intent" | "zapDir" | "scrubSeconds"> | null },
  end: Pick<ReactPointerEvent, "pointerId" | "type">,
): TouchResult | null {
  const snapshot = session.current;
  if (snapshot?.pointerId !== end.pointerId) return null;
  session.current = null;
  const completed = end.type === "pointerup";
  switch (snapshot.intent) {
    case "undecided":
      return { kind: completed ? "tap" : "cancel-tap" };
    case "zap":
      if (completed && snapshot.zapDir) return { kind: "navigate", direction: snapshot.zapDir };
      break;
    case "scrub":
      if (completed && Math.abs(snapshot.scrubSeconds) >= SCRUB_MIN_SECONDS) {
        return { kind: "seek", seconds: snapshot.scrubSeconds };
      }
  }
  // 音量已在移动时生效，无需补交或回滚。
  return { kind: "consume" };
}

const clampUnit = (v: number) => (v < 0 ? 0 : v > 1 ? 1 : v);

const zapCommitThreshold = (surfaceH: number) =>
  Math.min(Math.max(surfaceH * ZAP_COMMIT_RATIO, ZAP_COMMIT_MIN_PX), ZAP_COMMIT_MAX_PX);

/**
 * 播放器面板的触摸手势层，交互对齐原生 IPTV 应用：
 * 左半屏纵向拖 = 切台（上=上一台），右半屏纵向拖 = 音量，横向拖 = seek，
 * 双击 = 播放/暂停。音量只读的平台（iOS）切台独占全宽。
 *
 * 切台与 seek 在松手时才提交（半程可反悔）；音量跟手实时生效（可逆、代价低）。
 */
export function usePlayerTouchGestures({
  // 状态在前、开关居中、回调在后，顺序与上面的 interface 一一对应。
  enabled,
  volume,
  isMuted,
  prevChannel,
  nextChannel,
  enableSeekGesture,
  enableVolumeGesture,
  onVolumeChange,
  onChannelNavigate,
  onRelativeSeek,
  onTogglePlayPause,
  onShowControls,
}: UsePlayerTouchGesturesOptions) {
  const dragRef = useRef<DragSnapshot | null>(null);
  const tapMemoRef = useRef<TapMemo | null>(null);
  /** 真手势（非点按）结束后置位，用来吞掉紧随其后的那次 click。 */
  const swallowNextClickRef = useRef(false);
  const hintTimerRef = useRef(0);
  const [hint, setHint] = useState<PlayerGestureIndicator | null>(null);

  const clearHintTimer = useCallback(() => {
    if (hintTimerRef.current) {
      window.clearTimeout(hintTimerRef.current);
      hintTimerRef.current = 0;
    }
  }, []);

  useEffect(() => clearHintTimer, [clearHintTimer]);

  // 手势层在播放出错或等待用户交互时会整体卸载，此刻仍按着的手指收不到
  // pointerup/pointercancel——React 已把处理器拆掉了。若不清快照，这条
  // "悬空拖拽" 会一直占着 ref，hook 又跨换台存活，之后所有触摸都会被拒。
  useEffect(() => {
    if (enabled) return;
    dragRef.current = null;
    tapMemoRef.current = null;
    clearHintTimer();
    setHint(null);
  }, [enabled, clearHintTimer]);

  const pushHint = useCallback(
    (next: PlayerGestureIndicator | null) => {
      clearHintTimer();
      setHint(next);
    },
    [clearHintTimer],
  );

  const holdHintThenFade = useCallback(() => {
    clearHintTimer();
    hintTimerRef.current = window.setTimeout(() => {
      hintTimerRef.current = 0;
      setHint(null);
    }, HINT_HOLD_MS);
  }, [clearHintTimer]);

  const registerTap = useEffectEvent((x: number, y: number) => {
    const memo = tapMemoRef.current;
    const now = Date.now();
    const isSecondTap =
      memo !== null &&
      now - memo.at <= TAP_AGAIN_MS &&
      Math.abs(x - memo.x) <= TAP_AGAIN_SLOP_PX &&
      Math.abs(y - memo.y) <= TAP_AGAIN_SLOP_PX;

    if (isSecondTap) {
      tapMemoRef.current = null;
      swallowNextClickRef.current = true;
      onTogglePlayPause();
      onShowControls();
      return;
    }

    tapMemoRef.current = { at: now, x, y };
  });

  const handlePointerDown = useEffectEvent((event: ReactPointerEvent<HTMLDivElement>) => {
    swallowNextClickRef.current = false;
    const { pointerType, isPrimary, pointerId, clientX, clientY, currentTarget } = event;
    if (dragRef.current || !isPrimary || pointerType !== "touch" || !enabled) return;
    const start = startTouch(clientX, clientY, pointerId, isMuted ? 0 : volume, currentTarget.getBoundingClientRect());
    if (start) {
      currentTarget.setPointerCapture(pointerId);
      dragRef.current = start;
    }
  });

  const handlePointerMove = useEffectEvent((event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (drag?.pointerId !== event.pointerId) return;
    const dx = event.clientX - drag.originX;
    const dy = event.clientY - drag.originY;
    const intent = touchIntent(drag, dx, dy, enableSeekGesture, enableVolumeGesture);
    if (intent === "undecided") return;
    if (intent !== drag.intent) tapMemoRef.current = null;
    drag.intent = intent;

    if (drag.intent === "level") {
      // 上滑 = 更响，所以取负 dy。
      const next = clampUnit(drag.baseVolume - dy / (drag.surfaceH * LEVEL_FULL_SPAN_RATIO));
      onVolumeChange(next);
      pushHint({ kind: "volume", volume: next });
      return;
    }

    if (drag.intent === "zap") {
      // 上滑 = 上一台，与键盘 ArrowUp = prev 一致。
      const dir = Math.abs(dy) < zapCommitThreshold(drag.surfaceH) ? null : dy < 0 ? "prev" : "next";
      if (dir === drag.zapDir) return;
      drag.zapDir = dir;
      pushHint(
        dir === null
          ? null
          : { kind: "channel", direction: dir, target: dir === "prev" ? prevChannel : nextChannel },
      );
      return;
    }

    if (drag.intent === "scrub") {
      drag.scrubSeconds = (dx / drag.surfaceW) * SCRUB_FULL_SPAN_SECONDS;
      pushHint({ kind: "seek", deltaSeconds: drag.scrubSeconds });
    }
    // "void"：方向已锁定但无事可做，仍会吞掉尾部 click。
  });

  const endTouch = useEffectEvent((event: ReactPointerEvent<HTMLDivElement>) => {
    const result = finishTouch(dragRef, event);
    if (result === null) return;
    // 浏览器在 pointerup / pointercancel 后自动释放捕获，随后到达的 lostpointercapture 不再结算。
    if (result.kind === "tap") return registerTap(event.clientX, event.clientY);
    swallowNextClickRef.current = result.kind !== "cancel-tap";
    holdHintThenFade();
    switch (result.kind) {
      case "seek":
        onRelativeSeek(result.seconds);
        break;
      case "navigate":
        onChannelNavigate?.(result.direction);
    }
  });

  const consumeSuppressedClick = useCallback(() => {
    const pending = swallowNextClickRef.current;
    swallowNextClickRef.current = false;
    return pending;
  }, []);

  return {
    indicator: hint,
    consumeSuppressedClick,
    gestureHandlers: {
      onPointerDown: handlePointerDown,
      onPointerMove: handlePointerMove,
      onPointerUp: endTouch,
      onPointerCancel: endTouch,
      onLostPointerCapture: endTouch,
    },
  };
}
