// SPDX-License-Identifier: MPL-2.0
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import type { AuthConfig } from "@/api/globalauth";
import { getPlayer, savePlayer } from "@/api/player";
import { PlayerEpgLinks, PlayerLogoLinks } from "./Player";

vi.mock("@/api/base", () => ({ resolveBase: () => "/admin/" }));
afterEach(() => {
  vi.unstubAllGlobals();
});

const origin = "https://tv.example:8443";
const auth: AuthConfig = {
  tokens_enabled: true,
  token_param_name: "access",
  static_tokens: { enable_static: true, token: "a+b/c", expire_hours: "" },
  dynamic_tokens: { enable_dynamic: false, dynamic_ttl: "", secret: "", salt: "" },
};

it("offers both XMLTV formats and preserves the channel template and custom token parameter", () => {
  const html = renderToStaticMarkup(<PlayerEpgLinks origin={origin} auth={auth} />);
  expect(html).toContain(`${origin}/api/player/epg?ch={name}&amp;date={date}&amp;access=a%2Bb%2Fc`);
  for (const ext of ["xml", "xml.gz"]) {
    expect(html).toContain(`${origin}/api/player/epg.${ext}?access=a%2Bb%2Fc`);
  }
});

it("does not sign public XMLTV links", () => {
  const html = renderToStaticMarkup(<PlayerEpgLinks origin={origin} auth={{ ...auth, tokens_enabled: false }} />);
  expect(html).toContain(`value="${origin}/api/player/epg.xml.gz"`);
  expect(html).not.toContain("access=");
});

it("signs the logo template and bulk list without changing the name placeholder", () => {
  const html = renderToStaticMarkup(<PlayerLogoLinks origin={origin} auth={auth} />);
  expect(html).toContain(`${origin}/api/player/logo?ch={name}&amp;access=a%2Bb%2Fc`);
  expect(html).toContain(`${origin}/api/player/logos?access=a%2Bb%2Fc`);
});

it("loads and saves ordered extra logos, including an empty list on older servers", async () => {
  const logo = "https://primary.example/{name}.png";
  const logos = ["https://a.example/{id}", "https://b.example/{name}"];
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({ logo }))
    .mockResolvedValueOnce(Response.json({ logo, logos: [logos[0], "", null, " ", logos[1]] }))
    .mockResolvedValueOnce(Response.json({}));
  vi.stubGlobal("fetch", fetch);
  expect((await getPlayer()).logos).toEqual([]);
  const cfg = await getPlayer();
  expect(cfg.logos).toEqual(logos);
  await savePlayer(cfg);
  expect(fetch.mock.calls[2][0]).toBe("/admin/config/save-player");
  expect(JSON.parse(fetch.mock.calls[2][1].body)).toMatchObject({ logo, logos });
});
