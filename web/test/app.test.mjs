import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let server;
let app;
let dashboard;
let information;
let settings;
let navigation;
let capacity;
let packages;
let authentication;
let root;
let storageComponents;
let networkComponents;
let securityComponents;

before(async () => {
  server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: "custom" });
  app = await server.ssrLoadModule("/src/App.tsx");
  dashboard = await server.ssrLoadModule("/src/dashboard.tsx");
  information = await server.ssrLoadModule("/src/system-information.tsx");
  settings = await server.ssrLoadModule("/src/settings-pages.tsx");
  navigation = await server.ssrLoadModule("/src/navigation.tsx");
  capacity = await server.ssrLoadModule("/src/capacity.ts");
  packages = await server.ssrLoadModule("/src/packages.tsx");
  authentication = await server.ssrLoadModule("/src/auth.tsx");
  root = await server.ssrLoadModule("/src/auth-root.tsx");
  storageComponents = await server.ssrLoadModule("/src/storage.tsx");
  networkComponents = await server.ssrLoadModule("/src/network.tsx");
  securityComponents = await server.ssrLoadModule("/src/security.tsx");
});

after(async () => { await server?.close(); });

const status = {
  hostname: "satronix-test", operatingSystem: "Debian GNU/Linux 13 (trixie)", architecture: "arm64",
  uptimeSeconds: 3660, ipAddresses: ["192.168.64.2"],
  cpu: { cores: 2, usagePercent: 15.2 }, memory: { totalBytes: 4_000_000_000, usedBytes: 1_200_000_000 },
  network: { receiveBytesPerSecond: 1250, transmitBytesPerSecond: 0 },
  details: {
    productVersion: "0.1.0-dev",
    hardware: { cpuModel: "Test processor", cpuClockMHz: 2400, physicalCores: 2, logicalThreads: 2, cpuTemperatureC: null, pcieSlots: [] },
    time: { systemTime: "2026-12-21T05:30:00Z", timezone: "Asia/Seoul", ntpServers: ["time.example"] },
    network: { dnsServers: ["192.168.64.1"], defaultGateway: "192.168.64.1", interfaces: [{ name: "enp0s1", up: true, macAddress: "02:00:00:00:00:01", addresses: [{ address: "192.168.64.2", subnetMask: "255.255.255.0" }], state: "up", speedMbps: 1000 }] },
  },
};

const admin = {
  session: { authenticated: true, username: "admin", mustChangePassword: false },
  onPasswordChange: async () => {},
  onLogout: async () => {},
};

const storage = {
  state: "ready", refresh: () => {}, inventory: {
    systemIdentified: true,
    drives: [
      {device: "/dev/vda", diskSequence: "1", majorMinor: "254:0", model: "System Fixture", serial: "fixture-system", wwn: "", transport: "virtio", sizeBytes: 32_000_000_000, role: "system", readOnly: false, removable: false, inUse: true, partitionTable: "gpt", filesystem: "", mountPoints: ["/"], partitions: [{device: "/dev/vda1", sizeBytes: 31_000_000_000, filesystem: "ext4", mountPoints: ["/"]}]},
      {device: "/dev/vdb", diskSequence: "2", majorMinor: "254:16", model: "Data Fixture", serial: "fixture-data", wwn: "", transport: "virtio", sizeBytes: 20_000_000_000, role: "data", readOnly: false, removable: false, inUse: false, partitionTable: "", filesystem: "", mountPoints: [], partitions: []},
    ],
    volumes: [{device: "/dev/vda1", label: "", filesystem: "ext4", mountPoints: ["/"], role: "system", sizeBytes: 31_000_000_000, usedBytes: 1_200_000_000, availableBytes: 28_000_000_000}],
    arrays: [],
  },
};

test("compact navigation retains its logo and all new menu groups", () => {
  const markup = renderToStaticMarkup(createElement(app.App, { admin, onSessionExpired: () => {} }));
  const sidebar = markup.match(/<aside[^>]*>[\s\S]*?<\/aside>/)?.[0] ?? "";
  assert.match(sidebar, /class="sidebar compact"/);
  assert.match(sidebar, /class="sidebar-brand"[\s\S]*?<button[^>]*class="brand"[\s\S]*?<img[^>]*class="brand-image"/);
  assert.doesNotMatch(sidebar, /menu-toggle|sidebar-tooltip|sidebar-footer|title=|brand-wordmark/);
  assert.doesNotMatch(markup, /class="topbar"|class="breadcrumbs"/);
  assert.match(markup, /aria-expanded="false"/);
  for (const label of ["대시보드", "패키지", "Docker", "파일 관리자", "저장소", "디스크 관리", "볼륨 관리", "RAID 관리", "파일 공유", "연결성", "시스템", "업데이트 및 백업", "시스템 정보", "관리자 설정"]) assert.ok(sidebar.includes(label), label);
  assert.equal(Object.keys(navigation.pages).length, 25);
  for (const [page, { path }] of Object.entries(navigation.pages)) {
    assert.ok(sidebar.includes(path), path);
    assert.equal(navigation.pageFromHash(path), page);
  }
  assert.equal(navigation.pageFromHash("#/settings/system-info"), "system-info");
  assert.equal(navigation.pageFromHash("#/auth/initial-password"), "dashboard");
});

