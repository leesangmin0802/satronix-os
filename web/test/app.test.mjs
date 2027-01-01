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
let tlsComponents;
let securityAudit;
let updatesComponents;
let configBackup;
let setupWizard;
let packageControls;
let systemAdmin;
let logCenter;
let dockerComponents;
let sharingComponents;
let commandPalette;
let consoleShell;
let themeModule;
let webTerminal;
let powerScreen;
let webServerModule;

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
  tlsComponents = await server.ssrLoadModule("/src/tls.tsx");
  securityAudit = await server.ssrLoadModule("/src/security-audit.tsx");
  updatesComponents = await server.ssrLoadModule("/src/updates.tsx");
  configBackup = await server.ssrLoadModule("/src/config-backup.tsx");
  setupWizard = await server.ssrLoadModule("/src/setup-wizard.tsx");
  packageControls = await server.ssrLoadModule("/src/package-controls.tsx");
  systemAdmin = await server.ssrLoadModule("/src/system-admin.tsx");
  logCenter = await server.ssrLoadModule("/src/logs.tsx");
  dockerComponents = await server.ssrLoadModule("/src/docker.tsx");
  sharingComponents = await server.ssrLoadModule("/src/sharing.tsx");
  commandPalette = await server.ssrLoadModule("/src/command-palette.tsx");
  consoleShell = await server.ssrLoadModule("/src/console-shell.tsx");
  themeModule = await server.ssrLoadModule("/src/theme.tsx");
  webTerminal = await server.ssrLoadModule("/src/web-terminal.tsx");
  powerScreen = await server.ssrLoadModule("/src/power-screen.tsx");
  webServerModule = await server.ssrLoadModule("/src/web-server.tsx");
});

after(async () => { await server?.close(); });

