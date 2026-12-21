import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let server;
let components;
let capacity;

before(async () => {
  server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: "custom" });
  components = await server.ssrLoadModule("/src/App.tsx");
  capacity = await server.ssrLoadModule("/src/capacity.ts");
});

after(async () => {
  await server?.close();
});

test("the dashboard initially has an icon sidebar with a touch and keyboard logo control", () => {
  const markup = renderToStaticMarkup(createElement(components.App));
  const sidebar = markup.match(/<aside[^>]*>[\s\S]*?<\/aside>/)?.[0] ?? "";
  assert.match(sidebar, /class="sidebar compact"/);
  assert.match(sidebar, /class="sidebar-brand"[\s\S]*?<button[^>]*class="brand"[\s\S]*?<img[^>]*class="brand-image"/);
  assert.doesNotMatch(sidebar, /menu-toggle|sidebar-tooltip|sidebar-footer|title=/);
  assert.doesNotMatch(sidebar, /brand-wordmark|SERVER OS|moa\./);
  assert.doesNotMatch(markup, /class="topbar"/);
  assert.match(markup, /aria-controls="sidebar"/);
  assert.match(markup, /aria-expanded="false"/);
  assert.match(markup, /사이드바 펼치기/);
  assert.match(markup, /href="#\/settings\/system-info"/);
  assert.match(markup, /대시보드/);
  assert.doesNotMatch(markup, /class="breadcrumbs"/);
  assert.doesNotMatch(markup, /Debian 13/);
});

test("the dashboard shows pending data and the HTTP warning only on HTTP", () => {
  const http = renderToStaticMarkup(createElement(components.Dashboard, { insecure: true, capacityUnit: "GB" }));
  const https = renderToStaticMarkup(createElement(components.Dashboard, { insecure: false, capacityUnit: "GB" }));
  assert.match(http, /조회 대기/);
  assert.match(http, /HTTP 연결/);
  assert.match(http, /<h2 id="notifications-heading">알림<\/h2>/);
  assert.match(http, /시스템 알림 수집 기능을 준비 중입니다/);
  assert.doesNotMatch(https, /HTTP 연결/);
});

test("the system information tab contains connection and platform details", () => {
  const markup = renderToStaticMarkup(createElement(components.SystemSettings, {
    page: "system-info", capacityUnit: "GB", onCapacityUnitChange: () => {},
  }));
  for (const value of ["시스템 정보", "표시 설정", "연결 상태", "운영 체제", "아키텍처", "Debian 13", "amd64", "arm64"]) {
    assert.ok(markup.includes(value), `Missing ${value}`);
  }
});

test("the display settings offer three capacity units with the chosen unit selected", () => {
  const markup = renderToStaticMarkup(createElement(components.SystemSettings, {
    page: "display-settings", capacityUnit: "TB", onCapacityUnitChange: () => {},
  }));
  assert.match(markup, /용량 단위/);
  assert.match(markup, /value="MB"/);
  assert.match(markup, /value="GB"/);
  assert.match(markup, /checked="" value="TB"|value="TB" checked=""/);
});

test("capacity conversion preserves small values across all three units", () => {
  assert.equal(capacity.formatCapacity(4_800_000_000, "MB"), "4,800");
  assert.equal(capacity.formatCapacity(4_800_000_000, "GB"), "4.8");
  assert.equal(capacity.formatCapacity(4_800_000_000, "TB"), "0.0048");
  assert.equal(capacity.formatCapacity(0, "TB"), "0");
  assert.equal(capacity.formatCapacity(null, "GB"), "—");
});

test("the dashboard converts memory and storage without changing network units", () => {
  const markup = renderToStaticMarkup(createElement(components.Dashboard, {
    insecure: false, capacityUnit: "MB", memoryBytes: 4_800_000_000, storageBytes: 20_000_000_000,
  }));
  assert.match(markup, /4,800 <span>MB<\/span>/);
  assert.match(markup, /20,000 <span>MB<\/span>/);
  assert.equal((markup.match(/<span>KB\/s<\/span>/g) ?? []).length, 2);
});


test("connected server statistics and system information are rendered", () => {
  const serverStatus = {
    hostname: "moa-test", operatingSystem: "Debian GNU/Linux 13 (trixie)", architecture: "arm64",
    uptimeSeconds: 3660, ipAddresses: ["192.168.64.2"],
    cpu: { cores: 2, usagePercent: 15.2 }, memory: { totalBytes: 4_000_000_000, usedBytes: 1_200_000_000 },
    network: { receiveBytesPerSecond: 1250, transmitBytesPerSecond: 0 },
  };
  const dashboard = renderToStaticMarkup(createElement(components.Dashboard, {
    insecure: true, capacityUnit: "GB", connection: "connected", serverStatus,
  }));
  assert.match(dashboard, /서버 연결됨/);
  assert.match(dashboard, /15.2 <span>%<\/span>/);
  assert.match(dashboard, /1.2 <span>GB<\/span>/);
  assert.match(dashboard, /1.3 <span>KB\/s<\/span>/);
  const settings = renderToStaticMarkup(createElement(components.SystemSettings, {
    page: "system-info", capacityUnit: "GB", onCapacityUnitChange: () => {}, connection: "connected", serverStatus,
  }));
  for (const field of ["moa-test", "Debian GNU/Linux 13", "arm64", "192.168.64.2", "1시간 1분"]) {
    assert.ok(settings.includes(field), `Missing ${field}`);
  }
});
