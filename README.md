# SatronixOS

> **Debian 13 (trixie) 기반 오픈소스 서버 운영체제 · 웹 관리 콘솔**  
> 현재 개발 버전 (`0.1.0-dev`) — `amd64` · `arm64` (UEFI) 지원

SatronixOS는 개인 및 소규모 서버 운영자를 위한 경량 Debian 13 기반 서버 OS입니다.  
비특권 웹 API(`satronix-api`)와 제한된 루트 에이전트(`satronix-agent`)를 분리한 보안 아키텍처 위에서 Btrfs 저장소, RAID, SMART 진단, 파일 공유, Docker, 네트워크/방화벽, HTTPS, 백업 및 보안 업데이트를 브라우저에서 관리합니다.

---

## 주요 기능

| 영역 | 제공 기능 |
| --- | --- |
| **설치 · 초기 설정** | Debian 13 UEFI 설치 ISO (`amd64`/`arm64`), 커스텀 GNU GRUB 배경 슬롯, 대화형 디스크 선택·포맷 설치기, 자체 `.deb` / APT 저장소, 4단계 초기 설정 마법사 |
| **저장소 · 디스크** | 단일 디스크 Btrfs 및 `mdadm` RAID 1·5·6 구성·디스크 교체, 비파괴 디스크 초기화(Wipe), Btrfs 무결성 검사(Scrub), SMART 건강/온도/자가 검사, 외장 장치 안전 제거 |
| **파일 공유 · 사용자** | SMB · SFTP · 웹 파일 관리자(경로 이탈 차단), 공유 폴더 권한 및 휴지통, 사용자/그룹별 권한·계정 정책 관리 |
| **네트워크 · 보안** | DHCP/고정 IPv4, 90초 자동 복구, Avahi mDNS(`satronix.local`), 인터페이별 트래픽 제어(QoS), `nftables` 방화벽 및 자동 차단, 내장 HTTPS & Let's Encrypt(HTTP-01)·CSR 관리 |
| **패키지 · 컨테이너** | Debian APT 패키지 검색/설치/버전 변경/업데이트/제거, Docker 엔진/Compose 배포·컨테이너·이미지 관리(추천 패키지 선택 설치) |
| **모니터링 · 유지보수** | 실시간 대시보드(CPU/메모리/저장소/프로세스/접속 클라이언트), 통합 로그 센터, Lynis·debsecan 보안 점검, 자동 보안 업데이트, Restic 외장 암호화 백업·복원, 시스템 설정 백업·초기화 |

---

## 아키텍처 및 보안 원칙

- **권한 분리**: `satronix-api`는 비특권 계정(`satronix-api`)으로 실행되며, 시스템 변경 작업은 권한이 제한된 Unix 도메인 소켓을 통해 `satronix-agent`가 사전 검증 후 인자 배열(`exec.Command`)로만 실행합니다.
- **설정 보존**: 웹 UI가 생성하는 설정은 별도 drop-in/전용 경로(`/etc/satronix/*`, `/etc/netplan/60-satronix.yaml`, `/etc/apt/apt.conf.d/60-satronix-security-updates.conf` 등)에 기록하며, 외부 수동 편집이 감지되면 덮어쓰기를 중단하고 차이를 표시합니다.
- **최초 접속 보호**: 기본 웹 계정(`admin` / `admin`)은 첫 로그인 시 비밀번호 변경을 강제하며, Argon2id 해시 저장 및 로그인 실패 잠금을 적용합니다. (SSH/SMB 로그인에는 사용 불가)

---

## 저장소 구조

```text
cmd/api/         비특권 HTTP/WebSocket API 서버 (Go)
cmd/agent/       루트 권한 에이전트 (Go, Unix 소켓)
internal/        저장소, 인증, 공유, 네트워크, 방화벽, TLS, 보안, 백업, 패키징 모듈
web/             웹 관리 UI (React, TypeScript, Coss UI, Tailwind CSS)
deploy/          systemd 유닛, .deb/APT 저장소 빌더, live-build UEFI ISO 및 GRUB 자산
docs/            개발 및 상세 설계 문서
```

---

## 빠른 시작 (빌드 및 패키징)

### 1. 요구 사항
- **빌드 환경**: Go 1.26+, Node.js 22.12+, npm, Make, Python 3
- **실행/ISO 대상**: Debian 13 (`trixie`, `amd64` 또는 `arm64` UEFI)
- **ISO 빌드 추가 도구 (Debian 13)**: `live-build`, `debootstrap`, `xorriso`, `squashfs-tools`, `dosfstools`, `mtools`, `grub-efi-<arch>-bin`

### 2. 소스 빌드 및 전체 테스트

```sh
make build
make test
```

### 3. Debian 패키지(`.deb`) 및 로컬 APT 저장소 생성

```sh
# 기본 VERSION=0.1.0-dev (개발자 버전)
make deb ARCH=amd64
make deb ARCH=arm64
make apt-repo
```

산출물은 `build/satronix-os_<version>_<arch>.deb` 및 `build/apt-repo/`(멀티 아키텍처 `amd64`·`arm64` 인덱스)에 생성됩니다.

### 4. UEFI 설치 ISO 빌드 (Debian 13 환경)

```sh
make deb ARCH=arm64
make deb ARCH=amd64
sudo make iso ARCH=arm64
sudo make iso ARCH=amd64
```

- `arm64` Debian 13 호스트에서 `amd64` ISO를 교차 빌드하려면 `qemu-user-static` 및 `binfmt-support` 패키지가 필요합니다.
- 부팅 GRUB 배경 이미지를 바꾸려면 [`deploy/iso/assets/grub-background.png`](deploy/iso/assets/grub-background.png)을 교체하고, OS 부팅 스플래시 이미지를 바꾸려면 [`deploy/iso/assets/boot-splash.png`](deploy/iso/assets/boot-splash.png)을 교체하세요. ([안내 문서](deploy/iso/assets/README.md))
- 설치 후 웹 콘솔(`http://<서버IP>:8080` 또는 `http://satronix.local:8080`)에 접속하면 4단계 초기 설정 마법사로 연결됩니다.

---

## 개발 현황 및 문서

- **전체 로드맵 및 완료 현황**: [PLAN.md](PLAN.md) (P1 1~18단계 완료, ARM64 ISO 실설치·초기 마법사 확인 완료, 19단계 `amd64` 실제 장비 최종 시험 진행 중)
- **아키텍처 및 상세 개발 가이드**: [docs/development.md](docs/development.md)
- **프로젝트 규칙 및 결정 사항**: [AGENTS.md](AGENTS.md)

---

## 라이선스

- SatronixOS 자체 소스 코드는 [Apache License 2.0](LICENSE)을 따릅니다.
- 백엔드·프런트엔드 제3자 의존성 라이선스 고지는 [`deploy/licenses/backend-dependencies.txt`](deploy/licenses/backend-dependencies.txt) 및 [`web/public/licenses/dependencies.txt`](web/public/licenses/dependencies.txt)에 포함되어 있습니다.
