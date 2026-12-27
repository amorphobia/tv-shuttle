// SPDX-License-Identifier: MPL-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { PlayerPiP } from "./player-pip";

function player() {
  const home = { append: vi.fn((host) => { host.parentElement = home; }) };
  const body = {
    style: {},
    append: vi.fn((host) => { host.parentElement = body; }),
  };
  const popup = Object.assign(new EventTarget(), {
    close: vi.fn(),
    document: { documentElement: { style: {}, dataset: {} }, body },
  });
  const requestWindow = vi.fn(async () => popup);
  const requestPictureInPicture = vi.fn(async () => ({}));
  const onWindowChange = vi.fn();
  const portal = { parentElement: home };
  const page = {
    pictureInPictureEnabled: true,
    pictureInPictureElement: null as HTMLVideoElement | null,
    exitPictureInPicture: vi.fn(),
    documentElement: { style: {}, dataset: {} },
    styleSheets: [],
  };
  vi.stubGlobal("window", { documentPictureInPicture: { requestWindow } });
  vi.stubGlobal("document", page);
  const options: Parameters<PlayerPiP["enter"]>[0] = {
    mode: "document",
    video: { requestPictureInPicture } as unknown as HTMLVideoElement,
    portal: portal as unknown as HTMLElement,
    surface: { getBoundingClientRect: () => ({ width: 400 }) } as HTMLElement,
    onWindowChange,
  };
  return { pip: new PlayerPiP(), popup, options, requestWindow, requestPictureInPicture,
    portal, home, body, onWindowChange, page };
}

afterEach(() => { vi.unstubAllGlobals(); });

describe("播放器画中画会话", () => {
  it("重复请求共用一个窗口，浏览器关窗把原门户归还一次", async () => {
    const { pip, options, requestWindow, popup, portal, home, body, onWindowChange } = player();
    await Promise.all([pip.enter(options), pip.enter(options)]);
    expect(requestWindow).toHaveBeenCalledTimes(1);
    expect(requestWindow).toHaveBeenCalledWith(expect.objectContaining({ width: 400, height: 225 }));
    expect(portal.parentElement).toBe(body);
    expect(onWindowChange).toHaveBeenCalledWith(popup);
    popup.dispatchEvent(new Event("pagehide"));
    expect(portal.parentElement).toBe(home);
    expect(onWindowChange).toHaveBeenLastCalledWith(null);
    expect(await pip.leave()).toBe(false);
    expect(home.append).toHaveBeenCalledTimes(1);
  });

  it("主动退出后迟到的 pagehide 不影响后续窗口", async () => {
    const { pip, options, requestWindow, popup, onWindowChange } = player();
    await pip.enter(options);
    expect(await pip.leave()).toBe(true);
    expect(popup.close).toHaveBeenCalledOnce();
    const second = Object.assign(new EventTarget(), { document: popup.document, close: vi.fn() });
    requestWindow.mockResolvedValueOnce(second);
    await pip.enter(options);
    popup.dispatchEvent(new Event("pagehide"));
    expect(onWindowChange).toHaveBeenLastCalledWith(second);
    pip.dispose();
    expect(second.close).toHaveBeenCalledOnce();
    expect(onWindowChange).toHaveBeenCalledTimes(3);
  });

  it("操作受限时降级，其他异常传递给调用方且不打开视频画中画", async () => {
    const { pip, options, requestWindow, requestPictureInPicture } = player();
    const denied = new DOMException("", "NotAllowedError");
    requestWindow.mockRejectedValueOnce(denied).mockRejectedValueOnce(new Error("window failure"));
    await pip.enter(options);
    await expect(pip.enter(options)).rejects.toThrow("window failure");
    expect(requestPictureInPicture).toHaveBeenCalledOnce();
  });

  it("门户接管失败时回到原位置并释放子窗口", async () => {
    const { pip, options, popup, portal, body, home } = player();
    body.append.mockImplementationOnce((host) => {
      host.parentElement = body;
      throw new Error("mount failure");
    });
    await expect(pip.enter(options)).rejects.toThrow("mount failure");
    expect(portal.parentElement).toBe(home);
    expect(popup.close).toHaveBeenCalledOnce();
    expect(await pip.leave()).toBe(false);
  });

  it("等待中卸载或切换全屏都不会再搬动门户或发布 UI 状态", async () => {
    const { pip, options, popup, onWindowChange, body } = player();
    const first = pip.enter(options);
    pip.dispose();
    await first;
    const second = pip.enter(options);
    expect(await pip.leave()).toBe(true);
    await second;
    expect(popup.close).toHaveBeenCalledTimes(2);
    expect(onWindowChange).not.toHaveBeenCalled();
    expect(body.append).not.toHaveBeenCalled();
  });

  it("纯视频模式走元素 API，退出与重复进入以浏览器状态为准", async () => {
    const { pip, options, page, requestWindow, requestPictureInPicture } = player();
    options.mode = "video";
    await pip.enter(options);
    page.pictureInPictureElement = options.video;
    await pip.enter(options);
    expect(requestWindow).not.toHaveBeenCalled();
    expect(requestPictureInPicture).toHaveBeenCalledOnce();
    expect(await pip.leave()).toBe(true);
    expect(page.exitPictureInPicture).toHaveBeenCalledOnce();
  });
});
