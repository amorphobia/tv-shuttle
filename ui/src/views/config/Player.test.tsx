// SPDX-License-Identifier: MPL-2.0
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import type { AuthConfig } from "@/api/globalauth";
import { PlayerEpgLinks } from "./Player";

vi.mock("@/api/base", () => ({ resolveBase: () => "/admin/" }));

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
