import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import { releases, type GithubStatus, type Release } from "@/api/github";
import { ReleaseList } from "./Github";

vi.mock("@/api/base", () => ({ resolveBase: () => "/admin/" }));
afterEach(() => {
  vi.unstubAllGlobals();
});

const versions = [{ tag_name: "v0.0.0-test" }];
function render(status: GithubStatus | null, items: Release[] | null = versions) {
  return renderToStaticMarkup(
    <ReleaseList status={status} releases={items} upgrading={null} onSelect={vi.fn()} />,
  );
}

it("allows read-only queries when updates are disabled or status is unknown", () => {
  for (const status of [null, {}, { updatable: false }]) {
    const html = render(status);
    expect(html).toContain("v0.0.0-test");
    expect(html).toContain("仅可查看");
    expect(html).not.toContain("<button");
  }
  expect(render({ updatable: true })).toContain("升级到此版本");
});

it("distinguishes an empty repository from an unavailable or malformed list", async () => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json([]))
    .mockResolvedValueOnce(new Response(null, { status: 503 }))
    .mockResolvedValueOnce(Response.json({ error: "invalid" }))
    .mockResolvedValueOnce(Response.json([{}]));
  vi.stubGlobal("fetch", fetch);
  expect(render(null, await releases())).toContain("暂无发布版本");
  expect(fetch).toHaveBeenCalledWith("/admin/github/releases", { credentials: "same-origin" });
  await expect(releases()).rejects.toThrow("版本查询失败");
  await expect(releases()).rejects.toThrow("列表格式错误");
  await expect(releases()).rejects.toThrow("列表格式错误");
  expect(render(null, null)).toContain("版本查询失败");
});