const status = {
  hostname: "satronix-test", operatingSystem: "Debian GNU/Linux 13 (trixie)", architecture: "arm64",
  uptimeSeconds: 3660, ipAddresses: ["192.168.64.2"],
  cpu: { cores: 2, usagePercent: 15.2 }, memory: { totalBytes: 4_000_000_000, usedBytes: 1_200_000_000 },
  network: { receiveBytesPerSecond: 1250, transmitBytesPerSecond: 0 },
  details: {
    productVersion: "0.2.0-dev",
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

test("SatronixOS console navigation retains clean brand header, topbar, alerts drawer, and all 20 menu routes", () => {
  const markup = renderToStaticMarkup(createElement(app.App, { admin, onSessionExpired: () => {} }));
  const sidebar = markup.match(/<aside[^>]*id="sidebar"[^>]*>[\s\S]*?<\/aside>/)?.[0] ?? "";
  assert.match(sidebar, /class="sidebar"/);
  assert.match(sidebar, /class="sidebar-brand"[\s\S]*?<button[^>]*class="brand"[\s\S]*?<img[^>]*class="brand-image"/);
  assert.match(sidebar, /<strong>SatronixOS<\/strong>/);
  assert.match(sidebar, /SatronixOS 0\.2\.0-dev · GPL-3\.0/);
  assert.doesNotMatch(sidebar, /SCALE/);
  assert.match(markup, /class="sx-topbar"/);
  assert.match(markup, /id="sidenavToggle"/);
  assert.match(markup, /class="sx-alert-drawer"/);
  assert.doesNotMatch(markup, /서버 연결됨|SCALE/);
  for (const label of ["대시보드", "패키지", "파일 관리자", "저장소", "디스크 관리", "볼륨 관리", "RAID 관리", "외장 장치", "파일 공유", "네트워크 및 보안", "백업 및 복원", "시스템", "시스템 정보", "로그 센터", "시스템 초기화"]) assert.ok(sidebar.includes(label), label);
  assert.ok(!sidebar.includes(">Docker<"), "Docker should be removed from sidebar");
  assert.ok(!sidebar.includes(">관리자 계정<"), "Admin account tab should move to Users");
  assert.equal(Object.keys(navigation.pages).length, 20);
  for (const [page, { path }] of Object.entries(navigation.pages)) {
    assert.ok(sidebar.includes(path), path);
    assert.equal(navigation.pageFromHash(path), page);
  }
  assert.equal(navigation.pageFromHash("#/docker"), "packages");
  assert.equal(navigation.pageFromHash("#/system/admin"), "users");
  assert.equal(navigation.packageContainersFromHash("#/docker"), true);
  assert.equal(navigation.packageContainersFromHash("#/packages/containers"), true);
  assert.equal(navigation.packageContainersFromHash("#/packages"), false);
  assert.equal(navigation.pageFromHash("#/settings/system-info"), "system-info");
  assert.equal(navigation.pageFromHash("#/connectivity/external"), "security");
  assert.equal(navigation.pageFromHash("#/maintenance/recovery"), "settings-backup");
  assert.equal(navigation.pageFromHash("#/auth/initial-password"), "dashboard");
});

test("the HTTP warning is conditional and the notification panel remains present", () => {
  const http = renderToStaticMarkup(createElement(dashboard.Dashboard, { insecure: true, overview: null }));
  const https = renderToStaticMarkup(createElement(dashboard.Dashboard, { insecure: false, overview: null }));
  assert.match(http, /조회 대기/);
  assert.match(http, /HTTP 연결/);
  assert.match(http, /알림/);
  assert.match(http, /현재 접속 중인 IP/);
  assert.match(http, /디스크 건강 정보를 불러오는 중입니다/);
  assert.doesNotMatch(https, /HTTP 연결/);
});

test("capacity uses decimal MB and GB rounded to 2 decimal places", () => {
  assert.equal(capacity.formatCapacity(4_800_000_000, "MB"), "4,800");
  assert.equal(capacity.formatCapacity(4_800_000_000, "GB"), "4.8");
  assert.equal(capacity.formatCapacity(1_234_567_890, "GB"), "1.23");
  assert.equal(capacity.formatStorageCapacity(512_345_678), "512.35 MB");
  assert.equal(capacity.formatStorageCapacity(1_234_567_890), "1.23 GB");
  assert.equal(capacity.formatCapacity(0, "GB"), "0");
  assert.equal(capacity.formatCapacity(null, "GB"), "—");
});

test("live dashboard displays memory in MB, storage in GB, measured charts, live services and connected client IPs", () => {
  const samples = [
    { timestamp: 1_800_000_000_000, cpuPercent: 10, memoryMB: 1100, receiveKB: 0.3, transmitKB: 0.5 },
    { timestamp: 1_800_000_005_000, cpuPercent: 15.2, memoryMB: 1200, receiveKB: 1.25, transmitKB: 0 },
  ];
  const overview = {
    services: { smb: false, sftp: false, webFiles: true, docker: true, backup: false, firewall: true, mdns: true, ssh: true },
    clients: [
      { ip: "192.168.64.1", protocol: "web", user: "admin", lastSeen: "2026-12-22T15:00:00Z" },
      { ip: "192.168.64.10", protocol: "ssh" },
    ],
    alerts: [
      { id: "service-smb-down", severity: "error", category: "service", title: "SMB 파일 공유 서비스가 중지됨", detail: "서비스 상태 확인 필요", href: "#/files/services" },
    ],
  };
  const processes = {
    total: 42,
    running: 2,
    sleeping: 40,
    zombie: 0,
    processes: [
      { pid: 100, name: "satronix-api", user: "satronix-api", state: "R", threads: 4, memoryBytes: 59_000_000, cpuPercent: 1.5, command: "/opt/satronix-os/current/satronix-api" },
    ],
    observedAt: "2026-12-23T00:00:00Z",
  };
  const statusWithCache = { ...status, memory: { totalBytes: 4_000_000_000, usedBytes: 1_200_000_000, cachedBytes: 900_000_000 } };
  const markup = renderToStaticMarkup(createElement(dashboard.Dashboard, {
    insecure: false, connection: "connected", status: statusWithCache, samples, storage, overview, processes, onLogout: async () => {},
  }));
  assert.doesNotMatch(markup, /서버 연결됨|빠른 이동|위젯 구성|로그아웃/);
  assert.match(markup, /15.2<span>%<\/span>/);
  assert.match(markup, /1,200<span>MB<\/span>/);
  assert.match(markup, /캐시 900 MB/);
  assert.match(markup, /20<span>GB<\/span>/);
  assert.match(markup, /1.3<span>KB\/s<\/span>/);
  assert.match(markup, /aria-label="CPU 사용량 \(%\)"/);
  assert.match(markup, /aria-label="메모리 사용량 \(MB\)"/);
  assert.match(markup, /aria-label="네트워크 트래픽 \(KB\/s\)"/);
  assert.match(markup, /class="chart-plot"[\s\S]*?<path d="M[^" ]+ L/);
  assert.match(markup, /192\.168\.64\.1/);
  assert.match(markup, /192\.168\.64\.10/);
  assert.match(markup, /웹 UI/);
  assert.match(markup, /satronix\.local/);
  assert.match(markup, /SMB 파일 공유 서비스가 중지됨/);
  assert.match(markup, /사용 중인 프로세스/);
  assert.doesNotMatch(markup, /<button[^>]*>[\s\S]*?사용 중인 프로세스<\/button>/);
  assert.doesNotMatch(markup, /현재 확인된 SMART 경고가 없습니다/);
  assert.match(markup, /satronix-api/);
  assert.match(markup, /59 MB/);
  assert.doesNotMatch(markup, /value="TB"|용량 단위/);
});

test("system information renders measured hardware and time with the cleaned tabs", () => {
  const markup = renderToStaticMarkup(createElement(information.SystemInformation, { status, connection: "connected", storage }));
  for (const field of ["satronix-test", "0.2.0-dev", "Debian GNU/Linux 13", "arm64", "Test processor", "2,400 MHz", "4,000 MB", "time.example", "Asia/Seoul", "1시간 1분", "일반", "네트워크", "저장소", "핑 테스트"]) assert.ok(markup.includes(field), field);
  assert.doesNotMatch(markup, /신호음 제어|WINS 서버/);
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

test("package landing page shows latest badge, manage button, containers shortcut, and search/add controls", () => {
  const installed = [{ application: "docker", name: "docker.io", version: "28.0.0", candidate: "28.0.0" }];
  const control = { busy: false, manage: () => {}, external: async () => {} };
  const markup = renderToStaticMarkup(createElement(packages.PackageManager, { inventory: { state: "ready", packages: installed }, onRetry: () => {}, control }));
  for (const field of ["설치된 패키지", "설치된 패키지 검색", "추가", "Docker", "docker.io", "28.0.0", "최신 버전", "관리", "컨테이너", "설치됨", "최근 작업"]) assert.ok(markup.includes(field), field);
  assert.doesNotMatch(markup, /Plex Media Server|Java Runtime|PHP|Web Server|기본 패키지/);
  assert.equal(packageControls.isPackageLatest(installed[0]), true);
  assert.equal(packageControls.isPackageLatest({ name: "docker.io", version: "28.0.0", candidate: "28.1.0" }), false);
  const pageMarkup = renderToStaticMarkup(createElement(packages.PackagesPage));
  for (const field of ["패키지", "최근 작업"]) assert.ok(pageMarkup.includes(field), field);
  const dockerMarkup = renderToStaticMarkup(createElement(dockerComponents.DockerPage));
  assert.match(dockerMarkup, /<h1>컨테이너<\/h1>/);
  const jobsButtonMarkup = renderToStaticMarkup(createElement(packageControls.PackageJobsDialog, {
    jobs: [{ id: "job-1", action: "update", name: "curl", state: "running", updatedAt: "2026-12-23T00:00:00Z" }],
  }));
  assert.match(jobsButtonMarkup, /최근 작업/);
  const jobsListMarkup = renderToStaticMarkup(createElement(packageControls.PackageJobs, {
    jobs: [
      { id: "job-1", action: "update", name: "curl", state: "running", updatedAt: "2026-12-23T00:00:00Z" },
      { id: "job-2", action: "install", name: "nginx", state: "complete", updatedAt: "2026-12-23T00:01:00Z" },
    ],
    onDeleteJob: async () => {},
  }));
  assert.match(jobsListMarkup, /설치 nginx 작업 기록 삭제/);
  assert.doesNotMatch(jobsListMarkup, /업데이트 curl 작업 기록 삭제/);
  const empty = renderToStaticMarkup(createElement(packages.PackageManager, { inventory: { state: "ready", packages: [] }, onRetry: () => {} }));
  assert.match(empty, /설치된 패키지가 없습니다/);
  assert.doesNotMatch(empty, /Docker/);
  const unavailable = renderToStaticMarkup(createElement(packages.PackageManager, { inventory: { state: "unavailable", packages: [] }, onRetry: () => {} }));
  assert.match(unavailable, /설치된 패키지를 조회할 수 없습니다/);
  assert.doesNotMatch(unavailable, /설치된 패키지가 없습니다/);
});

test("catalog contains recommended packages without marking Docker as bundled default", () => {
  const markup = renderToStaticMarkup(createElement(packages.PackageCatalog, { installed: [{ application: "docker", name: "docker.io", version: "28.0.0" }] }));
  for (const field of ["설치할 패키지 검색", "Docker", "설치됨", "Plex Media Server", "Java Runtime", "PHP", "Web Server", "PostgreSQL", "Redis"]) assert.ok(markup.includes(field), field);
  assert.doesNotMatch(markup, /기본 패키지/);
  assert.match(markup, /<button[^>]*disabled=""[^>]*>설치<\/button>/);
});


test("users page integrates unified admin/user/group management controls and built-in groups", () => {
  assert.equal(navigation.pageFromHash("#/system/admin"), "users");
  const markup = renderToStaticMarkup(createElement(settings.SettingsPage, {
    page: "users",
    status,
    connection: "connected",
    admin: { ...admin, session: { ...admin.session, email: "admin@satronix.local", description: "Root Admin" } },
    storage,
  }));
  for (const field of ["관리자 계정", "admin", "시스템 웹 관리자", "인증됨", "admin@satronix.local", "Root Admin", "관리"]) assert.ok(markup.includes(field), field);
  assert.doesNotMatch(markup, /권한 · 로그인 보안/);

  const groups = [
    { name: "administrators", description: "관리자 그룹", system: true },
    { name: "http", description: "웹 서버 그룹", system: true },
    { name: "users", description: "기본 사용자 그룹", system: true, services: { smb: "allow", sftp: "deny" } },
  ];
  const users = [
    {
      name: "alice",
      email: "alice@satronix.local",
      description: "Design Lead",
      groups: ["users"],
      enabled: true,
      disallowPasswordChange: true,
      quotaMb: 2048,
      speedLimitKbps: 4096,
      services: { webFiles: "allow" },
    },
  ];
  const usersMarkup = renderToStaticMarkup(createElement(sharingComponents.UsersPage, {
    data: { enabled: true, active: true, users, groups, shares: [], volumes: [], configurationChanged: false },
    apply: async () => {},
    disabled: false,
  }));
  for (const field of ["alice", "alice@satronix.local", "Design Lead", "2,048 MB · 4,096 KB/s", "비밀번호 변경 제한", "users", "관리"]) {
    assert.ok(usersMarkup.includes(field), field);
  }
  const groupsMarkup = renderToStaticMarkup(createElement(sharingComponents.UsersPage, {
    data: { enabled: true, active: true, users, groups, shares: [], volumes: [], configurationChanged: false },
    apply: async () => {},
    disabled: false,
    defaultTab: "groups",
  }));
  for (const field of ["administrators", "http", "users", "시스템 기본", "관리자 그룹", "기본 사용자 그룹", "alice", "관리"]) {
    assert.ok(groupsMarkup.includes(field), field);
  }
  assert.equal(sharingComponents.effectiveServiceAccess(users[0], groups, "webFiles"), "allow");
  assert.equal(sharingComponents.effectiveServiceAccess(users[0], groups, "sftp"), "deny");
  assert.equal(sharingComponents.effectiveShareAccess(users[0], {
    id: "s1",
    name: "Docs",
    volumeId: "v1",
    recycle: true,
    archived: false,
    grants: [{ kind: "group", name: "users", access: "read" }],
  }), "read");
});

test("file services renders uniform ordered list and keeps extension modules behind popup", () => {
  const markup = renderToStaticMarkup(createElement(sharingComponents.SharingPage, { page: "file-services", admin }));
  const webIdx = markup.indexOf("웹 파일 관리자");
  const smbIdx = markup.indexOf("SMB · SMB 3");
  const ftpIdx = markup.indexOf("FTP (기본)");
  assert.ok(webIdx !== -1 && smbIdx !== -1 && ftpIdx !== -1);
  assert.ok(webIdx < smbIdx && smbIdx < ftpIdx);
  for (const field of ["확장 모듈", "새로고침", "관리", "SMB · SMB 3 활성화", "FTP (기본) 활성화"]) assert.ok(markup.includes(field), field);
  assert.doesNotMatch(markup, /기본 내장 서비스|게시된 공유 폴더|연결 정보|SFTP|WebDAV/);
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
  for (const field of ["볼륨 관리", "/dev/vda1", "ext4", "시스템 볼륨", "사용량", "총 용량", "1.2 GB", "31 GB", "볼륨 생성", "관리"]) assert.ok(volumes.includes(field), field);
  assert.equal(capacity.formatStorageCapacity(500_000_000), "500 MB");
  assert.equal(capacity.formatStorageCapacity(2_500_000_000), "2.5 GB");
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
  for (const label of ["SMART 상태", "관리", "미지원", "42 °C", "주의"]) assert.ok(disks.includes(label), label);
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
  for (const text of ["satronix.local", "enp0s1", "192.168.64.2", "네트워크 설정 확인 대기 중", "변경 유지 확정", "지금 이전 설정으로 복구", "외부 네트워크 설정 변경 감지", "192.168.64.50", "트래픽 제어 (QoS)"]) {
    assert.ok(markup.includes(text), text);
  }
  const trafficMarkup = renderToStaticMarkup(createElement(networkComponents.NetworkView, {
    snapshot: {
      ...snapshot,
      trafficRules: [
        { id: "qos-1", interface: "enp0s1", protocol: "tcp", portStart: 445, portEnd: 445, guaranteedKbps: 5000, maxKbps: 20000, priority: "high", comment: "SMB cap", enabled: true },
      ],
    },
    status,
    defaultTab: "traffic",
  }));
  for (const text of ["QoS 규칙 추가", "enp0s1", "TCP · 445", "5,000 / 20,000 KB/s", "높음", "SMB cap"]) {
    assert.ok(trafficMarkup.includes(text), text);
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
      { id: "11111111-1111-1111-1111-111111111111", action: "accept", protocol: "tcp", portStart: 8096, portEnd: 8096, sourceCidr: "192.168.64.0/24", comment: "미디어", enabled: true },
      { id: "22222222-2222-2222-2222-222222222222", action: "drop", protocol: "all", portStart: 0, portEnd: 0, sourceCidr: "203.0.113.5/32", comment: "차단 대상", enabled: true },
    ],
    autoBlock: { enabled: true, maxAttempts: 5, windowMinutes: 5, blockMinutes: 60, allowCidrs: ["192.168.64.0/24"] },
    blockedIps: [{ cidr: "198.51.100.42/32", reason: "auto", createdAt: new Date().toISOString() }],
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
  for (const text of ["방화벽", "활성 · 보호중", "8080/tcp", "445/tcp", "8096", "미디어", "차단 대상", "허용", "차단", "자동 차단 · 차단 IP 목록", "198.51.100.42/32", "방화벽 설정 확인 대기 중", "외부 방화벽 설정 변경 감지", "HTTPS 및 인증서"]) {
    assert.ok(markup.includes(text), text);
  }
});

test("SSH, time/region, and external devices views render real management controls", () => {
  const ssh = renderToStaticMarkup(createElement(systemAdmin.SSHView, {
    status: { available: true, installed: true, enabled: true, active: true, port: 22, sessions: [{ ip: "192.168.64.1", protocol: "ssh" }], conflict: false },
  }));
  for (const text of ["SSH 서비스", "22/tcp", "192.168.64.1", "SSH 설정 적용"]) assert.ok(ssh.includes(text), text);

  const time = renderToStaticMarkup(createElement(systemAdmin.TimeRegionView, {
    status: { available: true, timezone: "Asia/Seoul", timezones: ["Asia/Seoul", "UTC"], ntpEnabled: true, ntpSynchronized: true, ntpServers: ["pool.ntp.org"], systemTime: "2026-12-22T15:00:00Z", conflict: false },
  }));
  for (const text of ["Asia/Seoul", "동기화됨", "pool.ntp.org", "시간·지역 적용"]) assert.ok(time.includes(text), text);

  const ext = renderToStaticMarkup(createElement(systemAdmin.ExternalDevicesView, {
    snapshot: { available: true, devices: [{ device: "/dev/sdc", model: "USB Backup", serial: "S1", transport: "usb", sizeBytes: 24_000_000_000, filesystem: "btrfs", mountPoints: [], inUse: false, backupRegistered: true, partitions: [] }] },
  }));
  for (const text of ["/dev/sdc", "USB Backup", "24 GB", "백업 저장소 등록됨", "관리"]) assert.ok(ext.includes(text), text);
});

test("TLS view renders HTTPS policy, pending rollback, certificate info, conflict, and dashboard HTTPS status", () => {
  const snapshot = {
    available: true,
    enabled: true,
    httpsPort: 443,
    redirectHttp: true,
    certificate: {
      present: true,
      source: "letsencrypt",
      subject: "CN=nas.example.com",
      issuer: "CN=Let's Encrypt Test CA",
      dnsNames: ["nas.example.com"],
      ipAddresses: ["192.168.64.2"],
      notBefore: "2026-12-01T00:00:00Z",
      notAfter: "2027-03-01T00:00:00Z",
      fingerprintSha256: "AA:BB:CC:DD",
      selfSigned: false,
    },
    acme: {
      autoRenew: true,
      domain: "nas.example.com",
      email: "admin@example.com",
      staging: true,
      lastAttempt: "2026-12-22T00:00:00Z",
      lastSuccess: "2026-12-22T00:01:00Z",
      lastError: "",
    },
    pending: {
      previousEnabled: false,
      previousPort: 443,
      targetEnabled: true,
      targetPort: 443,
      appliedAt: new Date().toISOString(),
      deadline: new Date(Date.now() + 60_000).toISOString(),
      secondsRemaining: 60,
      applying: false,
    },
    issuing: true,
    configConflict: true,
    configIssue: "/etc/satronix/tls/cert.pem · 외부 변경",
    lastRollbackReason: "",
    revision: 4,
    certificates: [
      {
        id: "cert-1",
        name: "기본 운영 인증서",
        isDefault: true,
        services: ["web-https"],
        info: {
          present: true,
          source: "letsencrypt",
          subject: "CN=nas.example.com",
          issuer: "CN=R10",
          notAfter: "2027-03-01T00:00:00Z",
          fingerprintSha256: "AA:BB:CC:DD",
        },
        createdAt: "2026-12-01T00:00:00Z",
      },
      {
        id: "cert-2",
        name: "보조 내부 인증서",
        isDefault: false,
        info: {
          present: true,
          source: "self_signed",
          subject: "CN=satronix.local",
          issuer: "CN=satronix.local",
          notAfter: "2027-12-01T00:00:00Z",
          fingerprintSha256: "11:22:33:44",
        },
        createdAt: "2026-12-02T00:00:00Z",
      },
    ],
  };
  const markup = renderToStaticMarkup(createElement(tlsComponents.TLSView, { snapshot }));
  for (const text of [
    "HTTPS 및 인증서",
    "HTTPS 켜짐",
    "HTTP → HTTPS 자동 이동",
    "HTTPS 설정 확인 대기 중",
    "변경 유지 확정",
    "지금 이전 설정으로 복구",
    "외부 TLS 설정 또는 인증서 변경 감지",
    "CN=nas.example.com",
    "AA:BB:CC:DD",
    "기본 운영 인증서",
    "보조 내부 인증서",
    "기본 인증서",
    "웹 관리 콘솔 (HTTPS)",
    "자체 서명 생성",
    "인증서 등록",
    "Let&#x27;s Encrypt",
    "CSR 생성",
    "HTTP-01 인증 및 인증서 발급을 진행 중입니다",
  ]) {
    assert.ok(markup.includes(text), text);
  }

  const dash = renderToStaticMarkup(createElement(dashboard.Dashboard, {
    insecure: true,
    status,
    storage,
    overview: {
      services: { smb: false, sftp: false, webFiles: false, docker: false, backup: false, firewall: true, https: true, mdns: true, ssh: true },
      clients: [],
    },
  }));
  assert.ok(dash.includes("HTTPS"), "Dashboard includes HTTPS service row");
});

test("security audit, system updates, and dashboard reboot/security alerts render controls", () => {
  const auditMarkup = renderToStaticMarkup(createElement(securityAudit.SecurityAuditView, {
    snapshot: {
      available: true,
      lynisInstalled: true,
      debsecanInstalled: true,
      running: true,
      runningTarget: "all",
      lastRunAt: "2026-12-23T00:00:00Z",
      lynis: {
        available: true,
        version: "3.1.4",
        hardeningIndex: 74,
        warningCount: 1,
        suggestionCount: 1,
        warnings: [{ testId: "PKGS-7388", severity: "warning", summary: "보안 저장소 확인 필요" }],
        suggestions: [{ testId: "SSH-7408", severity: "suggestion", summary: "SSH 포워딩 비활성화 권장" }],
      },
      debsecan: {
        available: true,
        suite: "trixie",
        totalCves: 1,
        fixableCves: 1,
        affectedPackages: 1,
        findings: [{ cve: "CVE-2026-10001", package: "libssl3t64", installedVersion: "3.5.0-1", summary: "TLS vuln", fixedInSuite: true, fixedNote: "fixed in trixie-security" }],
      },
      revision: 2,
    },
  }));
  for (const text of ["Lynis 보안 점수", "74 / 100", "목록 펼치기 (1개)", "목록 펼치기 (2개)", "전체 점검 실행"]) {
    assert.ok(auditMarkup.includes(text), text);
  }
  assert.doesNotMatch(auditMarkup, /PKGS-7388|CVE-2026-10001/);

  const expandedAuditMarkup = renderToStaticMarkup(createElement(securityAudit.SecurityAuditView, {
    defaultExpanded: true,
    snapshot: {
      available: true,
      lynisInstalled: true,
      debsecanInstalled: true,
      running: false,
      lastRunAt: "2026-12-23T00:00:00Z",
      lynis: {
        available: true,
        version: "3.1.4",
        hardeningIndex: 74,
        warningCount: 1,
        suggestionCount: 1,
        warnings: [{ testId: "PKGS-7388", severity: "warning", summary: "보안 저장소 확인 필요" }],
        suggestions: [{ testId: "SSH-7408", severity: "suggestion", summary: "SSH 포워딩 비활성화 권장" }],
      },
      debsecan: {
        available: true,
        suite: "trixie",
        totalCves: 1,
        fixableCves: 1,
        affectedPackages: 1,
        findings: [{ cve: "CVE-2026-10001", package: "libssl3t64", installedVersion: "3.5.0-1", summary: "TLS vuln", fixedInSuite: true, fixedNote: "fixed in trixie-security" }],
      },
      revision: 2,
    },
  }));
  for (const text of ["목록 접기", "PKGS-7388", "CVE-2026-10001", "libssl3t64"]) {
    assert.ok(expandedAuditMarkup.includes(text), text);
  }

  const updatesMarkup = renderToStaticMarkup(createElement(updatesComponents.SystemUpdatesView, {
    snapshot: {
      available: true,
      osName: "Debian GNU/Linux 13 (trixie)",
      osVersion: "13",
      codename: "trixie",
      architecture: "arm64",
      unattendedInstalled: true,
      policy: { autoEnabled: true, cleanupUnused: true, autoReboot: false, rebootTime: "03:00" },
      pendingCount: 2,
      securityPendingCount: 1,
      packages: [
        { name: "libssl3t64", currentVersion: "3.5.0-1", candidateVersion: "3.5.0-2", security: true },
        { name: "curl", currentVersion: "8.14.1-2", candidateVersion: "8.14.1-3", security: false },
      ],
      rebootRequired: true,
      rebootPackages: ["linux-image-6.12", "libssl3t64"],
      configConflict: true,
      configIssue: "/etc/apt/apt.conf.d/60-satronix-security-updates.conf · 외부 수정됨",
      configDiff: "- Auto\n+ Manual",
      busy: false,
      revision: 3,
    },
  }));
  for (const text of ["시스템 재부팅이 필요합니다", "linux-image-6.12", "지금 재부팅", "외부 보안 업데이트 설정 변경 감지", "libssl3t64", "보안 업데이트 지금 설치", "자동 업데이트 설정 적용"]) {
    assert.ok(updatesMarkup.includes(text), text);
  }

  const busyUpdatesMarkup = renderToStaticMarkup(createElement(updatesComponents.SystemUpdatesView, {
    snapshot: {
      available: true,
      osName: "Debian GNU/Linux 13 (trixie)",
      osVersion: "13",
      codename: "trixie",
      architecture: "arm64",
      unattendedInstalled: true,
      policy: { autoEnabled: true, cleanupUnused: true, autoReboot: false, rebootTime: "03:00" },
      pendingCount: 1,
      securityPendingCount: 1,
      packages: [{ name: "libssl3t64", currentVersion: "3.5.0-1", candidateVersion: "3.5.0-2", security: true }],
      rebootRequired: false,
      rebootPackages: [],
      configConflict: false,
      busy: true,
      busyAction: "apply",
      progressPercent: 48,
      progressStage: "installing",
      revision: 4,
    },
  }));
  for (const text of ["sx-update-progress-track", "48%", "보안 업데이트 다운로드 및 설치", "패키지 저장소 동기화", "설치 결과 및 재부팅 여부 확인"]) {
    assert.ok(busyUpdatesMarkup.includes(text), `missing update progress bar token: ${text}`);
  }

  const rebootScreenMarkup = renderToStaticMarkup(createElement(powerScreen.PowerTransitionView, {
    action: "reboot",
    phase: "rebooting",
    hostname: "satronix-test",
    elapsedSeconds: 14,
    progressPercent: 64,
  }));
  for (const text of ["sx-power-screen", "시스템 재부팅 중...", "satronix-test", "00:14", "64%", "서비스 및 볼륨 안전 정리", "시스템 커널 재시작 및 부팅", "웹 관리 콘솔 자동 재연결"]) {
    assert.ok(rebootScreenMarkup.includes(text), `missing reboot screen token: ${text}`);
  }

  const shutdownScreenMarkup = renderToStaticMarkup(createElement(powerScreen.PowerTransitionView, {
    action: "shutdown",
    phase: "halted",
    hostname: "satronix-test",
    elapsedSeconds: 10,
    progressPercent: 100,
  }));
  assert.ok(shutdownScreenMarkup.includes("시스템이 안전하게 종료되었습니다"), "missing shutdown screen title");

  const dash = renderToStaticMarkup(createElement(dashboard.Dashboard, {
    insecure: false,
    status,
    storage,
    overview: {
      services: { smb: false, sftp: false, webFiles: false, docker: false, backup: false, firewall: true, https: false, mdns: true, ssh: true },
      clients: [],
      security: { rebootRequired: true, rebootPackages: ["linux-image-6.12"], securityPendingCount: 1, fixableCveCount: 2, lynisWarnings: 1, lynisScore: 74 },
    },
  }));
  for (const text of ["보안 업데이트 완료를 위해 재부팅이 필요합니다", "linux-image-6.12", "대기 중인 보안 업데이트", "수정 가능한 CVE 취약점"]) {
    assert.ok(dash.includes(text), text);
  }
});

test("settings backup, restore validation, and explicit system reset views render controls", () => {
  const backupMarkup = renderToStaticMarkup(createElement(configBackup.SettingsBackupView, {
    summary: {
      available: true,
      hostname: "satronix-test",
      architecture: "arm64",
      sensitiveExcluded: true,
      counts: { firewall: 1, sharing: 2 },
      sections: ["network", "firewall", "tls", "system", "updates", "sharing", "fileServices", "docker", "backup"],
    },
    validation: {
      valid: true,
      format: "satronix-config-v1",
      version: 1,
      checksumValid: true,
      architecture: "arm64",
      sourceHostname: "satronix-test",
      presentSections: ["network", "firewall"],
      previews: [
        { section: "network", summary: "인터페이스 1개 · mDNS 켜짐 (satronix)" },
        { section: "firewall", summary: "켜짐 · SSH 켜짐 · 사용자 규칙 1개" },
      ],
      warnings: ["공유 계정 비밀번호는 내보내기에서 제외됩니다."],
      errors: [],
    },
    selectedSections: ["firewall"],
    restoreResult: {
      restoredAt: "2026-12-23T01:00:00Z",
      results: [{ section: "firewall", status: "applied", message: "방화벽 정책 및 규칙을 복원했습니다." }],
    },
  }));
  for (const text of ["시스템 설정 내보내기", "설정 파일 내려받기 (.json)", "설정 파일 검증 및 복원", "검증 통과", "SHA-256 무결성 확인됨", "선택한 설정 복원", "적용됨"]) {
    assert.ok(backupMarkup.includes(text), text);
  }

  const resetMarkup = renderToStaticMarkup(createElement(configBackup.SystemResetView, { hostname: "satronix-test" }));
  for (const text of ["시스템 설정 및 관리자 계정 초기화", "초기화되는 항목", "보존되는 항목 (삭제되지 않음)", "시스템 초기화 실행"]) {
    assert.ok(resetMarkup.includes(text), text);
  }

  const logMarkup = renderToStaticMarkup(createElement(logCenter.LogCenterView, {
    snapshot: {
      available: true,
      source: "all",
      level: "all",
      limit: 200,
      sources: [{ id: "all", label: "전체 시스템" }, { id: "ssh", label: "SSH" }],
      entries: [{ timestamp: "2026-12-23T00:00:00Z", unit: "ssh.service", level: "info", priority: 6, message: "Accepted publickey for root" }],
      truncated: false,
      observedAt: "2026-12-23T00:00:00Z",
    },
  }));
  for (const text of ["전체 시스템", "전체", "200줄", "정보", "조회된 로그", "ssh.service", "Accepted publickey for root", "전체 복사", "로그 저장 (.log)"]) {
    assert.ok(logMarkup.includes(text), text);
  }
  assert.doesNotMatch(logMarkup, />all<\/span>/);
  assert.doesNotMatch(logMarkup, /copy-inline-btn/);
  assert.match(logMarkup, /min-w-0 w-full/);
});

test("initial setup wizard renders 4 steps and hostname, time, and storage flows", () => {
  const step2 = renderToStaticMarkup(createElement(setupWizard.SetupWizardView, {
    step: 2, mdnsEnabled: true, mdnsHostname: "nas-home", onLogout: async () => {},
  }));
  for (const text of ["1. 관리자 계정", "2. 장치 이름", "3. 시간대", "4. 저장 공간", "nas-home.local", "적용 후 다음"]) {
    assert.ok(step2.includes(text), text);
  }

  const step3 = renderToStaticMarkup(createElement(setupWizard.SetupWizardView, {
    step: 3, timezone: "Asia/Seoul", timezones: ["Asia/Seoul", "UTC"], ntpEnabled: true, onLogout: async () => {},
  }));
  for (const text of ["시간대 및 시간 동기화", "Asia/Seoul", "NTP 자동 시간 동기화 사용"]) {
    assert.ok(step3.includes(text), text);
  }

  const step4 = renderToStaticMarkup(createElement(setupWizard.SetupWizardView, {
    step: 4, storage, onLogout: async () => {},
  }));
  for (const text of ["저장 공간(Btrfs 볼륨) 설정", "볼륨 생성", "나중에 설정하고 시작"]) {
    assert.ok(step4.includes(text), text);
  }

  const step4WithVol = renderToStaticMarkup(createElement(setupWizard.SetupWizardView, {
    step: 4,
    storage: {
      ...storage,
      inventory: {
        ...storage.inventory,
        volumes: [
          ...storage.inventory.volumes,
          { device: "/dev/vdb", label: "DataPool", filesystem: "btrfs", mountPoints: ["/srv/satronix/volumes/test"], role: "data", sizeBytes: 20_000_000_000, usedBytes: 0, availableBytes: 20_000_000_000 },
        ],
      },
    },
    onLogout: async () => {},
  }));
  for (const text of ["/dev/vdb", "DataPool", "20 GB", "초기 설정 완료"]) {
    assert.ok(step4WithVol.includes(text), text);
  }
});

test("additive UI upgrade adds system summary strip, volume usage bars, and global command palette without removing features", () => {
  const richStorage = {
    ...storage,
    inventory: {
      ...storage.inventory,
      volumes: [
        ...storage.inventory.volumes,
        { device: "/dev/vdb", label: "DataPool", filesystem: "btrfs", mountPoints: ["/srv/satronix/volumes/data"], role: "data", sizeBytes: 20_000_000_000, usedBytes: 500_000_000, availableBytes: 19_500_000_000 },
      ],
    },
  };
  const dashMarkup = renderToStaticMarkup(createElement(dashboard.Dashboard, {
    insecure: false,
    connection: "connected",
    status,
    storage: richStorage,
    onOpenCommandPalette: () => {},
    onLogout: async () => {},
  }));
  for (const text of ["satronix-test", "0.2.0-dev", "1시간 1분", "시스템 정보 보기", "DataPool", "500 MB / 20 GB", "디스크", "볼륨", "RAID", "service-grid-2"]) {
    assert.ok(dashMarkup.includes(text), text);
  }
  assert.doesNotMatch(dashMarkup, /빠른 이동|위젯 구성|서버 연결됨/);

  const topbarMarkup = renderToStaticMarkup(createElement(consoleShell.ConsoleTopbar, {
    page: "dashboard",
    sidebarExpanded: true,
    onToggleSidebar: () => {},
    onOpenSearch: () => {},
    hostname: "satronix-test",
    connection: "connected",
    alertsOpen: false,
    onToggleAlerts: () => {},
    admin,
    onSessionExpired: () => {},
  }));
  for (const text of ["메뉴 · 기능 검색", "⌘K", "satronix-test", "#/connectivity/terminal", "프로필 및 전원 메뉴", "admin"]) {
    assert.ok(topbarMarkup.includes(text), `missing in topbar: ${text}`);
  }
  assert.doesNotMatch(topbarMarkup, /서버 연결됨|서비스 제어|>전원</);

  const offlineTopbar = renderToStaticMarkup(createElement(consoleShell.ConsoleTopbar, {
    page: "dashboard",
    sidebarExpanded: true,
    onToggleSidebar: () => {},
    onOpenSearch: () => {},
    hostname: "satronix-test",
    connection: "unavailable",
    alertsOpen: false,
    onToggleAlerts: () => {},
    admin,
    onSessionExpired: () => {},
  }));
  assert.match(offlineTopbar, /연결 끊김/);

  const paletteMarkup = renderToStaticMarkup(createElement(commandPalette.CommandPaletteView, { open: true, query: "" }));
  for (const { label } of Object.values(navigation.pages)) {
    assert.ok(paletteMarkup.includes(label), label);
  }
  assert.ok(paletteMarkup.includes("Docker 컨테이너 관리 열기"));
  assert.ok(paletteMarkup.includes("라이트 / 다크 테마 전환"));

  const filteredPalette = renderToStaticMarkup(createElement(commandPalette.CommandPaletteView, { open: true, query: "docker" }));
  assert.ok(filteredPalette.includes("Docker 컨테이너 관리 열기"));
  assert.ok(!filteredPalette.includes("시스템 초기화"));
});

test("sub-page context navigation preserves all peer routes across storage, files, packages, and security", () => {
  const disksMarkup = renderToStaticMarkup(createElement(storageComponents.StoragePage, { page: "disks", storage }));
  for (const key of ["disks", "volumes", "raid", "external-devices"]) {
    assert.ok(disksMarkup.includes(navigation.pages[key].label), key);
  }
  const netMarkup = renderToStaticMarkup(createElement(settings.SettingsPage, { page: "network", status, connection: "connected", admin, storage }));
  for (const key of ["network", "security", "terminal"]) {
    assert.ok(netMarkup.includes(navigation.pages[key].label), key);
  }
  const termPageMarkup = renderToStaticMarkup(createElement(settings.SettingsPage, { page: "terminal", status, connection: "connected", admin, storage }));
  for (const text of ["SSH 접근 관리", "웹 터미널 (브라우저 셸)", "관리자 인증 후 터미널 열기"]) {
    assert.ok(termPageMarkup.includes(text), `missing on terminal page: ${text}`);
  }
  const sshViewMarkup = renderToStaticMarkup(createElement(systemAdmin.SSHView, {
    status: { available: true, installed: true, enabled: true, active: true, port: 2022, sessions: [], conflict: false },
    serverIp: "192.168.64.2",
  }));
  assert.ok(sshViewMarkup.includes("ssh -p 2022 계정명@192.168.64.2"), "missing copyable ssh command");
  const shareMarkup = renderToStaticMarkup(createElement(settings.SettingsPage, { page: "shares", status, connection: "connected", admin, storage }));
  for (const key of ["shares", "file-services", "users", "file-manager"]) {
    assert.ok(shareMarkup.includes(navigation.pages[key].label), key);
  }
  const pkgMarkup = renderToStaticMarkup(createElement(packages.PackagesPage));
  for (const label of ["패키지", "컨테이너", "웹 서버"]) {
    assert.ok(pkgMarkup.includes(label), label);
  }
});

test("phase 2 adds power control, service control, load average, swap, disk IO, and package filter pills", () => {
  const richStatus = {
    ...status,
    loadAverage: { one: 0.42, five: 0.35, fifteen: 0.28 },
    memory: {
      ...status.memory,
      swapTotalBytes: 512_000_000,
      swapUsedBytes: 64_000_000,
    },
    diskIO: { readBytesPerSecond: 12_500, writeBytesPerSecond: 4_000 },
  };
  const dashMarkup = renderToStaticMarkup(createElement(dashboard.Dashboard, {
    insecure: false,
    connection: "connected",
    status: richStatus,
    storage,
    onLogout: async () => {},
  }));
  for (const text of ["서비스 제어", "부하 평균", "0.42 · 0.35 · 0.28", "디스크 I/O", "R 12.5 / W 4 KB/s", "스왑 64 / 512 MB"]) {
    assert.ok(dashMarkup.includes(text), `missing on dashboard: ${text}`);
  }
  assert.doesNotMatch(dashMarkup, /power-trigger-btn/);

  const pkgMarkup = renderToStaticMarkup(createElement(packages.PackageManager, {
    inventory: {
      state: "ready",
      packages: [
        { name: "docker.io", version: "26.1.0", candidate: "26.1.0", application: "docker" },
        { name: "nginx", version: "1.26.0", candidate: "1.26.3", application: "web-server" },
      ],
    },
    onRetry: () => {},
  }));
  for (const text of ["전체", "업데이트 가능", "최신", "package-filter-pills"]) {
    assert.ok(pkgMarkup.includes(text), `missing on packages: ${text}`);
  }
});

test("0.2 console provides 6 native themes, widget grid, radial gauges, alerts drawer, breadcrumbs, web terminal, and pool topology", () => {
  assert.deepEqual(
    themeModule.SATRONIX_THEMES.map((t) => t.id),
    ["dark", "light", "midnight", "nord", "amethyst", "paper"],
  );

  const dashMarkup = renderToStaticMarkup(createElement(dashboard.Dashboard, {
    insecure: false,
    connection: "connected",
    status,
    storage,
    onLogout: async () => {},
  }));
  for (const text of ["sx-widget-grid", "sx-sysinfo-widget", "sx-gauge", "정상 가동", "정상", "업데이트 확인"]) {
    assert.ok(dashMarkup.includes(text), `missing console dashboard token: ${text}`);
  }
  assert.doesNotMatch(dashMarkup, /ACTIVE|ONLINE|LINK UP|위젯 구성|빠른 이동|서버 연결됨/);

  const crumbMarkup = renderToStaticMarkup(createElement(consoleShell.ConsoleBreadcrumb, { page: "disks" }));
  assert.ok(crumbMarkup.includes("저장소") && crumbMarkup.includes("디스크 관리"));
  assert.equal(renderToStaticMarkup(createElement(consoleShell.ConsoleBreadcrumb, { page: "dashboard" })), "");

  const termCardMarkup = renderToStaticMarkup(createElement(webTerminal.WebTerminalCard, {}));
  assert.ok(termCardMarkup.includes("웹 터미널 (브라우저 셸)") && termCardMarkup.includes("터미널 연결"));

  const drawerMarkup = renderToStaticMarkup(createElement(consoleShell.ConsoleAlertsDrawer, {
    open: true,
    onClose: () => {},
    connection: "connected",
    overview: {
      services: { smb: true, sftp: false, webFiles: true, docker: true, backup: false, firewall: true, https: false, mdns: true, ssh: true },
      clients: [],
      alerts: [{ id: "a1", severity: "warning", category: "storage", title: "테스트 볼륨 경고" }],
    },
  }));
  for (const text of ["sx-alert-drawer open", "전체", "해제됨", "테스트 볼륨 경고", "모든 알림 해제"]) {
    assert.ok(drawerMarkup.includes(text), `missing in alerts drawer: ${text}`);
  }

  const poolMarkup = renderToStaticMarkup(createElement(storageComponents.StoragePage, { page: "disks", storage }));
  for (const text of ["sx-pool-topology-grid", "데이터 볼륨 용량", "스토리지 · RAID 토폴로지", "디스크 · SMART 건강도"]) {
    assert.ok(poolMarkup.includes(text), `missing in storage topology: ${text}`);
  }
});

test("multi-engine Web Server package selector and virtual host document root management console render cleanly", () => {
  assert.equal(navigation.pageFromHash("#/packages/webserver"), "packages");
  assert.equal(navigation.packageWebServerFromHash("#/packages/webserver"), true);
  assert.equal(navigation.packageWebServerFromHash("#/packages"), false);

  const installedWebPkg = renderToStaticMarkup(createElement(packages.PackageManager, {
    inventory: {
      state: "ready",
      packages: [{ name: "nginx", version: "1.26.3", candidate: "1.26.3", application: "web-server" }],
    },
    control: {
      busy: false,
      refresh: async () => {},
      search: async () => ({ results: [] }),
      versions: async () => ({ versions: ["1.26.3"] }),
      manage: async () => {},
    },
    onRetry: () => {},
    onOpenWebServer: () => {},
  }));
  assert.ok(installedWebPkg.includes("웹 서버 설정"), "missing 웹 서버 설정 button on installed Web Server card");

  const consoleMarkup = renderToStaticMarkup(createElement(webServerModule.WebServerManagementView, {
    snapshot: {
      available: true,
      anyEngine: true,
      serviceUp: true,
      revision: 1,
      hostIps: ["192.168.64.2"],
      shareRoots: [
        { id: "sh1", name: "WebRoot", volumeName: "DataPool", path: "/srv/satronix/volumes/data/shares/sh1" },
      ],
      engines: [
        { id: "nginx", label: "Nginx", packageName: "nginx", unit: "nginx.service", installed: true, active: true, version: "1.26.3" },
        { id: "apache2", label: "Apache HTTP Server", packageName: "apache2", unit: "apache2.service", installed: false, active: false },
        { id: "caddy", label: "Caddy", packageName: "caddy", unit: "caddy.service", installed: false, active: false },
        { id: "lighttpd", label: "Lighttpd", packageName: "lighttpd", unit: "lighttpd.service", installed: false, active: false },
      ],
      php: { installed: true, active: true, version: "8.4.4", unit: "php8.4-fpm.service", socketPath: "/run/php/php8.4-fpm.sock" },
      config: {
        enabled: true,
        engine: "nginx",
        maxUploadMB: 256,
        compression: true,
        securityHeaders: true,
        accessLog: true,
        sites: [
          {
            id: "main",
            name: "기본 웹 사이트",
            enabled: true,
            port: 8081,
            serverName: "_",
            mode: "static",
            documentRoot: "/srv/satronix/volumes/data/shares/sh1/public",
            indexFiles: "index.php index.html index.htm",
            phpEnabled: true,
            autoIndex: false,
            corsEnabled: true,
            proxyTarget: "",
          },
        ],
      },
    },
    onInitRoot: async () => {},
  }));
  assert.deepEqual(
    webServerModule.WEB_ENGINE_CATALOG.map((e) => e.id),
    ["nginx", "apache2", "caddy", "lighttpd"],
  );
  assert.deepEqual(
    webServerModule.WEB_ENGINE_CATALOG.map((e) => e.label),
    ["Nginx", "Apache HTTP Server", "Caddy", "Lighttpd"],
  );

  for (const text of [
    "Nginx (설치됨)",
    "PHP-FPM",
    "8.4.4",
    "공유 폴더: WebRoot (DataPool)",
    "실제 서버 웹 파일 경로 (Document Root)",
    "/srv/satronix/volumes/data/shares/sh1/public",
    "테스트 index.php 생성",
    "가상 호스트 추가",
    "최대 요청 / 파일 업로드 크기 (MB)",
    "웹 서버 설정 적용",
    "http://192.168.64.2:8081",
  ]) {
    assert.ok(consoleMarkup.includes(text), `missing in WebServerManagementView: ${text}`);
  }
  assert.doesNotMatch(consoleMarkup, />__custom__<\/span>/);

  const apacheMarkup = renderToStaticMarkup(createElement(webServerModule.WebServerManagementView, {
    snapshot: {
      available: true,
      anyEngine: true,
      serviceUp: true,
      revision: 2,
      hostIps: ["192.168.64.2"],
      shareRoots: [],
      engines: [
        { id: "nginx", label: "Nginx", packageName: "nginx", unit: "nginx.service", installed: true, active: false },
        { id: "apache2", label: "Apache HTTP Server", packageName: "apache2", unit: "apache2.service", installed: true, active: true, version: "2.4.62" },
      ],
      php: { installed: false, active: false },
      config: {
        enabled: true,
        engine: "apache2",
        maxUploadMB: 64,
        compression: true,
        securityHeaders: true,
        accessLog: true,
        sites: [
          {
            id: "proxy1",
            name: "내부 앱 프록시",
            enabled: true,
            port: 8088,
            serverName: "app.local",
            mode: "proxy",
            documentRoot: "/var/www/html",
            indexFiles: "index.html",
            phpEnabled: false,
            autoIndex: false,
            corsEnabled: false,
            proxyTarget: "http://127.0.0.1:3000",
          },
        ],
      },
    },
  }));
  for (const text of ["Apache HTTP Server (설치됨)", "리버스 프록시 (내부 서비스 포트 연결)", "http://127.0.0.1:3000"]) {
    assert.ok(apacheMarkup.includes(text), `missing in Apache proxy view: ${text}`);
  }
});
