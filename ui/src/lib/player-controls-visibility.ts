// SPDX-License-Identifier: MPL-2.0

/** 正在拖动时控制层常驻，包括指针在轨道外松开的情况。 */
export function controlVisibility(delay: number, publish: (shown: boolean) => void) {
  let pinned = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const clear = () => {
    clearTimeout(timer);
    timer = undefined;
  };
  function show(visible: boolean) {
    clear();
    publish(visible || pinned);
    if (visible && !pinned) timer = setTimeout(() => show(false), delay);
  }
  return {
    revealControls: () => show(true),
    concealControls: () => show(false),
    applyScrubbingState(active: boolean) {
      pinned = active;
      show(true);
    },
    onPointerOverSurface(event: { pointerType: string }) {
      if (event.pointerType !== "touch") show(true);
    },
    onPointerExitSurface(event: { pointerType: string }) {
      if (event.pointerType !== "touch") show(false);
    },
    clear,
  };
}