test("the HTTP warning is conditional and the notification panel remains present", () => {
  const http = renderToStaticMarkup(createElement(dashboard.Dashboard, { insecure: true }));
  const https = renderToStaticMarkup(createElement(dashboard.Dashboard, { insecure: false }));
  assert.match(http, /조회 대기/);
  assert.match(http, /HTTP 연결/);
  assert.match(http, /알림/);
  assert.match(http, /디스크 건강 정보를 불러오는 중입니다/);
  assert.doesNotMatch(https, /HTTP 연결/);
});

test("capacity uses decimal MB and GB", () => {
  assert.equal(capacity.formatCapacity(4_800_000_000, "MB"), "4,800");
  assert.equal(capacity.formatCapacity(4_800_000_000, "GB"), "4.8");
  assert.equal(capacity.formatCapacity(0, "GB"), "0");
  assert.equal(capacity.formatCapacity(null, "GB"), "—");
});

test("live dashboard displays memory in MB, storage in GB and measured charts", () => {
  const samples = [
    { timestamp: 1_800_000_000_000, cpuPercent: 10, memoryMB: 1100, receiveKB: 0.3, transmitKB: 0.5 },
    { timestamp: 1_800_000_005_000, cpuPercent: 15.2, memoryMB: 1200, receiveKB: 1.25, transmitKB: 0 },
  ];
  const markup = renderToStaticMarkup(createElement(dashboard.Dashboard, {
    insecure: false, connection: "connected", status, samples, storage,
  }));
  assert.match(markup, /서버 연결됨/);
  assert.match(markup, /15.2<span>%<\/span>/);
  assert.match(markup, /1,200<span>MB<\/span>/);
  assert.match(markup, /20<span>GB<\/span>/);
  assert.match(markup, /1.3<span>KB\/s<\/span>/);
  assert.match(markup, /aria-label="CPU 사용량 \(%\)"/);
  assert.match(markup, /aria-label="메모리 사용량 \(MB\)"/);
  assert.match(markup, /aria-label="네트워크 트래픽 \(KB\/s\)"/);
  assert.match(markup, /class="chart-plot"[\s\S]*?<path d="M[^" ]+ L/);
  assert.doesNotMatch(markup, /value="TB"|용량 단위/);
});

test("system information renders measured hardware and time with the requested tabs", () => {
  const markup = renderToStaticMarkup(createElement(information.SystemInformation, { status, connection: "connected", storage }));
  for (const field of ["satronix-test", "0.1.0-dev", "Debian GNU/Linux 13", "arm64", "Test processor", "2,400 MHz", "4,000 MB", "time.example", "Asia/Seoul", "1시간 1분", "일반", "네트워크", "저장소", "서비스", "신호음 제어", "핑 테스트"]) assert.ok(markup.includes(field), field);
  const network = renderToStaticMarkup(createElement(information.NetworkInformation, { status }));
  for (const field of ["192.168.64.2", "192.168.64.1", "enp0s1", "02:00:00:00:00:01", "255.255.255.0", "1000 Mbps"]) assert.ok(network.includes(field), field);
});

test("all settings routes have a rendered page", () => {
  for (const [page, { label }] of Object.entries(navigation.pages)) {
    if (page === "dashboard" || page === "system-info") continue;
    const markup = renderToStaticMarkup(createElement(settings.SettingsPage, { page, status, connection: "connected", admin, storage }));
    assert.ok(markup.includes(`<h1>${label}</h1>`), page);
  }
});

test("package landing page shows only the installed inventory and search/add controls", () => {
  const installed = [{ application: "docker", name: "docker.io", version: "28.0.0" }];
  const markup = renderToStaticMarkup(createElement(packages.PackageManager, { inventory: { state: "ready", packages: installed }, onRetry: () => {} }));
  for (const field of ["설치된 패키지", "설치된 패키지 검색", "추가", "Docker", "docker.io", "28.0.0", "설치됨"]) assert.ok(markup.includes(field), field);
  assert.doesNotMatch(markup, /Plex Media Server|Java Runtime|PHP|Web Server/);
  const empty = renderToStaticMarkup(createElement(packages.PackageManager, { inventory: { state: "ready", packages: [] }, onRetry: () => {} }));
  assert.match(empty, /설치된 패키지가 없습니다/);
  assert.doesNotMatch(empty, /Docker/);
  const unavailable = renderToStaticMarkup(createElement(packages.PackageManager, { inventory: { state: "unavailable", packages: [] }, onRetry: () => {} }));
  assert.match(unavailable, /설치된 패키지를 조회할 수 없습니다/);
  assert.doesNotMatch(unavailable, /설치된 패키지가 없습니다/);
});

