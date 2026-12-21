import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let server;
let components;

before(async () => {
  server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: "custom" });
  components = await server.ssrLoadModule("/src/App.tsx");
});

after(async () => {
  await server?.close();
});

test("the dashboard includes the sidebar toggle and system settings entry", () => {
  const markup = renderToStaticMarkup(createElement(components.App));
  assert.match(markup, /aria-controls="sidebar"/);
  assert.match(markup, /aria-expanded="true"/);
  assert.match(markup, /href="#\/settings\/system-info"/);
  assert.match(markup, /대시보드/);
  assert.doesNotMatch(markup, /Debian 13/);
});

test("the dashboard shows pending data and the HTTP warning only on HTTP", () => {
  const http = renderToStaticMarkup(createElement(components.Dashboard, { insecure: true }));
  const https = renderToStaticMarkup(createElement(components.Dashboard, { insecure: false }));
  assert.match(http, /조회 대기/);
  assert.match(http, /HTTP 연결/);
  assert.doesNotMatch(https, /HTTP 연결/);
});

test("the system information tab contains connection and platform details", () => {
  const markup = renderToStaticMarkup(createElement(components.SystemSettings));
  for (const value of ["시스템 정보", "연결 상태", "운영 체제", "아키텍처", "Debian 13", "amd64", "arm64"]) {
    assert.ok(markup.includes(value), `Missing ${value}`);
  }
});
