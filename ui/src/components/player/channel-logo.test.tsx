// SPDX-License-Identifier: MPL-2.0
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import { channelLogoAttempts, channelLogoUrls } from "../../lib/player-logo";
import { ChannelLogo } from "./channel-logo";

const key = "line/a&b";
const tvgLogo = "https://images.example/logo.png?size=200";
const local = "/api/player/logo?key=line%2Fa%26b";
const sign = (url: string) => url + "&access=secret";

it("tries the unmodified image first and signs only the same-origin fallback", () => {
  const signer = vi.fn(sign);
  const urls = channelLogoUrls({ key, tvgLogo }, true, signer);
  expect(signer.mock.calls).toEqual([[local]]);
  expect(channelLogoAttempts(urls)).toEqual([tvgLogo, sign(local)]);
  const html = renderToStaticMarkup(<ChannelLogo channel={{ name: "A", ...urls }} lazy />);
  expect(html).toContain(`src="${tvgLogo}"`);
  expect(html).not.toContain("secret");
  expect(html).toContain('loading="lazy"');
  expect(html.toLowerCase()).toContain('referrerpolicy="no-referrer"');
});

it("uses a single API request for a missing image or a duplicate URL", () => {
  const urls = channelLogoUrls({ key }, true, sign);
  expect(channelLogoAttempts(urls)).toEqual([sign(local)]);
  const duplicate = channelLogoUrls({ key, tvgLogo: sign(local) }, true, sign);
  expect(channelLogoAttempts(duplicate)).toEqual([sign(local)]);
  const html = renderToStaticMarkup(<ChannelLogo channel={{ name: "A", ...urls }} lazy />);
  expect(html).toContain(`src="${local}&amp;access=secret"`);
});

it("avoids requests without any configured source and keeps the list badge", () => {
  const signer = vi.fn(sign);
  const urls = channelLogoUrls({ key }, false, signer);
  expect(channelLogoAttempts(urls)).toEqual([]);
  const channel = { name: "A", ...urls };
  expect(renderToStaticMarkup(<ChannelLogo channel={channel} placeholder={<span>A</span>} />)).toBe("<span>A</span>");
  expect(renderToStaticMarkup(<ChannelLogo channel={channel} />)).toBe("");
  expect(channelLogoAttempts(channelLogoUrls({ key, tvgLogo }, false, signer))).toEqual([tvgLogo, tvgLogo]);
  expect(signer).not.toHaveBeenCalled();
});