test("catalog contains selectable application descriptions, marks Docker installed and disables actual installation", () => {
  const markup = renderToStaticMarkup(createElement(packages.PackageCatalog, { installed: [{ application: "docker", name: "docker.io", version: "28.0.0" }] }));
  for (const field of ["설치할 패키지 검색", "Docker", "기본 패키지", "설치됨", "Plex Media Server", "Java Runtime", "PHP", "Web Server"]) assert.ok(markup.includes(field), field);
  assert.match(markup, /<button[^>]*disabled=""[^>]*>설치<\/button>/);
});


test("administrator settings provide active password and logout controls", () => {
  assert.equal(navigation.pageFromHash("#/system/admin"), "admin-settings");
  const markup = renderToStaticMarkup(createElement(settings.SettingsPage, { page: "admin-settings", status, connection: "connected", admin, storage }));
  for (const field of ["관리자 설정", "관리자 계정", "관리자 ID", "admin", "인증됨", "비밀번호 변경", "현재 비밀번호", "새 비밀번호 확인", "로그인 보안", "첫 로그인 시 비밀번호 변경", "반복 로그인 실패 차단", "로그아웃"]) assert.ok(markup.includes(field), field);
  const passwordFields = markup.match(/<input[^>]*type="password"[^>]*>/g) ?? [];
  assert.equal(passwordFields.length, 3);
  for (const field of passwordFields) assert.doesNotMatch(field, /disabled=""|value="[^"]+"/);
  assert.match(markup, /<button[^>]*type="submit"[^>]*>비밀번호 변경<\/button>/);
});

test("initial application and first login screens do not render management data", () => {
  const loading = renderToStaticMarkup(createElement(root.AuthRoot));
  assert.match(loading, /인증 상태 확인 중/);
  assert.doesNotMatch(loading, /id="sidebar"/);
  const login = renderToStaticMarkup(createElement(authentication.LoginScreen, { onLogin: async () => {} }));
  for (const field of ["관리자 ID", "비밀번호", "로그인", "autocomplete=\"current-password\""]) assert.ok(login.toLowerCase().includes(field.toLowerCase()), field);
  assert.doesNotMatch(login, /id="sidebar"/);
  const forced = renderToStaticMarkup(createElement(authentication.FirstPasswordScreen, { onPasswordChange: async () => {}, onLogout: async () => {} }));
  assert.match(forced, /첫 로그인 비밀번호 변경/);
  assert.match(forced, /비밀번호 변경 및 시작/);
  assert.match(forced, /로그아웃/);
  assert.doesNotMatch(forced, /id="sidebar"/);
});


test("storage management renders system and data disks, partitions, mounted volumes and RAID controls", () => {
  const disks = renderToStaticMarkup(createElement(storageComponents.StoragePage, { page: "disks", storage }));
  for (const field of ["/dev/vda", "/dev/vdb", "System Fixture", "Data Fixture", "시스템 디스크", "데이터 디스크", "보호 대상", "파티션 목록", "/dev/vda1", "마운트 없음"]) assert.ok(disks.includes(field), field);
  const volumes = renderToStaticMarkup(createElement(storageComponents.StoragePage, { page: "volumes", storage }));
  for (const field of ["볼륨 관리", "/dev/vda1", "ext4", "시스템 볼륨", "사용량 (GB)", "총 용량 (GB)", "볼륨 생성"]) assert.ok(volumes.includes(field), field);
  assert.match(volumes, /<button[^>]*disabled=""[^>]*>[\s\S]*?볼륨 생성<\/button>/);
  const raid = renderToStaticMarkup(createElement(storageComponents.StoragePage, { page: "raid", storage }));
  assert.match(raid, /구성된 RAID 배열이 없습니다/);
  const unknown = renderToStaticMarkup(createElement(storageComponents.StoragePage, { page: "disks", storage: {...storage, inventory: {...storage.inventory, systemIdentified: false, drives: [{...storage.inventory.drives[0],role:"unknown"}]}} }));
  assert.match(unknown, /시스템 디스크 구분 확인 필요/);
  assert.match(unknown, /구분 확인 필요/);
  const missing = renderToStaticMarkup(createElement(storageComponents.StoragePage, { page: "disks", storage: {...storage, state:"unavailable", inventory:null} }));
  assert.match(missing, /저장소 정보를 조회할 수 없습니다/);
  assert.doesNotMatch(missing, /조회된 디스크가 없습니다/);
});

