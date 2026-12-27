// SPDX-License-Identifier: MPL-2.0
import { describe, expect, it } from "vitest";
import { finishTouch } from "./use-player-touch-gestures";

type Session = Parameters<typeof finishTouch>[0];
type Drag = NonNullable<Session["current"]>;
function drag(intent: Drag["intent"], data: Partial<Drag> = {}): Session {
  return { current: { intent, pointerId: 12, zapDir: null, scrubSeconds: 0, ...data } };
}
const up = { type: "pointerup", pointerId: 12 };

describe("触摸结束", () => {
  it("只结算驱动手势的指针，后续丢失捕获不能重复切台", () => {
    const session = drag("zap", { zapDir: "prev" });
    expect(finishTouch(session, { ...up, pointerId: 13 })).toBeNull();
    expect(finishTouch(session, up)).toEqual({ kind: "navigate", direction: "prev" });
    expect(finishTouch(session, { ...up, type: "lostpointercapture" })).toBeNull();
    expect(session.current).toBeNull();
  });

  it.each(["lostpointercapture", "pointercancel"])("%s 取消提交，点按候选和已经锁定的手势分别处理", (type) => {
    const cancel = { ...up, type };
    expect(finishTouch(drag("undecided"), cancel)).toEqual({ kind: "cancel-tap" });
    expect(finishTouch(drag("zap", { zapDir: "next" }), cancel)).toEqual({ kind: "consume" });
    expect(finishTouch(drag("scrub", { scrubSeconds: -18 }), cancel)).toEqual({ kind: "consume" });
  });

  it("只有未锁定的正常抬手参与双击，音量已生效或撤回切台只消费点击", () => {
    expect(finishTouch(drag("undecided"), up)).toEqual({ kind: "tap" });
    for (const intent of ["zap", "level", "void"] as const) {
      expect(finishTouch(drag(intent), up)).toEqual({ kind: "consume" });
    }
  });

  it("按秒数绝对值过滤误触并保留前后方向", () => {
    for (const seconds of [-1, 1, 75.25]) {
      expect(finishTouch(drag("scrub", { scrubSeconds: seconds }), up)).toEqual({ kind: "seek", seconds });
    }
    expect(finishTouch(drag("scrub", { scrubSeconds: -0.99 }), up)).toEqual({ kind: "consume" });
  });
});
