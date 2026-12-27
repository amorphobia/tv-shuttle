// SPDX-License-Identifier: MPL-2.0
import type { PictureInPictureMode } from "../types/ui";
import {
  getDocumentPictureInPicture,
  getDocumentPiPWindowOptions,
  isAnyPictureInPictureActive,
  isDocumentPictureInPictureBlockedError,
  setupDocumentPiPWindow,
} from "./document-picture-in-picture";

interface PlayerTarget {
  mode: PictureInPictureMode;
  video: HTMLVideoElement;
  surface: HTMLElement | null;
  portal: HTMLElement;
  onWindowChange: (popup: Window | null) => void;
}

async function requestPopup(controller: NonNullable<ReturnType<typeof getDocumentPictureInPicture>>, surface: HTMLElement) {
  const options = getDocumentPiPWindowOptions(surface);
  try {
    return await controller.requestWindow(options);
  } catch (error) {
    if (!isDocumentPictureInPictureBlockedError(error)) throw error;
    return null;
  }
}

/** 一个播放器只允许一份待处理请求或一个已接管门户的窗口。 */
export class PlayerPiP {
  private pending: symbol | null = null;
  private active: { popup: Window; detach: (restore: boolean) => void } | null = null;

  async enter(target: PlayerTarget) {
    if (this.pending || this.active || isAnyPictureInPictureActive()) return;
    const ticket = Symbol();
    this.pending = ticket;
    try {
      const controller = target.mode === "document" && getDocumentPictureInPicture();
      if (controller) {
        if (!target.surface) return;
        const popup = await requestPopup(controller, target.surface);
        if (popup) {
          if (ticket !== this.pending || popup.closed) popup.close();
          else this.attach(popup, target);
          return;
        }
      }
      const video = target.video;
      if (ticket !== this.pending || !document.pictureInPictureEnabled || !video.requestPictureInPicture) return;
      await video.requestPictureInPicture();
      // 请求尚未完成时，用户可能已改选全屏或离开播放器。
      if (ticket !== this.pending && document.pictureInPictureElement === video) await document.exitPictureInPicture();
    } finally {
      if (this.pending === ticket) this.pending = null;
    }
  }

  private attach(popup: Window, { portal, onWindowChange }: PlayerTarget) {
    const home = portal.parentElement;
    const onHide = () => detach(true);
    const detach = (restore: boolean) => {
      if (this.active?.popup !== popup) return;
      this.active = null;
      popup.removeEventListener("pagehide", onHide);
      if (!restore) return;
      if (home && portal.parentElement !== home) home.append(portal);
      onWindowChange(null);
    };
    this.active = { popup, detach };
    try {
      setupDocumentPiPWindow(popup);
      popup.addEventListener("pagehide", onHide);
      popup.document.body.append(portal);
      onWindowChange(popup);
    } catch (error) {
      detach(true);
      popup.close();
      throw error;
    }
  }

  dispose() {
    this.pending = null;
    const opened = this.active;
    opened?.detach(false);
    opened?.popup.close();
  }

  async leave(): Promise<boolean> {
    const waiting = this.pending !== null;
    this.pending = null;
    const popup = this.active?.popup ?? getDocumentPictureInPicture()?.window;
    if (popup) {
      this.active?.detach(true);
      popup.close();
      return true;
    }
    if (!document.pictureInPictureElement) return waiting;
    await document.exitPictureInPicture();
    return true;
  }
}