test("SMART disk cards distinguish measured warning and unsupported devices", () => {
  const [system,data] = storage.inventory.drives;
  const smart = { failed: false, refresh: () => {}, snapshot: {
    available: true, revision: 1, jobs: [], reports: [
      { disk: system, state: "unsupported", reasons: [], test: { supported: false, running: false, history: [] }, checkedAt: "2026-12-22T00:00:00Z" },
      { disk: data, state: "warning", temperatureC: 42, reasons: ["smart_pending"], test: { supported: true, running: false, history: [] }, checkedAt: "2026-12-22T00:00:00Z" },
    ],
  }};
  const disks = renderToStaticMarkup(createElement(storageComponents.StoragePage, { page: "disks", storage, smart }));
  for (const label of ["SMART 상태", "SMART 상세", "미지원", "42 °C", "주의"]) assert.ok(disks.includes(label), label);
  const summary = renderToStaticMarkup(createElement(dashboard.Dashboard, { insecure: false, status, storage, smart }));
  assert.match(summary, /보류 섹터 감지/);
  assert.match(summary, /\/dev\/vdb/);
});

test("network view renders mDNS discovery, interface controls, pending rollback banner, and conflict notice", () => {
  const snapshot = {
    available: true,
    hostname: "satronix-test",
    defaultGateway: "192.168.64.1",
    dnsServers: ["192.168.64.1"],
    interfaces: [
      {
        name: "enp0s1",
        up: true,
        state: "up",
        macAddress: "c6:59:ad:30:0f:6a",
        speedMbps: 1000,
        addresses: [{ address: "192.168.64.2", subnetMask: "255.255.255.0", prefix: 24 }],
        mode: "dhcp",
        configured: { name: "enp0s1", mode: "dhcp" },
      },
    ],
    mdns: {
      enabled: true,
      active: true,
      hostname: "satronix",
      fqdn: "satronix.local",
      packageInstalled: true,
      conflict: false,
    },
    pending: {
      interface: "enp0s1",
      mode: "static",
      previousMode: "dhcp",
      targetAddress: "192.168.64.50",
      appliedAt: new Date().toISOString(),
      deadline: new Date(Date.now() + 60_000).toISOString(),
      secondsRemaining: 60,
      applying: false,
    },
    netplanConflict: true,
    netplanIssue: "/etc/netplan/60-satronix.yaml · line 3",
    revision: 2,
  };
  const markup = renderToStaticMarkup(createElement(networkComponents.NetworkView, { snapshot, status }));
  for (const text of ["satronix.local", "enp0s1", "192.168.64.2", "네트워크 설정 확인 대기 중", "변경 유지 확정", "지금 이전 설정으로 복구", "외부 네트워크 설정 변경 감지", "192.168.64.50"]) {
    assert.ok(markup.includes(text), text);
  }
});

test("firewall view renders active status, service ports, custom rules, pending banner, and conflict notice", () => {
  const snapshot = {
    available: true,
    packageInstalled: true,
    active: true,
    enabled: true,
    allowSsh: true,
    webUiSourceCidr: "192.168.64.0/24",
    services: [
      { id: "web-ui", protocol: "tcp", port: 8080, serviceActive: true, allowed: true, sourceCidr: "192.168.64.0/24" },
      { id: "smb", protocol: "tcp", port: 445, serviceActive: false, allowed: false },
    ],
    rules: [
      { id: "11111111-1111-1111-1111-111111111111", protocol: "tcp", portStart: 8096, portEnd: 8096, sourceCidr: "192.168.64.0/24", comment: "미디어", enabled: true },
    ],
    pending: {
      action: "policy",
      previousEnabled: false,
      targetEnabled: true,
      appliedAt: new Date().toISOString(),
      deadline: new Date(Date.now() + 60_000).toISOString(),
      secondsRemaining: 60,
      applying: false,
    },
    configConflict: true,
    configIssue: "/etc/satronix/nftables/satronix.nft · line 2",
    revision: 3,
  };
  const markup = renderToStaticMarkup(createElement(securityComponents.FirewallView, { snapshot }));
  for (const text of ["방화벽", "활성 · 보호중", "8080/tcp", "445/tcp", "8096", "미디어", "방화벽 설정 확인 대기 중", "외부 방화벽 설정 변경 감지", "HTTPS 및 인증서"]) {
    assert.ok(markup.includes(text), text);
  }
});
