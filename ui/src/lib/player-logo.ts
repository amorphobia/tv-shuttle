// SPDX-License-Identifier: MPL-2.0
import type { Channel } from "../types/player";

/** 只为本机的查询接口补签。订阅中的地址可能指向第三方图床。 */
export function channelLogoUrls(
  record: { key: string; tvgLogo?: string },
  hasFallback: boolean | undefined,
  sign: (url: string) => string,
): Pick<Channel, "logo" | "logoFallback"> {
  const logo = record.tvgLogo?.trim() || undefined;
  if (!record.key || hasFallback === false) return { logo };
  const logoFallback = sign(`/api/player/logo?key=${encodeURIComponent(record.key)}`);
  return { logo, logoFallback };
}

/** 有备用源时只查询一次。只有原图时，保留弱网下的一次重试。 */
export function channelLogoAttempts({ logo, logoFallback }: Pick<Channel, "logo" | "logoFallback">): string[] {
  if (!logo) return logoFallback ? [logoFallback] : [];
  if (logo === logoFallback) return [logo];
  return [logo, logoFallback || logo];
}
